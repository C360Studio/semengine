package rule

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/errs"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semengine/processor/rule/expression"
	"github.com/c360studio/semengine/vocabulary"
)

// fireKind is which of a rule's lists a call to fire runs. The gates in front
// of the list depend on it.
type fireKind int

const (
	// fireEntry runs on_enter: the rule went from not matching to matching.
	fireEntry fireKind = iota + 1
	// fireWhileTrue runs while_true: the rule matched and matches again.
	fireWhileTrue
	// fireRecovery runs on_recovery, or on_enter for a rule with
	// rerun_on_recovery: at bootstrap, a saved match still matches.
	fireRecovery
	// fireExit runs on_exit: the rule went from matching to not matching.
	fireExit
	// fireCron runs a cron rule's actions at a scheduled tick.
	fireCron
	// fireDeadline runs on_deadline: the rule's deadline came due while the
	// entry it counts from still holds.
	fireDeadline
)

// fireGate names the gate that stopped a call before any of its actions.
type fireGate int

const (
	// gateNone: no gate stopped the call; its list ran.
	gateNone fireGate = iota
	// gateCooldown: the key is inside the rule's cooldown.
	gateCooldown
	// gateEveryN: the match count is not a multiple of fire_every_n_events.
	gateEveryN
)

// actionStatus is what became of one action of a fired list.
type actionStatus int

const (
	// actionRan: the handler ran and returned nil.
	actionRan actionStatus = iota + 1
	// actionFailed: the handler ran and returned an error other than a deny.
	actionFailed
	// actionDenied: the handler ran and denied; the rest of the list did not
	// run.
	actionDenied
	// actionGuardFailed: the action's `when` could not be evaluated, so the
	// handler did not run.
	actionGuardFailed
	// actionSkippedWhen: the action's `when` did not hold.
	actionSkippedWhen
	// actionSkippedCap: the action's count had reached its firing cap.
	actionSkippedCap
	// actionNotReached: an earlier action of the list denied.
	actionNotReached
)

// actionOutcome is one action's part in a call to fire.
type actionOutcome struct {
	status actionStatus
	// err is the handler's or the guard's error, for actionFailed,
	// actionDenied and actionGuardFailed.
	err error
}

// fireResult is what a call to fire did: the gate that stopped it, or each
// action's outcome in list order.
type fireResult struct {
	heldBy  fireGate
	actions []actionOutcome
}

// attempted reports whether any action's handler was called: an action ran,
// failed or denied.
func (r fireResult) attempted() bool {
	for _, a := range r.actions {
		switch a.status {
		case actionRan, actionFailed, actionDenied:
			return true
		}
	}
	return false
}

// capFactLabel is the action_type the failures counter files a failed
// vocabulary.RuleActionCapped write under.
const capFactLabel = "cap_fact"

// kindGates is what the gates do for one kind of call.
type kindGates struct {
	// cooldown: the call is held inside the rule's cooldown.
	cooldown bool
	// everyN: the call is counted, and gated, by fire_every_n_events.
	everyN bool
	// cap: each action's firing cap binds.
	cap bool
	// stamps: a call that attempted an action sets FiredAt.
	stamps bool
}

// gatesFor gives the gates for kind. Exits, deadlines and recovery are never
// held or counted, so leaving a match, a due deadline and the restart re-run
// always run; cron has no cap; neither an exit nor a deadline starts a
// cooldown.
func gatesFor(kind fireKind) kindGates {
	switch kind {
	case fireEntry, fireWhileTrue:
		return kindGates{cooldown: true, everyN: true, cap: true, stamps: true}
	case fireRecovery:
		return kindGates{cap: true, stamps: true}
	case fireExit, fireDeadline:
		return kindGates{cap: true}
	case fireCron:
		return kindGates{cooldown: true, everyN: true, stamps: true}
	}
	return kindGates{}
}

// list gives the actions kind runs: on_recovery for a recovery when the rule
// has one, else on_enter when it set rerun_on_recovery, else none.
func (r *Rule) list(kind fireKind) []loadedAction {
	switch kind {
	case fireEntry:
		return r.onEnter
	case fireWhileTrue:
		return r.whileTrue
	case fireRecovery:
		if len(r.onRecovery) > 0 {
			return r.onRecovery
		}
		if r.def.RerunOnRecovery {
			return r.onEnter
		}
	case fireExit:
		return r.onExit
	case fireCron:
		return r.actions
	case fireDeadline:
		return r.onDeadline
	}
	return nil
}

