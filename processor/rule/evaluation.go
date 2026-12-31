package rule

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/lifecycle"
	"github.com/c360studio/semengine/processor/rule/expression"
)

// evaluation is one evaluation of a loaded rule for one key, as the record
// step reads it.
type evaluation struct {
	// key is what the rule is evaluated for: an entity ID on the entity path,
	// the message's key on the message path.
	key string
	// entity is the entity's state on the entity path; nil on the message
	// path.
	entity *gtypes.EntityState
	// message holds the fields the message declares for rules on the message
	// path; nil on the entity path.
	message map[string]any
	// revision is the revision of the entity or message evaluated; 0 when it
	// has none.
	revision uint64
	// bootstrap marks the one snapshot of this key the caller admits in a
	// bootstrap pass. Admitting at most one per key and pass is the caller's.
	bootstrap bool
	// deleted says the entity was deleted at revision: entity is nil and the
	// rule is evaluated as not matching, with no lookup and no match.
	deleted bool
	// now is the evaluation's time.
	now time.Time
	// attempted, when not nil, is set once an action's handler is called, so
	// a caller that recovers a panic out of the evaluation still knows
	// whether an action was attempted before it.
	attempted *bool
}

// recorded is what the record step did.
type recorded struct {
	// save is the record to save; nil when nothing is to be saved.
	save *MatchState
	// kind is the list the step fired; 0 when it fired none.
	kind fireKind
	// fired is fire's result; empty when the step fired no list, so it says
	// no action ran.
	fired fireResult
}

// recordStep evaluates r for ev against saved, the key's stored record (nil
// when it has none), fires the list the evaluation selects, and says what to
// save. It reads and writes no store, and changes neither saved nor anything
// it holds.
//
// A delete changes nothing for a key with no record, and is otherwise
// evaluated as not matching, so a saved match exits.
//
// A revision above 0 at or below a saved revision above 0 changes nothing,
// with one exception: a bootstrap snapshot at the saved revision, for a
// record that says matching and a rule with a recovery list, is evaluated,
// and recovers when the rule still matches.
//
// One match reads the entity or message with the previous values the record
// saved ($prev.*) and the entity's lifecycle fields, from one lookup. A
// lookup that fails other than for an entity the manager does not know or
// does not manage, and a match that cannot be answered, are returned: nothing
// ran and nothing is to be saved.
//
// The list: entered runs on_enter, exited on_exit, a match with no change
// while_true; a bootstrap snapshot of a saved match that still matches, for a
// rule with a recovery list, runs that list. fire applies the gates. A call
// cooldown holds saves nothing. An entry every-N stops is not recorded: the
// record keeps its match, transition, iteration and previous values, and
// takes the check's time, the revision and the firing state. Any other
// evaluation saves the new record with the firing state fire left.
func (e *actionExecutor) recordStep(ctx context.Context, r *Rule, saved *MatchState, ev evaluation) (recorded, error) {
	if ev.deleted && saved == nil {
		return recorded{}, nil
	}
	var prev MatchState
	if saved != nil {
		prev = cloneRecord(*saved)
	}
	wasMatching := saved != nil && prev.IsMatching
	canRecover := ev.bootstrap && wasMatching && len(r.list(fireRecovery)) > 0
	replayed := ev.revision > 0 && prev.SourceRevision > 0 && ev.revision <= prev.SourceRevision
	if replayed && (ev.revision < prev.SourceRevision || !canRecover) {
		return recorded{}, nil
	}

	ec, fields, err := e.entityContext(ctx, r, ev.key, prev, ev.entity, ev.attempted)
	if err != nil {
		return recorded{}, err
	}
	ec.MessageData = ev.message
	matching := false
	if !ev.deleted {
		if matching, err = r.match(ctx, ec); err != nil {
			return recorded{}, err
		}
	}
	if replayed && !matching {
		return recorded{}, nil
	}

	var kind fireKind
	switch {
	case !wasMatching && matching:
		kind = fireEntry
	case wasMatching && !matching:
		kind = fireExit
	case matching && canRecover:
		kind = fireRecovery
	case matching:
		kind = fireWhileTrue
	}

	next := prev
	next.RuleID, next.EntityKey = r.def.ID, ev.key
	next.IsMatching = matching
	next.SourceRevision = ev.revision
	next.LastChecked = ev.now
	next.MaxIterations = r.def.MaxIterations
	next.FieldValues = r.transitionFieldValues(ev.entity)
	switch kind {
	case fireEntry, fireRecovery:
		next.Iteration++
		next.LastTransition, next.TransitionAt = string(transitionEntered), ev.now
	case fireExit:
		next.LastTransition, next.TransitionAt = string(transitionExited), ev.now
		next.PendingDeadline = nil
	}
	if kind == fireEntry && r.deadline > 0 {
		// The timer is armed before any entry action runs: a failed arm
		// leaves nothing done, so the evaluation can be tried again whole.
		pending := PendingDeadline{EntityRevision: ev.revision, Due: ev.now.Add(r.deadline)}
		if err := e.armDeadline(ctx, r, ev.key, pending, time.Time{}); err != nil {
			return recorded{}, err
		}
		next.PendingDeadline = &pending
	}
	if kind == 0 {
		return recorded{save: &next}, nil
	}

	// The actions get a copy, so a handler that writes to it changes neither
	// what is saved nor what later guards read.
	handed := cloneRecord(next)
	ec.State = &handed
	fields[stateIterationField] = handed.Iteration
	fields[stateMaxIterationsField] = handed.MaxIterations

	fired := e.fire(ctx, r, kind, &next.FireState, ec, ev.now)
	switch {
	case fired.heldBy == gateCooldown:
		return recorded{kind: kind, fired: fired}, nil
	case fired.heldBy == gateEveryN && kind == fireEntry:
		kept := prev
		kept.RuleID, kept.EntityKey = r.def.ID, ev.key
		kept.LastChecked = ev.now
		kept.SourceRevision = ev.revision
		kept.FireState = next.FireState
		return recorded{save: &kept, kind: kind, fired: fired}, nil
	}
	return recorded{save: &next, kind: kind, fired: fired}, nil
}

