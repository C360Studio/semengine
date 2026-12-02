package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

// The deadline timers' stream, shared by every pack on a server. A pack's
// timer for one rule and entity is scheduled on
// `rule-deadline.<pack>.arm.<rule>.<entity>`; when it comes due the server
// stores the timer's body on `rule-deadline.<pack>.due.<rule>.<entity>`, which
// the pack's consumer reads. The first token is not `rule`, so no stream an
// operator derives from a `rule.*` output overlaps it.
const (
	deadlineStream      = "RULE_DEADLINES"
	deadlineSubjectRoot = "rule-deadline"
	// deadlineStreamMaxAge exceeds the longest deadline by a day: headroom
	// for a 720-hour timer, not a promise about outages.
	deadlineStreamMaxAge = maxDeadline + 24*time.Hour
	// deadlineStreamMaxBytes is shared by every pack on the server.
	deadlineStreamMaxBytes = 1 << 30
	// deadlineInput names the deadline input in the processor's logs,
	// metrics and consumer name.
	deadlineInput = "deadline"
)

// The statuses of semengine_rule_deadlines_total: what became of a timer.
const (
	deadlineArmed   = "armed"
	deadlineFired   = "fired"
	deadlineStale   = "stale"
	deadlineWaiting = "waiting"
)

// deadlineStreamConfig is the stream the deadline input declares. Each
// subject holds one message: a pending timer on its arm subject, which a
// later entry's timer replaces, and the last fired one on its due subject. A
// schedule stream refuses discard-new, so the bounds evict the oldest.
func deadlineStreamConfig() jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:              deadlineStream,
		Subjects:          []string{deadlineSubjectRoot + ".>"},
		Storage:           jetstream.FileStorage,
		Retention:         jetstream.LimitsPolicy,
		Discard:           jetstream.DiscardOld,
		MaxAge:            deadlineStreamMaxAge,
		MaxBytes:          deadlineStreamMaxBytes,
		MaxMsgsPerSubject: 1,
		AllowMsgSchedules: true,
	}
}

// checkDeadlineStream refuses a live deadline stream that cannot keep the
// deadline contract, naming the first setting that conflicts: one created
// by another writer, which EnsureStream returns unchanged.
func checkDeadlineStream(live jetstream.StreamConfig) error {
	declared := deadlineStreamConfig()
	conflict := func(setting string, got, want any) error {
		return errs.WrapInvalid(fmt.Errorf("stream %s: %s is %v; the deadline input needs %v", deadlineStream, setting,
			got, want), processorName, "Start", "deadline stream")
	}
	hasSubject := false
	for _, subject := range live.Subjects {
		hasSubject = hasSubject || subject == declared.Subjects[0]
	}
	switch {
	case !hasSubject:
		return conflict("Subjects", live.Subjects, declared.Subjects)
	case !live.AllowMsgSchedules:
		return conflict("AllowMsgSchedules", false, true)
	case live.MaxMsgsPerSubject != 1:
		return conflict("MaxMsgsPerSubject", live.MaxMsgsPerSubject, 1)
	case live.Retention != declared.Retention:
		return conflict("Retention", live.Retention, declared.Retention)
	case live.Discard != declared.Discard:
		return conflict("Discard", live.Discard, declared.Discard)
	case live.Storage != declared.Storage:
		return conflict("Storage", live.Storage, declared.Storage)
	// A limit of 0 or below is none: an unbounded stream is refused like a
	// short one, as the shared stream's bounds protect the server.
	case live.MaxAge < declared.MaxAge:
		return conflict("MaxAge", live.MaxAge, fmt.Sprintf("a limit of at least %s", declared.MaxAge))
	case live.MaxBytes < declared.MaxBytes:
		return conflict("MaxBytes", live.MaxBytes, fmt.Sprintf("a limit of at least %d", declared.MaxBytes))
	}
	return nil
}

// deadlineFiring is a deadline timer's body: the rule and entity it is for,
// and the pending deadline it was armed with.
type deadlineFiring struct {
	RuleID         string    `json:"rule_id"`
	EntityID       string    `json:"entity_id"`
	EntityRevision uint64    `json:"entity_revision"`
	Due            time.Time `json:"due"`
}