// fire runs the list kind selects from r for the key ec.EntityID, through the
// gates in front of it, reading and writing only st, the key's firing state:
// the caller loads st and saves it. now is the call's time. ctx, st and ec are
// never nil.
//
// The gates run in one order. Cooldown first: a call inside the rule's
// cooldown since st.FiredAt runs nothing and changes nothing. Then every-N:
// with fire_every_n_events above 1 the call adds one to st.MatchCount and
// runs its list only on a multiple of it. Then, for each action, its `when`,
// read with ec and its condition fields; then its firing cap, whose count
// rises before the action runs; then the run. A `when` that cannot be
// evaluated and an action that fails are logged, counted and passed; a deny
// stops the list. st.FiredAt becomes now when the call attempted an action.
// Which gates bind depends on kind (gatesFor).
func (e *actionExecutor) fire(ctx context.Context, r *Rule, kind fireKind, st *FireState, ec *ExecutionContext, now time.Time) fireResult {
	gates := gatesFor(kind)
	if gates.cooldown && r.cooldown > 0 && !st.FiredAt.IsZero() && now.Before(st.FiredAt.Add(r.cooldown)) {
		return fireResult{heldBy: gateCooldown}
	}
	if n := r.def.FireEveryNEvents; gates.everyN && n > 1 {
		st.MatchCount++
		if st.MatchCount%n != 0 {
			return fireResult{heldBy: gateEveryN}
		}
	}

	list := r.list(kind)
	result := fireResult{actions: make([]actionOutcome, 0, len(list))}
	denied := false
	for _, a := range list {
		var outcome actionOutcome
		if denied {
			outcome.status = actionNotReached
			result.actions = append(result.actions, outcome)
			continue
		}
		outcome.status, outcome.err = e.fireAction(ctx, r, a, gates.cap, st, ec)
		denied = outcome.status == actionDenied
		result.actions = append(result.actions, outcome)
	}
	if gates.stamps && result.attempted() {
		st.FiredAt = now
	}
	return result
}

// fireAction takes one action of a fired list through its guard and, when
// capped is set, its firing cap, then runs it, and says what became of it.
func (e *actionExecutor) fireAction(
	ctx context.Context, r *Rule, a loadedAction, capped bool, st *FireState, ec *ExecutionContext,
) (actionStatus, error) {
	if len(a.When) > 0 {
		holds, err := guardHolds(ctx, a, ec)
		if err != nil {
			e.reportFailure(ctx, r, a, ec, err)
			return actionGuardFailed, err
		}
		if !holds {
			return actionSkippedWhen, nil
		}
	}
	if capped {
		limit := defaultActionMaxIterations
		if a.MaxIterations != nil {
			limit = *a.MaxIterations
		}
		count := st.ActionIterations[a.key]
		if limit > 0 && count >= limit {
			e.reportCap(ctx, r, a, st, ec.EntityID, count, limit)
			return actionSkippedCap, nil
		}
		if st.ActionIterations == nil {
			st.ActionIterations = make(map[string]int)
		}
		st.ActionIterations[a.key] = count + 1
	}
	if ec.attempted != nil {
		*ec.attempted = true
	}
	err := e.run(ctx, r.def.ID, a, ec)
	var verdict *DenyVerdict
	switch {
	case err == nil:
		return actionRan, nil
	case errors.As(err, &verdict):
		slog.Default().InfoContext(ctx, "rule action denied; the rest of its list does not run",
			slog.String("rule_id", r.def.ID),
			slog.String("action_type", a.Type),
			slog.String("entity_key", ec.EntityID),
			slog.String("reason", verdict.Reason))
		return actionDenied, err
	}
	e.reportFailure(ctx, r, a, ec, err)
	return actionFailed, err
}

// guardHolds evaluates a's `when` for the firing: its values filled from ec,
// its fields read from ec's entity, condition fields and message. An absent
// required field is no match; any other evaluation error is returned.
func guardHolds(ctx context.Context, a loadedAction, ec *ExecutionContext) (bool, error) {
	conditions, err := substituteConditionValues(ctx, a.When, ec)
	if err != nil {
		return false, err
	}
	holds, err := expression.NewExpressionEvaluator().EvaluateWithStateAndMessage(ec.Entity, ec.conditionFields,
		expression.MessageFields(ec.MessageData), expression.LogicalExpression{Conditions: conditions, Logic: expression.LogicAnd})
	if errors.Is(err, expression.ErrRequiredFieldMissing) {
		// A required field marks "only when present", so its absence is the
		// ordinary no match.
		return false, nil
	}
	return holds, err
}

