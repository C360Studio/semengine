package rule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/internal/revcoalesce"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// entityAttempts bounds the tries of an entity read, and of one rule's
// evaluation that failed transiently before any action, in one job;
// entityRetryDelays are the waits before the second and the third.
const entityAttempts = 3

var entityRetryDelays = [entityAttempts - 1]time.Duration{time.Second, 2 * time.Second}

// entityRetryInterval is how often the updates waiting after their tries ran
// out are handed to their lanes again.
const entityRetryInterval = 5 * time.Second

// entityInput is the processor's entity input: the follower of ENTITY_STATES
// that delivers each write and delete of an entity, keys only, and publishes
// the pack's readiness under readiness.RuleKey(pack ID), and the reader each
// job reads the entity through when it runs.
//
// Each delivered entry ends one way. Deliver completes a key the KV key
// validator refuses, a write no enabled entity rule matches, and such a
// delete when the pack has no message input. Every other entry goes to its
// key's lane, where its job completes it once its rules, actions and saves
// have run: Complete for a write decoded at its own revision and for a
// delete, CompleteUnread for every other write, which leaves damage recorded
// for the key in place. A folded write that a delete of its key supersedes is
// completed by the delete. An entry is left incomplete when the processor has
// stopped taking input, when its submit, or a delete's admission against the
// folded writes, is refused because the follower stopped, when a retry is cut
// short by a stop, while it holds a recovery still owed, or while it is still
// folded when the processor stops; the next start's replay redoes it. It is
// also left incomplete while it waits after a read, a rule's evaluation or a
// delete's record cleanup failed after its last try (wait): the retry driver
// hands it to its lane again every entityRetryInterval until it completes or
// a later entry of the key completes it.
type entityInput struct {
	// follower and reader are set once, by openEntityInput, and run by
	// newRunState, all before the follower runs.
	follower *follower.Follower
	reader   kvcatalog.CatalogReader
	run      *runState
	// coalescer folds the live writes of each key matched by an entity
	// rule, with debounce_delay_ms above 0; nil without.
	coalescer *revcoalesce.Coalescer
	// foldGate, a one-slot semaphore, orders a delete's admission against
	// the coalescer's callback: Deliver holds it while it drops the key's
	// folded write and records the delete in deletedAt, and the callback
	// holds it while it checks an entry against deletedAt and submits it.
	// So a folded write is either on its lane before the delete is
	// submitted, or dropped. deletedAt holds the greatest admitted delete
	// revision of each key matched by an entity rule, and the callback
	// clears it as it returns: a delete admitted before a batch was taken
	// had already dropped its key's folded write, so it concerns only a
	// batch taken before it. Both are nil without a coalescer.
	//
	// shortcut: deletedAt keeps every key deleted since the last batch, so a
	// long run of deletes with no live write holds one entry per deleted
	// key until the next batch; bound it if a deployment deletes far more
	// entities than it writes with debounce on.
	foldGate  chan struct{}
	deletedAt map[string]uint64

	// live and admitted are Deliver's alone, on the follower's goroutine:
	// live is set at the first entry after the replay, and admitted holds
	// each key whose first replay entry matched an entity rule until then.
	live     bool
	admitted map[string]struct{}

	// retrier hands the waiting updates to their lanes once per
	// entityRetryInterval; set once, by openEntityInput.
	retrier *revcoalesce.Coalescer

	// mu guards the maps below and seq; lanes of different keys, the
	// retrier and the follower's Failed use them at once.
	mu sync.Mutex
	// recovering holds, for each key whose admitted recovery is still owed,
	// which rules owe it. A replayed write read as gone or newer passes it to
	// the key's later jobs, and the replayed revision stays incomplete until
	// every owed recovery runs or the key's delete ends them.
	recovering map[string]recoveryOwed
	// waiting holds each key's update that waits after its tries ran out,
	// and held the latest later entry of a key whose delete waits, which runs
	// once that delete completes. seq numbers each wait, so a retry queued
	// for an earlier one does nothing.
	waiting map[string]waitingUpdate
	held    map[string]entityJob
	seq     uint64
}

// recoveryOwed is the rules of a key that still owe their recovery: every
// rule, or the rules named.
type recoveryOwed struct {
	all   bool
	rules map[string]struct{}
}

func (o recoveryOwed) owes(rule string) bool {
	_, named := o.rules[rule]
	return o.all || named
}