// decodeDeadlineFiring decodes a timer's body, refusing a key it does not
// declare, data after the object, and an absent rule, entity, revision or
// due time.
func decodeDeadlineFiring(data []byte) (deadlineFiring, error) {
	var f deadlineFiring
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&f); err != nil {
		return deadlineFiring{}, fmt.Errorf("decode the deadline firing: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return deadlineFiring{}, errors.New("decode the deadline firing: data after the object")
	}
	if f.RuleID == "" || f.EntityID == "" || f.EntityRevision == 0 || f.Due.IsZero() {
		return deadlineFiring{}, errors.New(
			"decode the deadline firing: rule_id, entity_id, entity_revision and due are all required")
	}
	return f, nil
}

// deadlineSubjects are the arm and due subjects of packID's timer for ruleID
// and entityID, refusing a pack or rule ID that is not one literal key token
// and an entity ID that is not a literal key, so no wildcard reaches a
// subject.
func deadlineSubjects(packID, ruleID, entityID string) (arm, due string, err error) {
	for _, token := range []string{packID, ruleID} {
		if err := natsclient.ValidateKVLiteralToken(token); err != nil {
			return "", "", fmt.Errorf("deadline subject token %q: %w", token, err)
		}
	}
	if err := natsclient.ValidateKVLiteralKey(entityID); err != nil {
		return "", "", fmt.Errorf("deadline subject entity %q: %w", entityID, err)
	}
	prefix := deadlineSubjectRoot + "." + packID
	tail := ruleID + "." + entityID
	return prefix + ".arm." + tail, prefix + ".due." + tail, nil
}

// scheduleTime is the time a timer due at due is sent to the server with:
// due rounded up to a whole second, as the client sends whole seconds and
// drops the fraction, so a timer never fires before due.
func scheduleTime(due time.Time) time.Time {
	at := due.Truncate(time.Second)
	if at.Before(due) {
		at = at.Add(time.Second)
	}
	return at
}

// armTime is the time a timer due at due is sent to the server with: due
// rounded up to a whole second, or notBefore rounded up when that is later.
// An entry passes no notBefore; the re-arm sweep passes a second from now, so
// a re-armed deadline fires no sooner than that. The timer's body keeps due,
// which its firing must match.
func armTime(due, notBefore time.Time) time.Time {
	at := scheduleTime(due)
	if floor := scheduleTime(notBefore); !notBefore.IsZero() && floor.After(at) {
		return floor
	}
	return at
}

// natsDeadlines publishes a pack's deadline timers as NATS one-shot
// scheduled messages on the deadline stream.
type natsDeadlines struct {
	client *natsclient.Client
	packID string
	armed  prometheus.Counter
}

// arm publishes the timer of ruleID's pending deadline for entityID and
// waits for the stream's acknowledgement, scheduled at armTime(pending.Due,
// notBefore). A timer published again for the same rule and entity replaces
// the pending one.
func (d *natsDeadlines) arm(ctx context.Context, ruleID, entityID string, pending PendingDeadline,
	notBefore time.Time,
) error {
	arm, due, err := deadlineSubjects(d.packID, ruleID, entityID)
	if err != nil {
		return errs.WrapInvalid(err, processorName, "arm", "deadline subject")
	}
	body, err := json.Marshal(deadlineFiring{RuleID: ruleID, EntityID: entityID,
		EntityRevision: pending.EntityRevision, Due: pending.Due})
	if err != nil {
		return errs.WrapInvalid(err, processorName, "arm", "encode the deadline firing")
	}
	js, err := d.client.JetStream()
	if err != nil {
		return errs.WrapTransient(err, processorName, "arm", "JetStream context")
	}
	if _, err := js.PublishMsg(ctx, &nats.Msg{Subject: arm, Data: body},
		jetstream.WithScheduleAt(armTime(pending.Due, notBefore)), jetstream.WithScheduleTarget(due)); err != nil {
		return errs.WrapTransient(err, processorName, "arm", "publish the deadline timer on "+arm)
	}
	d.armed.Inc()
	return nil
}

// deadlineOutcome is what one delivery of a firing comes to.
type deadlineOutcome int

const (
	// outcomeStale: the firing is for no pending deadline; nothing runs.
	outcomeStale deadlineOutcome = iota + 1
	// outcomeWaiting: the firing is current, but the entity has a revision
	// the entity path has not evaluated yet; nothing runs, and the firing is
	// delivered again.
	outcomeWaiting
	// outcomeFire: the firing is current and caught up; on_deadline runs.
	outcomeFire
)