// entityContext is the context r's conditions and actions read for key: the
// entity, nil on the message path and for a delete, the lifecycle manager,
// and condition fields holding prev's saved values as $prev.* and, for an
// entity, its lifecycle fields. A lifecycle lookup that fails other than for
// an entity the manager does not know or manage is returned.
func (e *actionExecutor) entityContext(ctx context.Context, r *Rule, key string, prev MatchState,
	entity *gtypes.EntityState, attempted *bool,
) (*ExecutionContext, expression.StateFields, error) {
	ec := &ExecutionContext{EntityID: key, Entity: entity, Lifecycle: e.deps.lifecycle, attempted: attempted, retry: e.deps.retry}
	fields := expression.StateFields{}
	for field, value := range prev.FieldValues {
		fields["$prev."+field] = value
	}
	ec.conditionFields = fields
	if entity != nil {
		if err := ec.populateLifecycleStateFields(ctx, fields); err != nil && !notParticipant(err) {
			return nil, nil, fmt.Errorf("rule %q: entity %s: lifecycle lookup: %w", r.def.ID, key, err)
		}
	}
	return ec, fields, nil
}

// armDeadline publishes the timer of r's pending deadline for key, falling
// due no earlier than notBefore unless it is zero (deadlineArmer). A failure
// is returned classified transient, the store's own class kept when it has
// one, as a later try can succeed; an executor with no deadline publisher
// refuses, classified invalid.
func (e *actionExecutor) armDeadline(ctx context.Context, r *Rule, key string, pending PendingDeadline,
	notBefore time.Time,
) error {
	if e.deps.deadlines == nil {
		return errs.WrapInvalid(fmt.Errorf("rule %q: entity %s: no deadline publisher to arm the deadline with",
			r.def.ID, key), "actionExecutor", "armDeadline", "arm deadline")
	}
	if err := e.deps.deadlines.arm(ctx, r.def.ID, key, pending, notBefore); err != nil {
		err = fmt.Errorf("rule %q: entity %s: arm the deadline: %w", r.def.ID, key, err)
		if errs.IsInvalid(err) || errs.IsTransient(err) {
			return err
		}
		return errs.WrapTransient(err, "actionExecutor", "armDeadline", "arm deadline")
	}
	return nil
}

// recordSaveBudget bounds the save that follows an evaluation's actions.
const recordSaveBudget = 3 * time.Second