// waitingUpdate is an update that waits after its tries ran out: its
// revision, whether it is a delete, and what is still owed. With cleanup a
// delete owes only the deletion of its entity's records, no evaluation;
// otherwise it owes the evaluation of the rules named, every rule when none
// is (a read that failed), and a delete then its cleanup.
type waitingUpdate struct {
	seq      uint64
	revision uint64
	deleted  bool
	rules    []string
	cleanup  bool
}

// entityJob is one entry's work on its key's lane: the key, the delivered
// revision, whether it is a delete, whether it is the key's admitted
// recovery, and the live set's enabled entity rules its key matches, in order,
// read when the job is made. A retry of a waiting update carries the wait's
// seq instead, and its rules, the IDs of the rules it owes (owed, nil for
// every rule) and cleanup are read from the wait when it runs.
type entityJob struct {
	key       string
	revision  uint64
	deleted   bool
	bootstrap bool
	rules     []*Rule
	retry     uint64
	owed      []string
	cleanup   bool
}

// openEntityInput opens the pack's follower of ENTITY_STATES under ctx,
// waiting for the bucket within the configured startup wait, and the reader
// its jobs read entities through. It starts nothing: follow runs the
// follower. A bucket still absent after the wait fails it, classified
// transient.
//
// The follower watches keys only, since an entity is read when its rules are
// evaluated, and is given no metrics registry: a readiness gauge's name is
// derived from the status key, which holds the pack ID, and one gauge with a
// pack label for every pack would change the readiness gauges of every other
// producer. The envelope on GRAPH_STATUS and Health are the pack's readiness
// signals. Failed reports each waiting update as unresolved, under reason
// exhausted, so both read degraded while one waits.
func (p *Processor) openEntityInput(ctx context.Context) (*entityInput, error) {
	in := &entityInput{recovering: map[string]recoveryOwed{}, waiting: map[string]waitingUpdate{},
		held: map[string]entityJob{}}
	in.retrier = revcoalesce.New(entityRetryInterval, in.submitRetries)
	f, err := follower.Open(ctx, follower.Config{
		Client:          p.client,
		Key:             readiness.RuleKey(p.packID),
		StartupAttempts: p.startupAttempts,
		StartupInterval: p.startupInterval,
		Deliver:         in.deliver,
		Failed:          in.failed,
		KeysOnly:        true,
	})
	if err != nil {
		return nil, errs.Wrap(err, processorName, "Start", "open the "+graph.BucketEntityStates+" follower of input "+p.entityPort)
	}
	reader, err := kvcatalog.OpenCatalogReader(ctx, p.client, graph.BucketEntityStates)
	if err != nil {
		return nil, errs.Wrap(err, processorName, "Start", "open the "+graph.BucketEntityStates+" reader of input "+p.entityPort)
	}
	in.follower, in.reader = f, reader
	if p.debounceDelay > 0 {
		in.coalescer = revcoalesce.New(p.debounceDelay, in.submitBatch)
		in.foldGate, in.deletedAt = make(chan struct{}, 1), map[string]uint64{}
	}
	return in, nil
}

// deliver is the follower's Deliver, on its Run goroutine, under its
// context. It admits the first replay entry of each key an entity rule
// matches as the key's recovery, and settles or submits the entry. With a
// debounce window, a live write an entity rule matches is folded instead,
// and a delete supersedes its key's folded write, in the coalescer or in a
// batch already taken (supersedeFolded); replay entries are never folded. A
// submit waits while the lane's queue is full; one refused because the
// follower's context ended or the pool stopped leaves the entry incomplete.
func (in *entityInput) deliver(ctx context.Context, e follower.Entry) {
	if !e.Replay && !in.live {
		in.live, in.admitted = true, nil
	}
	r := in.run
	if r.haltReason() != "" {
		return
	}
	if err := natsclient.ValidateKVLiteralKey(e.Key); err != nil {
		in.settleUnreadable(e, err)
		return
	}
	job := entityJob{key: e.Key, revision: e.Revision, deleted: e.Deleted, rules: r.p.entityRulesFor(e.Key)}
	if e.Deleted && in.coalescer != nil && len(job.rules) > 0 && !in.supersedeFolded(ctx, e.Key, e.Revision) {
		return
	}
	switch {
	case len(job.rules) == 0 && !e.Deleted:
		in.follower.CompleteUnread(e.Key, e.Revision)
		return
	case len(job.rules) == 0 && !r.p.hasMessageInput():
		in.follower.Complete(e.Key, e.Revision)
		return
	}
	if !e.Replay && !e.Deleted && in.coalescer != nil {
		in.coalescer.Add(e.Key, e.Revision)
		return
	}
	if e.Replay && len(job.rules) > 0 {
		if _, seen := in.admitted[e.Key]; !seen {
			if in.admitted == nil {
				in.admitted = map[string]struct{}{}
			}
			in.admitted[e.Key] = struct{}{}
			job.bootstrap = !e.Deleted
		}
	}
	in.submit(ctx, job)
}