// deadlineVerdict decides firing f for r, the live rule of its ID (nil when
// the live set has none), against saved, the rule's record for the entity
// (nil when there is none), and current, the entity's current revision (0
// when the entity is gone). It reads and writes nothing.
//
// The firing is stale when the rule is absent, disabled, has no deadline or
// no longer matches the entity ID; when the entity or the record is gone; or
// when the record does not match or does not hold the firing's pending pair.
// An otherwise current firing waits while the entity's revision is ahead of
// the record's, and fires once the entity path has caught up.
func deadlineVerdict(r *Rule, saved *MatchState, f deadlineFiring, current uint64) deadlineOutcome {
	if r == nil || !r.def.Enabled || r.deadline == 0 || current == 0 || saved == nil || !saved.IsMatching {
		return outcomeStale
	}
	if inside, err := semtypes.MatchEntityIDPattern(r.def.Entity.Pattern, f.EntityID); err != nil || !inside {
		return outcomeStale
	}
	pending := saved.PendingDeadline
	if pending == nil || pending.EntityRevision != f.EntityRevision || !pending.Due.Equal(f.Due) {
		return outcomeStale
	}
	if current > saved.SourceRevision {
		return outcomeWaiting
	}
	return outcomeFire
}

// runDeadline runs r's on_deadline list for the entity over saved, the
// record deadlineVerdict found current, and returns the record to save: the
// firing state fire left, with the pending deadline cleared. It reads and
// writes no store, and changes neither saved nor anything it holds. A
// lifecycle lookup that fails other than for an entity the manager does not
// know or manage is returned before any action runs.
func (e *actionExecutor) runDeadline(ctx context.Context, r *Rule, saved MatchState, entity *gtypes.EntityState,
	now time.Time, attempted *bool,
) (MatchState, fireResult, error) {
	next := cloneRecord(saved)
	ec, fields, err := e.entityContext(ctx, r, saved.EntityKey, next, entity, attempted)
	if err != nil {
		return MatchState{}, fireResult{}, err
	}
	handed := cloneRecord(next)
	ec.State = &handed
	fields[stateIterationField] = handed.Iteration
	fields[stateMaxIterationsField] = handed.MaxIterations
	fired := e.fire(ctx, r, fireDeadline, &next.FireState, ec, now)
	next.PendingDeadline = nil
	return next, fired, nil
}

// errDeadlineWaiting is the cause a waiting firing is delivered again with.
var errDeadlineWaiting = errors.New("the entity has a revision its rules have not evaluated yet")

// deadlineResult is what a firing's lane job came to: its outcome, and the
// rule's outcome when the job read state, fired, or failed.
type deadlineResult struct {
	outcome deadlineOutcome
	rule    ruleOutcome
	// ran says on_deadline was run, whatever its actions came to; after a
	// panic, that an action's handler was called before it.
	ran bool
	// lost says why the job did not run; nil when it did.
	lost error
}

// runDeadlineJob decides and, when current, runs firing f on its entity's
// lane, under ctx, the delivery's context: it reads the live rule, the
// entity's current revision and the rule's record, and saves the record
// after on_deadline ran, behind a revision check, within recordSaveBudget of
// a stop. A failed read or save is the rule's outcome's error, settled as a
// message's would be. A panic, a product action's included, is recovered and
// returned as the rule's outcome.
func (r *runState) runDeadlineJob(ctx context.Context, f deadlineFiring) (result deadlineResult) {
	if r.haltReason() != "" {
		return deadlineResult{lost: errIntakeStopped}
	}
	if err := ctx.Err(); err != nil {
		return deadlineResult{lost: fmt.Errorf("the delivery ended before its firing was decided: %w", err)}
	}
	rule := r.p.liveEntityRule(f.RuleID)
	result.rule.rule = rule
	var attempted bool
	defer func() {
		if recovered := recover(); recovered != nil {
			// An action called before the panic may have had its effect, so
			// the list counts as run and is announced; nothing was saved.
			result = deadlineResult{outcome: outcomeFire, ran: attempted, rule: ruleOutcome{rule: rule, panicked: true,
				err: fmt.Errorf("rule %q: entity %s: deadline panicked: %v", f.RuleID, f.EntityID, recovered)}}
		}
		result.rule.attempted = attempted
	}()
	fail := func(err error) deadlineResult {
		return deadlineResult{outcome: outcomeStale, rule: ruleOutcome{rule: rule, err: err}}
	}
	if rule == nil {
		return deadlineResult{outcome: outcomeStale}
	}
	var current uint64
	var entry jetstream.KeyValueEntry
	switch got, err := r.entity.reader.Get(ctx, f.EntityID); {
	case err == nil:
		entry, current = got, got.Revision()
	case !natsclient.IsKVNotFoundError(err):
		return fail(errs.WrapTransient(fmt.Errorf("rule %q: read entity %s: %w", f.RuleID, f.EntityID, err),
			processorName, "deadline", "read entity"))
	}
	var saved *MatchState
	stored, revision, err := r.states.read(ctx, rule.def.ID, f.EntityID)
	switch {
	case err == nil:
		saved = &stored
	case !errors.Is(err, ErrStateNotFound):
		return fail(fmt.Errorf("rule %q: entity %s: read the record: %w", f.RuleID, f.EntityID, err))
	}
	outcome := deadlineVerdict(rule, saved, f, current)
	if outcome != outcomeFire {
		return deadlineResult{outcome: outcome, rule: ruleOutcome{rule: rule}}
	}
	var entity gtypes.EntityState
	if err := gtypes.UnmarshalEntityState(f.EntityID, entry.Value(), &entity); err != nil {
		return fail(errs.WrapInvalid(fmt.Errorf("rule %q: entity %s at revision %d: %w", f.RuleID, f.EntityID,
			current, err), processorName, "deadline", "decode entity"))
	}
	next, fired, err := r.executor.runDeadline(ctx, rule, stored, &entity, time.Now(), &attempted)
	result = deadlineResult{outcome: outcomeFire, ran: err == nil, rule: ruleOutcome{rule: rule, err: err,
		step: recorded{kind: fireDeadline, fired: fired}}}
	if err != nil {
		return result
	}
	// The actions have run: the record of them is saved even when the
	// caller has stopped meanwhile, within a bound.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordSaveBudget)
	defer cancel()
	if err := r.states.save(saveCtx, next, revision); err != nil {
		result.rule.err = fmt.Errorf("rule %q: entity %s: save the record: %w", f.RuleID, f.EntityID, err)
		return result
	}
	result.rule.step.save = &next
	return result
}