// reportFailure logs a failed action, or a guard that could not be evaluated,
// at Error and counts it under its type and the error's class. The list goes
// on: the failure is reported, and the action is not run again.
func (e *actionExecutor) reportFailure(ctx context.Context, r *Rule, a loadedAction, ec *ExecutionContext, err error) {
	class := errs.Classify(err).String()
	e.metrics.failures.WithLabelValues(e.deps.packID, a.Type, class).Inc()
	slog.Default().ErrorContext(ctx, "rule action failed",
		slog.String("rule_id", r.def.ID),
		slog.String("action_type", a.Type),
		slog.String("cap_key", a.key),
		slog.String("entity_key", ec.EntityID),
		slog.String("class", class),
		slog.String("error", err.Error()))
}

// reportCap reports one skip of a at its firing cap for key: it counts the
// skip and logs a Warn, and on the first skip for the rule, cap key and key
// it adds the vocabulary.RuleActionCapped statement, its object
// `<rule ID>:<cap key>`, to the entity, noting it in st so that later skips
// add none. A failed write is logged at Error, counted, and
// tried again at the next skip. With triple writes off, or a key that is not
// an entity ID, nothing is written and the Warn says why.
func (e *actionExecutor) reportCap(ctx context.Context, r *Rule, a loadedAction, st *FireState, key string, count, limit int) {
	e.metrics.capped.WithLabelValues(e.deps.packID, r.def.ID, a.Type).Inc()
	attrs := []any{
		slog.String("rule_id", r.def.ID),
		slog.String("action_type", a.Type),
		slog.String("cap_key", a.key),
		slog.String("entity_key", key),
		slog.Int("count", count),
		slog.Int("cap", limit),
	}
	if notWritten := e.writeCapFact(ctx, r, a, st, key); notWritten != "" {
		attrs = append(attrs, slog.String("fact_not_written", notWritten))
	}
	slog.Default().WarnContext(ctx, "rule action skipped at its firing cap", attrs...)
}

// writeCapFact adds the vocabulary.RuleActionCapped statement for a skip of a, unless st
// already notes it. It returns why nothing could be written, or "" when the
// statement was written, was already noted, or the write failed and was
// reported.
func (e *actionExecutor) writeCapFact(ctx context.Context, r *Rule, a loadedAction, st *FireState, key string) string {
	if _, noted := slices.BinarySearch(st.ReportedCaps, a.key); noted {
		return ""
	}
	if e.deps.triples == nil {
		return noTripleWritesText
	}
	if err := semtypes.ValidateEntityID(key); err != nil {
		return "the key is not an entity ID"
	}
	if err := e.deps.triples.add(ctx, r.def.ID, key, vocabulary.RuleActionCapped, r.def.ID+":"+a.key); err != nil {
		class := errs.Classify(err).String()
		e.metrics.failures.WithLabelValues(e.deps.packID, capFactLabel, class).Inc()
		slog.Default().ErrorContext(ctx, "rule could not write that an action is capped",
			slog.String("rule_id", r.def.ID),
			slog.String("cap_key", a.key),
			slog.String("entity_key", key),
			slog.String("class", class),
			slog.String("error", err.Error()))
		return ""
	}
	at, _ := slices.BinarySearch(st.ReportedCaps, a.key)
	st.ReportedCaps = slices.Insert(st.ReportedCaps, at, a.key)
	return ""
}

// fireMetrics are the firing counters.
type fireMetrics struct {
	// capped counts skips at the firing cap, by pack, rule and action type.
	capped *prometheus.CounterVec
	// failures counts failed actions, broken guards and failed cap-fact
	// writes, by pack, action type (cap_fact for the last) and error class.
	failures *prometheus.CounterVec
}

// newFireMetrics builds the firing counters and, given a registry, registers
// them on it, keeping the collectors it returns. Given none, it registers
// nothing: the counters still count, and nothing gathers them.
func newFireMetrics(registry *metric.MetricsRegistry) (fireMetrics, error) {
	m := fireMetrics{
		capped: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "semengine",
			Subsystem: "rule",
			Name:      "action_capped_total",
			Help:      "Rule actions skipped because their firing count reached the cap, by pack, rule and action type",
		}, []string{"pack_id", "rule_id", "action_type"}),
		failures: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "semengine",
			Subsystem: "rule",
			Name:      "action_failures_total",
			Help: "Rule actions that failed or whose when guard could not be evaluated, and failed " +
				"rule.action.capped writes (action_type cap_fact), by pack, action type and error class",
		}, []string{"pack_id", "action_type", "class"}),
	}
	if registry == nil {
		return m, nil
	}
	var err error
	if m.capped, err = metric.RegisterOrGet(registry, "rule", "action_capped_total", m.capped); err != nil {
		return fireMetrics{}, err
	}
	if m.failures, err = metric.RegisterOrGet(registry, "rule", "action_failures_total", m.failures); err != nil {
		return fireMetrics{}, err
	}
	return m, nil
}