// submit hands job to its key's lane under ctx, waiting while the lane's
// queue is full. A submit refused because ctx ended or the pool stopped
// leaves the entry incomplete.
func (in *entityInput) submit(ctx context.Context, job entityJob) {
	r := in.run
	if err := r.pool.SubmitBlocking(ctx, job.key, func(laneCtx context.Context) { in.runJob(laneCtx, job) }); err != nil {
		slog.Default().Debug("rule processor: entity entry not submitted; the next start's replay evaluates it",
			slog.String("pack_id", r.p.packID), slog.String("key", job.key), slog.Uint64("revision", job.revision),
			slog.Any("error", err))
	}
}

// supersedeFolded admits a delete of key at revision against the folded
// writes: it drops the key's folded write from the coalescer and records the
// delete, so the coalescer's callback submits no earlier revision of the key
// from a batch it took before. Completing the delete completes every revision
// it supersedes. It reports false, admitting nothing, when ctx ends first;
// the delete is then left incomplete.
func (in *entityInput) supersedeFolded(ctx context.Context, key string, revision uint64) bool {
	select {
	case in.foldGate <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	defer func() { <-in.foldGate }()
	in.coalescer.Remove(key)
	in.deletedAt[key] = max(in.deletedAt[key], revision)
	return true
}

// submitBatch is the coalescer's callback, on its Run goroutine: each folded
// key goes to its lane as one live write at the greatest revision delivered
// for it, whose completion completes every revision it folded. A key whose
// delete was admitted after the batch was taken, at a revision above the
// folded one, is not submitted: the delete is on the lane already and
// completes that revision. Once the processor has stopped taking input, or
// ctx has ended, it submits nothing more, leaving the rest incomplete.
func (in *entityInput) submitBatch(ctx context.Context, batch []revcoalesce.Entry) {
	defer in.forgetDeletes(ctx)
	for _, e := range batch {
		if in.run.haltReason() != "" || ctx.Err() != nil || !in.submitFolded(ctx, e) {
			return
		}
	}
}

// submitFolded submits one folded entry, unless a delete of its key above
// its revision was admitted, holding foldGate across the check and the
// submit. It reports false, submitting nothing, when ctx ends first.
func (in *entityInput) submitFolded(ctx context.Context, e revcoalesce.Entry) bool {
	select {
	case in.foldGate <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	defer func() { <-in.foldGate }()
	if deleted := in.deletedAt[e.Key]; deleted > e.Revision {
		slog.Default().Debug("rule processor: folded entity write superseded by its delete; the delete completes it",
			slog.String("pack_id", in.run.p.packID), slog.String("key", e.Key), slog.Uint64("revision", e.Revision),
			slog.Uint64("delete_revision", deleted))
		return true
	}
	in.submit(ctx, entityJob{key: e.Key, revision: e.Revision, rules: in.run.p.entityRulesFor(e.Key)})
	return ctx.Err() == nil
}

// forgetDeletes clears the deletes recorded for the batch the callback has
// handed on. Once ctx has ended nothing more is handed on, and it clears
// nothing.
func (in *entityInput) forgetDeletes(ctx context.Context) {
	select {
	case in.foldGate <- struct{}{}:
	case <-ctx.Done():
		return
	}
	clear(in.deletedAt)
	<-in.foldGate
}

// settleUnreadable settles an entry whose key the shared KV key validator
// refuses: such a key cannot be read back, so a write of it is recorded
// damaged and completed unread, and a delete, whose delivery cleared any
// record, completes. Queued on a lane, the write could be handled after the
// key's delete and record a key that no longer exists.
func (in *entityInput) settleUnreadable(e follower.Entry, invalid error) {
	if e.Deleted {
		in.follower.Complete(e.Key, e.Revision)
		return
	}
	in.reportDamaged(e.Key, e.Revision, errs.ClassifiedCodeDetail(errs.ErrorFatal, graph.ErrorCodeGraphStateResetRequired,
		map[string]any{"entity_ids": []string{e.Key}},
		&graph.StateContractError{Reason: graph.GraphStateReasonNoncanonicalEntityID, EntityID: e.Key, Err: invalid}))
	in.follower.CompleteUnread(e.Key, e.Revision)
}

// runJob is an entry's job on its key's lane, under the lane's context, the
// run context. Once the processor has stopped taking input it starts
// nothing and leaves the entry incomplete; a retry starts nothing once input
// has stopped at all. A later entry of a key whose delete waits is held
// behind it, and runs once the delete completes. A retry whose wait has
// ended, or was replaced by a later one, does nothing. A panic outside every
// rule's evaluation is counted, ends any recovery owed for the key, and
// completes the entry. Each delivered entry's job counts one entity update
// once it is done; a retry counts none.
func (in *entityInput) runJob(ctx context.Context, job entityJob) {
	r := in.run
	if r.haltReason() != "" || ctx.Err() != nil {
		return
	}
	if job.retry != 0 {
		if r.inputHasStopped() || !in.loadRetry(&job) {
			return
		}
	} else if in.holdBehindDelete(job) {
		return
	}
	in.applyJob(ctx, job)
	if held, ok := in.takeHeld(job.key); ok {
		in.runJob(ctx, held)
	}
}

// applyJob applies job and counts it.
func (in *entityInput) applyJob(ctx context.Context, job entityJob) {
	r := in.run
	defer func() {
		if recovered := recover(); recovered != nil {
			in.declare(job, reasonPanic, "", fmt.Errorf("the entity's evaluation panicked outside a rule: %v", recovered))
			in.endRecovery(job.key)
			in.complete(job, job.deleted)
		}
		if job.retry == 0 {
			// Counted once the update's work has settled, whatever its outcome.
			r.p.metrics.entityUpdates.WithLabelValues(r.p.packID).Inc()
		}
	}()
	if job.deleted {
		in.applyDelete(ctx, job)
		return
	}
	in.applyPut(ctx, job)
}

// applyPut reads the entity and, when the read is at the delivered revision
// and decodes, evaluates the job's rules over it, each rule that still owes
// the key's recovery as a bootstrap snapshot. A read retried after a
// transient failure, a read that finds the key gone or at another revision,
// and a value that does not decode evaluate nothing. A read or a rule whose
// tries ran out leaves the revision waiting, owing the read or that rule.
func (in *entityInput) applyPut(ctx context.Context, job entityJob) {
	if job.bootstrap {
		in.oweRecovery(job.key, recoveryOwed{all: true})
	}
	entry, err := in.read(ctx, job.key)
	switch {
	case errors.Is(err, errRetryStopped):
		in.declare(job, reasonExhausted, "", fmt.Errorf("%w; the next start's replay evaluates it again", err))
		return
	case err != nil:
		// A retry keeps owing only what it owed: a rule that already
		// attempted its action for this revision is never owed again, even
		// when its save failed.
		if in.wait(job, job.owed, false) {
			in.declare(job, reasonExhausted, "", err)
		}
		return
	case entry == nil || entry.Revision() != job.revision:
		// The key is gone or holds another revision (newer, as revisions
		// ascend): a later entry of the key does its work. A recovery owed
		// stays owed, and the revision holding it stays incomplete, until
		// then.
		if in.owesAnyRecovery(job.key) {
			return
		}
		in.complete(job, false)
		return
	}
	in.run.p.lifecycle.CountInput(len(entry.Value()))
	var entity graph.EntityState
	if err := graph.UnmarshalEntityState(job.key, entry.Value(), &entity); err != nil {
		in.reportDamaged(job.key, job.revision, err)
		in.endRecovery(job.key)
		in.complete(job, false)
		return
	}
	ev := evaluation{key: job.key, entity: &entity, revision: job.revision, now: time.Now()}
	outcomes, stopped := in.evaluate(ctx, job, ev)
	owed := in.settle(ctx, job, outcomes, stopped)
	if stopped {
		return
	}
	in.settleRecovery(job.key, outcomes)
	if len(owed) > 0 {
		in.waitOwed(job, owed)
		return
	}
	in.complete(job, true)
}

// applyDelete applies a delete or purge as delivered, never reading the
// entity: each matching rule with a record is evaluated as not matching, so a
// saved match exits, and then every record of the pack for the entity is
// deleted when a rule had one, when a rule's record could not be read, when
// the pack has a message input, whose rules key records by entity too, or on
// a retry. It ends any recovery owed for the key. A delete whose retry a stop
// cut short deletes no record and stays incomplete: the rule it cut short ran
// nothing, and the next start's replay of the tombstone runs its exit, which
// needs the record. A rule whose tries ran out leaves the delete waiting with
// its records kept, owing that rule; a cleanup that failed leaves it waiting,
// owing the cleanup alone, which evaluates no rule again.
func (in *entityInput) applyDelete(ctx context.Context, job entityJob) {
	in.endRecovery(job.key)
	listRecords := in.run.p.hasMessageInput() || job.retry != 0
	var outcomes []ruleOutcome
	if !job.cleanup {
		var stopped bool
		ev := evaluation{key: job.key, revision: job.revision, deleted: true, now: time.Now()}
		outcomes, stopped = in.evaluate(ctx, job, ev)
		if stopped || ranOut(outcomes) {
			if owed := in.settle(ctx, job, outcomes, stopped); len(owed) > 0 {
				in.waitOwed(job, owed)
			}
			return
		}
		for _, o := range outcomes {
			listRecords = listRecords || o.step.save != nil || o.err != nil
		}
	}
	if listRecords {
		if err := in.run.states.DeleteAllForEntity(ctx, job.key); err != nil {
			err = fmt.Errorf("delete the deleted entity's records: %w", err)
			if in.wait(job, nil, true) {
				in.declare(job, reasonSave, "", err)
			} else {
				in.stillWaiting(job, "", err)
			}
			in.settle(ctx, job, outcomes, false)
			return
		}
	}
	in.settle(ctx, job, outcomes, false)
	in.complete(job, true)
}

// ranOut reports whether a rule's tries ran out in outcomes.
func ranOut(outcomes []ruleOutcome) bool {
	return slices.ContainsFunc(outcomes, func(o ruleOutcome) bool {
		return o.err != nil && entityFailureReason(o) == reasonExhausted
	})
}

// evaluate evaluates each of the job's rules for ev, in order, a put as a
// bootstrap snapshot for each rule that still owes the key's recovery. A
// rule whose evaluation failed transiently before any action is evaluated
// again alone, on the same ev, up to entityAttempts times; no retry waits
// once the processor has stopped taking input, and stopped then says so. A
// rule that attempted an action is never evaluated again for ev.
func (in *entityInput) evaluate(ctx context.Context, job entityJob, ev evaluation) (outcomes []ruleOutcome, stopped bool) {
	r := in.run
	owed := in.owedRecovery(job.key)
	outcomes = make([]ruleOutcome, 0, len(job.rules))
	for _, rule := range job.rules {
		ev.bootstrap = !ev.deleted && owed.owes(rule.def.ID)
		var o ruleOutcome
		for attempt := 1; ; attempt++ {
			o = evaluateEntityRule(ctx, r.executor, r.states, rule, ev)
			if o.err == nil || o.panicked || o.attempted || !errs.IsTransient(o.err) || attempt == entityAttempts {
				break
			}
			if !r.waitRetry(ctx, attempt) {
				stopped = true
				o.err = fmt.Errorf("%w: %w", errRetryStopped, o.err)
				break
			}
		}
		outcomes = append(outcomes, o)
	}
	return outcomes, stopped
}

// settle announces the job's firings and declares each rule that failed,
// except a rule whose tries ran out with no stop cutting them short: those
// are returned, still owed, for the caller to wait on (waitOwed).
func (in *entityInput) settle(ctx context.Context, job entityJob, outcomes []ruleOutcome, stopped bool) []ruleOutcome {
	in.run.announceFirings(ctx, job.key, slog.Uint64("revision", job.revision), outcomes, in.run.p.metrics.entityFailures)
	var owed []ruleOutcome
	for _, o := range outcomes {
		if o.err == nil {
			continue
		}
		reason := entityFailureReason(o)
		if reason == reasonExhausted && !stopped {
			owed = append(owed, o)
			continue
		}
		in.declare(job, reason, o.rule.def.ID, o.err)
	}
	return owed
}

// waitOwed leaves job waiting on the rules of owed, whose tries ran out, and
// declares each, unless the key was already waiting.
func (in *entityInput) waitOwed(job entityJob, owed []ruleOutcome) {
	rules := make([]string, 0, len(owed))
	for _, o := range owed {
		rules = append(rules, o.rule.def.ID)
	}
	first := in.wait(job, rules, false)
	for _, o := range owed {
		if first {
			in.declare(job, reasonExhausted, o.rule.def.ID, o.err)
		} else {
			in.stillWaiting(job, o.rule.def.ID, o.err)
		}
	}
}

// entityFailureReason is the reason a rule's failed evaluation of an entity
// is counted under: panic, conflict (checked before the class), save when its
// own actions ran, exhausted for a transient failure tried as often as
// allowed or cut short by a stop, else invalid.
func entityFailureReason(o ruleOutcome) string {
	switch {
	case o.panicked:
		return reasonPanic
	case errors.Is(o.err, errs.ErrRevisionMismatch):
		return reasonConflict
	case o.attempted:
		return reasonSave
	case errs.IsTransient(o.err), errors.Is(o.err, errRetryStopped):
		return reasonExhausted
	default:
		return reasonInvalid
	}
}

// evaluateEntityRule is one rule's evaluation of an entity write or delete.
// A panic in it, a product action's included, is recovered here and returned
// as the rule's outcome, so the rules after it are still evaluated. Whether
// an action's handler was called before the panic is kept.
func evaluateEntityRule(ctx context.Context, executor *actionExecutor, states *StateTracker, r *Rule, ev evaluation,
) (outcome ruleOutcome) {
	outcome.rule = r
	var attempted bool
	ev.attempted = &attempted
	defer func() {
		if recovered := recover(); recovered != nil {
			outcome = ruleOutcome{rule: r, panicked: true,
				err: fmt.Errorf("rule %q: entity %s at revision %d: evaluation panicked: %v", r.def.ID, ev.key, ev.revision, recovered)}
		}
		outcome.attempted = attempted
	}()
	outcome.step, outcome.err = executor.evaluate(ctx, states, r, ev)
	return outcome
}

// errRetryStopped says a retry was not tried because the processor stopped
// taking input.
var errRetryStopped = errors.New("not tried again: the processor has stopped taking input")

// read reads key's current entry: nil and no error when the key is gone. A
// failed read, other than one finding the key gone, is tried again up to
// entityAttempts times, since a later read can succeed; the last failure is
// returned, or errRetryStopped joined with it when a stop cut the retries
// short.
func (in *entityInput) read(ctx context.Context, key string) (jetstream.KeyValueEntry, error) {
	for attempt := 1; ; attempt++ {
		entry, err := in.reader.Get(ctx, key)
		switch {
		case err == nil:
			return entry, nil
		case natsclient.IsKVNotFoundError(err):
			return nil, nil
		case attempt == entityAttempts:
			return nil, fmt.Errorf("read %s after %d attempts: %w", key, attempt, err)
		}
		if !in.run.waitRetry(ctx, attempt) {
			return nil, fmt.Errorf("read %s: %w: %w", key, errRetryStopped, err)
		}
	}
}

// waitRetry waits the delay before attempt+1 and reports true, or reports
// false at once when the processor has stopped taking input or ctx has
// ended.
func (r *runState) waitRetry(ctx context.Context, attempt int) bool {
	select {
	case <-r.inputStopped:
		return false
	default:
	}
	timer := time.NewTimer(entityRetryDelays[attempt-1])
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-r.inputStopped:
		return false
	case <-ctx.Done():
		return false
	}
}

// complete completes the job's revision: as read when read says a valid
// value or a delete was applied, else unread. A wait of the key at or below
// the revision ends first, as the completion covers it.
func (in *entityInput) complete(job entityJob, read bool) {
	in.endWait(job.key, job.revision)
	if read {
		in.follower.Complete(job.key, job.revision)
		return
	}
	in.follower.CompleteUnread(job.key, job.revision)
}

// reportDamaged records key's value at revision damaged in the follower,
// which names it in Health until a higher valid write or a delete of the
// key, and counts it (reason damaged); the first report of the key also logs
// at Error and counts one shell error.
func (in *entityInput) reportDamaged(key string, revision uint64, refusal error) {
	p := in.run.p
	p.metrics.entityFailures.WithLabelValues(p.packID, reasonDamaged).Inc()
	if !in.follower.ReportDamaged(key, revision, refusal) {
		return
	}
	p.lifecycle.CountError()
	slog.Default().Error("rule processor: stored entity is damaged; its rules are not evaluated until a valid write or a delete",
		slog.String("pack_id", p.packID), slog.String("reason", reasonDamaged), slog.String("key", key),
		slog.Uint64("revision", revision), slog.Any("error", refusal))
}

// declare declares one failure on the entity path: one Error line naming
// the pack, rule (empty for none), key, revision and reason, one count of
// the reason and one shell error.
func (in *entityInput) declare(job entityJob, reason, rule string, cause error) {
	p := in.run.p
	slog.Default().Error("rule processor: entity update not fully handled; no entity write is delivered again",
		slog.String("pack_id", p.packID), slog.String("reason", reason), slog.String("rule_id", rule),
		slog.String("key", job.key), slog.Uint64("revision", job.revision), slog.Any("error", cause))
	p.metrics.entityFailures.WithLabelValues(p.packID, reason).Inc()
	p.lifecycle.CountError()
}

// owedRecovery, owesAnyRecovery, oweRecovery and endRecovery read, record
// and end the recovery owed for key.
func (in *entityInput) owedRecovery(key string) recoveryOwed {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.recovering[key]
}

func (in *entityInput) owesAnyRecovery(key string) bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	_, owed := in.recovering[key]
	return owed
}