// liveEntityRule is the live set's enabled entity rule with ID id; nil when
// it has none.
func (p *Processor) liveEntityRule(id string) *Rule {
	for _, r := range p.set.Load().entityRules {
		if r.def.ID == id {
			return r
		}
	}
	return nil
}

// deadlineWork is the deadline input's delivery work: it decodes the firing,
// runs its job on the entity's lane and returns the settlement its outcome
// calls for. A body that does not decode is terminated and declared. A stale
// firing is acknowledged and counted; a waiting one is delivered again after
// the input's retry delay and counted; one that ran on_deadline is announced
// and counted, and then settled by its rule's outcome as a message is. A
// job the lane did not run is left unsettled (quarantined).
func (in *streamInput) deadlineWork(ctx context.Context, _ jetstream.Msg, data []byte) (natsclient.DeliveryDecision, error) {
	p, run := in.p, in.run
	f, err := decodeDeadlineFiring(data)
	if err != nil {
		v := verdict{decision: natsclient.DeliveryDecisionTerminate, reason: reasonDecode, cause: err}
		p.recordFailure(in.port, v, "", "", failureOutcome(v, false))
		return v.decision, v.cause
	}
	done := make(chan deadlineResult, 1)
	job := func(context.Context) { done <- run.runDeadlineJob(ctx, f) }
	if err := run.pool.SubmitBlocking(ctx, f.EntityID, job); err != nil {
		return natsclient.DeliveryDecisionQuarantine, fmt.Errorf("the firing did not reach its lane: %w", err)
	}
	result := <-done
	if result.lost != nil {
		return natsclient.DeliveryDecisionQuarantine, result.lost
	}
	count := func(status string) { p.metrics.deadlines.WithLabelValues(p.packID, status).Inc() }
	if result.rule.err == nil {
		switch result.outcome {
		case outcomeStale:
			count(deadlineStale)
			return natsclient.DeliveryDecisionAck, nil
		case outcomeWaiting:
			count(deadlineWaiting)
			return natsclient.DeliveryDecisionRetry, errDeadlineWaiting
		}
	}
	if result.ran {
		count(deadlineFired)
		run.announceFirings(ctx, f.EntityID, slog.Uint64("entity_revision", f.EntityRevision),
			[]ruleOutcome{result.rule}, p.metrics.failures)
	}
	if result.rule.err == nil {
		return natsclient.DeliveryDecisionAck, nil
	}
	v := decide([]ruleOutcome{result.rule}, false)
	if v.decision != natsclient.DeliveryDecisionAck {
		p.recordFailure(in.port, v, f.EntityID, "", failureOutcome(v, false))
	}
	return v.decision, v.cause
}