// evaluate evaluates r for ev over the key's record in states: it reads the
// record, runs the record step, which fires the list the evaluation selects,
// and saves what the step says to save, once, after the list ran.
//
// The save runs under a context the caller's cancellation does not end,
// bounded by recordSaveBudget, so a caller stopping while an action runs
// still keeps the record of what ran. A failed save is returned wrapping the
// store's error, its class kept, and nothing of it is kept here: a later
// evaluation sees the record as it was before and can fire again, so an
// action runs at least once. A failed read, and the record step's errors,
// are returned before any action runs, with nothing saved. A call the step
// saves nothing for, such as one cooldown holds or a replay, writes nothing.
//
// The save writes only if the record is unchanged since the read: at the
// revision read, or as a create when there was none. A record another writer
// saved meanwhile stands, and the error matches errs.ErrRevisionMismatch,
// classified invalid and never transient, so the evaluation is not run again
// for it: retrying would decide from a record the actions never saw.
//
// Evaluations of different keys may run at once. Callers evaluate a key one
// evaluation at a time; two of one key at once, in one process or two, leave
// the first save and refuse the second.
func (e *actionExecutor) evaluate(ctx context.Context, states *StateTracker, r *Rule, ev evaluation) (recorded, error) {
	var saved *MatchState
	stored, revision, err := states.read(ctx, r.def.ID, ev.key)
	switch {
	case err == nil:
		saved = &stored
	case !errors.Is(err, ErrStateNotFound):
		return recorded{}, fmt.Errorf("rule %q: key %s: read the record: %w", r.def.ID, ev.key, err)
	}
	step, err := e.recordStep(ctx, r, saved, ev)
	if err != nil || step.save == nil {
		return step, err
	}
	// The actions have run: the record of them is saved even when the
	// caller has stopped meanwhile, within a bound.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordSaveBudget)
	defer cancel()
	if err := states.save(saveCtx, *step.save, revision); err != nil {
		return step, fmt.Errorf("rule %q: key %s: save the record: %w", r.def.ID, ev.key, err)
	}
	return step, nil
}

// evaluateUnkeyed evaluates r for ev, a message with no key, over a fresh
// record: nothing is read, and what the record step would save is dropped,
// so every match is an entry, and no cooldown, every-N count or firing cap
// carries from one message to the next. Its errors are the record step's,
// returned before any action runs.
func (e *actionExecutor) evaluateUnkeyed(ctx context.Context, r *Rule, ev evaluation) (recorded, error) {
	step, err := e.recordStep(ctx, r, nil, ev)
	step.save = nil
	return step, err
}

// notParticipant reports whether a lifecycle lookup failed only because the
// entity is not a lifecycle participant, which leaves its lifecycle fields
// absent.
func notParticipant(err error) bool {
	return errors.Is(err, lifecycle.ErrEntityNotFound) || errors.Is(err, lifecycle.ErrEntityNotLifecycleManaged)
}

// transitionFieldValues returns, for each field a transition condition names
// in the rule's conditions or in any action's `when`, the value the entity
// holds for it now, as text, from the triple a transition reads; nil when the
// rule names none or there is no entity.
func (r *Rule) transitionFieldValues(entity *gtypes.EntityState) map[string]string {
	if entity == nil {
		return nil
	}
	var values map[string]string
	capture := func(conditions []expression.ConditionExpression) {
		for _, c := range conditions {
			if c.Operator != expression.OpTransition {
				continue
			}
			if value, ok := firstObject(entity, c.Field); ok {
				if values == nil {
					values = map[string]string{}
				}
				values[c.Field] = value
			}
		}
	}
	capture(r.def.Conditions)
	for _, list := range [][]loadedAction{r.onEnter, r.onExit, r.whileTrue, r.onRecovery, r.actions, r.onDeadline} {
		for _, a := range list {
			capture(a.When)
		}
	}
	return values
}

// cloneRecord copies st with its maps and slice, so the copy shares nothing
// with st.
func cloneRecord(st MatchState) MatchState {
	out := st
	out.FieldValues = maps.Clone(st.FieldValues)
	out.ActionIterations = maps.Clone(st.ActionIterations)
	out.ReportedCaps = slices.Clone(st.ReportedCaps)
	if st.PendingDeadline != nil {
		pending := *st.PendingDeadline
		out.PendingDeadline = &pending
	}
	return out
}