func (in *entityInput) oweRecovery(key string, owed recoveryOwed) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.recovering[key] = owed
}

func (in *entityInput) endRecovery(key string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	delete(in.recovering, key)
}

// settleRecovery keeps owing key's recovery only for the rules that owed it
// and whose tries ran out in outcomes; a rule whose evaluation finished, or
// that is no longer in the live set, owes it no more.
func (in *entityInput) settleRecovery(key string, outcomes []ruleOutcome) {
	in.mu.Lock()
	defer in.mu.Unlock()
	owed, ok := in.recovering[key]
	if !ok {
		return
	}
	still := map[string]struct{}{}
	for _, o := range outcomes {
		if o.err != nil && entityFailureReason(o) == reasonExhausted && owed.owes(o.rule.def.ID) {
			still[o.rule.def.ID] = struct{}{}
		}
	}
	if len(still) == 0 {
		delete(in.recovering, key)
		return
	}
	in.recovering[key] = recoveryOwed{rules: still}
}

// wait leaves job's revision waiting, owing the rules named (every rule for
// none) or, with cleanup, a delete's cleanup alone, replacing any earlier
// wait of the key, and has the retrier hand it to the key's lane again. It
// reports whether the key was not waiting before, so the caller declares the
// failure once per wait, not on every retry.
func (in *entityInput) wait(job entityJob, rules []string, cleanup bool) (first bool) {
	in.mu.Lock()
	_, already := in.waiting[job.key]
	in.seq++
	in.waiting[job.key] = waitingUpdate{seq: in.seq, revision: job.revision, deleted: job.deleted, rules: rules,
		cleanup: cleanup}
	in.mu.Unlock()
	in.retrier.Add(job.key, job.revision)
	return !already
}

// stillWaiting logs, at Debug, a failure of an update whose key already
// waits: it was declared when the wait began.
func (in *entityInput) stillWaiting(job entityJob, rule string, cause error) {
	slog.Default().Debug("rule processor: entity update still fails; it waits to be evaluated again",
		slog.String("pack_id", in.run.p.packID), slog.String("rule_id", rule), slog.String("key", job.key),
		slog.Uint64("revision", job.revision), slog.Any("error", cause))
}

// endWait ends key's wait when it is at or below revision.
func (in *entityInput) endWait(key string, revision uint64) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if w, ok := in.waiting[key]; ok && w.revision <= revision {
		delete(in.waiting, key)
	}
}

// failed is the follower's Failed: one unresolved failure, reason
// exhausted, for each waiting key.
func (in *entityInput) failed() (int64, map[string]uint64) {
	in.mu.Lock()
	defer in.mu.Unlock()
	n := len(in.waiting)
	if n == 0 {
		return 0, nil
	}
	return int64(n), map[string]uint64{reasonExhausted: uint64(n)}
}

// holdBehindDelete holds job when its key's delete waits: nothing after the
// delete has run, so only the latest such entry is kept, and it runs once
// the delete completes (takeHeld). It reports whether job was held.
func (in *entityInput) holdBehindDelete(job entityJob) bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	w, ok := in.waiting[job.key]
	if !ok || !w.deleted || job.revision <= w.revision {
		return false
	}
	if held, ok := in.held[job.key]; !ok || held.revision < job.revision {
		in.held[job.key] = job
	}
	return true
}

// takeHeld takes key's held entry once no delete of the key waits.
func (in *entityInput) takeHeld(key string) (entityJob, bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	held, ok := in.held[key]
	if !ok {
		return entityJob{}, false
	}
	if w, waiting := in.waiting[key]; waiting && w.deleted {
		return entityJob{}, false
	}
	delete(in.held, key)
	return held, true
}

// loadRetry fills a retry job from its wait: the IDs of the rules still owed,
// those rules looked up by ID in the live set (every rule of the key when
// none is named), and whether only a cleanup is owed. It reports false when the wait has ended
// or a later one replaced it: the retry then does nothing.
func (in *entityInput) loadRetry(job *entityJob) bool {
	in.mu.Lock()
	w, ok := in.waiting[job.key]
	in.mu.Unlock()
	if !ok || w.seq != job.retry {
		return false
	}
	job.revision, job.deleted, job.owed, job.cleanup = w.revision, w.deleted, w.rules, w.cleanup
	job.rules = in.run.p.entityRulesFor(job.key)
	if w.rules != nil {
		job.rules = slices.DeleteFunc(job.rules, func(r *Rule) bool { return !slices.Contains(w.rules, r.def.ID) })
	}
	return true
}

// submitRetries is the retrier's callback, on its Run goroutine: each key it
// hands over that still waits goes to its lane as a retry carrying the
// wait's seq, waiting while the lane's queue is full. Once the processor has
// stopped taking input, or ctx has ended, it submits nothing more; the waits
// stay, and their revisions stay incomplete.
func (in *entityInput) submitRetries(ctx context.Context, batch []revcoalesce.Entry) {
	for _, e := range batch {
		if in.run.haltReason() != "" || in.run.inputHasStopped() || ctx.Err() != nil {
			return
		}
		in.mu.Lock()
		w, ok := in.waiting[e.Key]
		in.mu.Unlock()
		if !ok {
			continue
		}
		in.submit(ctx, entityJob{key: e.Key, revision: w.revision, deleted: w.deleted, retry: w.seq})
	}
}

// follow runs the entity follower, when there is one, on a goroutine of its
// own under a child of runCtx, which stopEntityInput ends, as does an
// interruption that stops the processor taking input, before or after. It
// first runs the retrier, and with a debounce window the coalescer, the same
// way, each under a child of its own that only stopEntityInput ends.
func (r *runState) follow(runCtx context.Context) {
	if r.entity == nil {
		return
	}
	retryCtx, stopRetrying := context.WithCancel(runCtx)
	retrying := make(chan struct{})
	r.mu.Lock()
	r.stopRetrying, r.retryingDone = stopRetrying, retrying
	r.mu.Unlock()
	go func() {
		defer close(retrying)
		r.entity.retrier.Run(retryCtx)
	}()
	if coalescer := r.entity.coalescer; coalescer != nil {
		foldCtx, stopFolding := context.WithCancel(runCtx)
		folding := make(chan struct{})
		r.mu.Lock()
		r.stopFolding, r.foldingDone = stopFolding, folding
		r.mu.Unlock()
		go func() {
			defer close(folding)
			coalescer.Run(foldCtx)
		}()
	}
	ctx, stop := context.WithCancel(runCtx)
	done := make(chan struct{})
	r.mu.Lock()
	r.stopFollower, r.followerDone = stop, done
	halted := r.halt != ""
	r.mu.Unlock()
	if halted {
		stop()
	}
	go func() {
		defer close(done)
		if err := r.entity.follower.Run(ctx); err != nil {
			slog.Default().Warn("rule processor: the ENTITY_STATES watch did not stop cleanly",
				slog.String("pack_id", r.p.packID), slog.Any("error", err))
		}
	}()
}

// stopEntityInput ends the entity follower's context and waits for its Run
// to return, which stops the watch and joins its heartbeat, then does the
// same for the coalescer, so nothing is folded after it stops, and for the
// retrier, so no retry is submitted after it stops; writes still folded and
// updates still waiting then stay incomplete, and the next start's replay
// evaluates them. A follower, coalescer or retrier that never ran, or was
// already joined, needs nothing. If ctx ends first it returns ctx's error
// with what is left kept, and a later call waits again.
func (r *runState) stopEntityInput(ctx context.Context) error {
	r.mu.Lock()
	stop, done := r.stopFollower, r.followerDone
	r.mu.Unlock()
	if stop != nil {
		stop()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
		r.mu.Lock()
		r.stopFollower, r.followerDone = nil, nil
		r.mu.Unlock()
	}
	r.mu.Lock()
	stopFolding, folding := r.stopFolding, r.foldingDone
	r.mu.Unlock()
	if stopFolding != nil {
		stopFolding()
		select {
		case <-folding:
		case <-ctx.Done():
			return ctx.Err()
		}
		r.mu.Lock()
		r.stopFolding, r.foldingDone = nil, nil
		r.mu.Unlock()
	}
	r.mu.Lock()
	stopRetrying, retrying := r.stopRetrying, r.retryingDone
	r.mu.Unlock()
	if stopRetrying == nil {
		return nil
	}
	stopRetrying()
	select {
	case <-retrying:
	case <-ctx.Done():
		return ctx.Err()
	}
	r.mu.Lock()
	r.stopRetrying, r.retryingDone = nil, nil
	r.mu.Unlock()
	return nil
}

// stuck is what Health reports as stuck: why the processor stopped taking
// input, empty when it has not, then each state the entity follower names.
// A nil run state reports nothing.
func (r *runState) stuck() []string {
	if r == nil {
		return nil
	}
	states := []string{r.haltReason(), r.sweepStuck()}
	if r.entity != nil {
		states = append(states, r.entity.follower.Stuck()...)
	}
	return states
}
