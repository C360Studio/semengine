package rule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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

// entityInput is the processor's entity input: the follower of ENTITY_STATES
// that delivers each write and delete of an entity, keys only, and publishes
// the pack's readiness under readiness.RuleKey(pack ID), and the reader each
// job reads the entity through when it runs.
//
// Each delivered entry ends one way. Deliver completes a key the KV key
// validator refuses, a write no enabled entity rule matches, and such a
// delete when the pack has no message input. Every other entry goes to its
// key's lane, where its job completes it once its rules, actions and saves
// have run, whatever the outcome: Complete for a write decoded at its own
// revision and for a delete, CompleteUnread for every other write, which
// leaves damage recorded for the key in place. A folded write that a delete
// of its key supersedes is completed by the delete. An entry is left
// incomplete only when the processor has stopped taking input, when its
// submit, or a delete's admission against the folded writes, is refused
// because the follower stopped, when a retry is cut short by a stop, while
// it holds a recovery still owed, or while it is still folded when the
// processor stops; the next start's replay redoes it.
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

	// recovering holds each key whose admitted recovery is still owed: a
	// replayed write read as gone or newer passes it to the key's later
	// jobs, and the replayed revision stays incomplete until the recovery
	// runs, ends at a delete or fails. Lanes of different keys use it at once.
	mu         sync.Mutex
	recovering map[string]struct{}
}

// entityJob is one entry's work on its key's lane: the key, the delivered
// revision, whether it is a delete, whether it is the key's admitted
// recovery, and the live set's enabled entity rules its key matches, in order,
// read when the job is made.
type entityJob struct {
	key       string
	revision  uint64
	deleted   bool
	bootstrap bool
	rules     []*Rule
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
// signals. Failed reports nothing unresolved: no entity write is delivered
// again, so a failure is final and is counted where it happens, not held.
func (p *Processor) openEntityInput(ctx context.Context) (*entityInput, error) {
	in := &entityInput{recovering: map[string]struct{}{}}
	f, err := follower.Open(ctx, follower.Config{
		Client:          p.client,
		Key:             readiness.RuleKey(p.packID),
		StartupAttempts: p.startupAttempts,
		StartupInterval: p.startupInterval,
		Deliver:         in.deliver,
		Failed:          func() (int64, map[string]uint64) { return 0, nil },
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
// nothing and leaves the entry incomplete. A panic outside every rule's
// evaluation is counted, ends any recovery owed for the key, and completes
// the entry. Each job that ran counts one entity update once it is done.
func (in *entityInput) runJob(ctx context.Context, job entityJob) {
	r := in.run
	if r.haltReason() != "" || ctx.Err() != nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			in.declare(job, reasonPanic, "", fmt.Errorf("the entity's evaluation panicked outside a rule: %v", recovered))
			in.endRecovery(job.key)
			in.complete(job, job.deleted)
		}
		// Counted once the update's work has settled, whatever its outcome.
		r.p.metrics.entityUpdates.WithLabelValues(r.p.packID).Inc()
	}()
	if job.deleted {
		in.applyDelete(ctx, job)
		return
	}
	in.applyPut(ctx, job)
}

// applyPut reads the entity and, when the read is at the delivered revision
// and decodes, evaluates the job's rules over it; a recovery owed for the key
// rides on the evaluation. A read retried after a transient failure, a read
// that finds the key gone or at another revision, and a value that does not
// decode evaluate nothing.
func (in *entityInput) applyPut(ctx context.Context, job entityJob) {
	recovery := job.bootstrap || in.owesRecovery(job.key)
	entry, err := in.read(ctx, job.key)
	switch {
	case errors.Is(err, errRetryStopped):
		in.declare(job, reasonExhausted, "", fmt.Errorf("%w; the next start's replay evaluates it again", err))
		return
	case err != nil:
		in.declare(job, reasonExhausted, "", err)
		in.endRecovery(job.key)
		in.follower.CompleteUnread(job.key, job.revision)
		return
	case entry == nil || entry.Revision() != job.revision:
		// The key is gone or holds another revision (newer, as revisions
		// ascend): a later entry of the key does its work. A recovery owed
		// stays owed, and the revision holding it stays incomplete, until
		// then.
		if recovery {
			in.oweRecovery(job.key)
			return
		}
		in.follower.CompleteUnread(job.key, job.revision)
		return
	}
	in.run.p.lifecycle.CountInput(len(entry.Value()))
	var entity graph.EntityState
	if err := graph.UnmarshalEntityState(job.key, entry.Value(), &entity); err != nil {
		in.reportDamaged(job.key, job.revision, err)
		in.endRecovery(job.key)
		in.follower.CompleteUnread(job.key, job.revision)
		return
	}
	ev := evaluation{key: job.key, entity: &entity, revision: job.revision, bootstrap: recovery, now: time.Now()}
	outcomes, stopped := in.evaluate(ctx, job, ev)
	in.settle(ctx, job, outcomes)
	if stopped {
		return
	}
	in.endRecovery(job.key)
	in.follower.Complete(job.key, job.revision)
}

// applyDelete applies a delete or purge as delivered, never reading the
// entity: each matching rule with a record is evaluated as not matching, so a
// saved match exits, and then every record of the pack for the entity is
// deleted when a rule had one, when a rule's record could not be read, or
// when the pack has a message input, whose rules key records by entity too.
// It ends any recovery owed for the key. A delete whose retry a stop cut
// short deletes no record and stays incomplete: the rule it cut short ran
// nothing, and the next start's replay of the tombstone runs its exit, which
// needs the record.
func (in *entityInput) applyDelete(ctx context.Context, job entityJob) {
	in.endRecovery(job.key)
	ev := evaluation{key: job.key, revision: job.revision, deleted: true, now: time.Now()}
	outcomes, stopped := in.evaluate(ctx, job, ev)
	listRecords := in.run.p.hasMessageInput()
	for _, o := range outcomes {
		listRecords = listRecords || o.step.save != nil || o.err != nil
	}
	if listRecords && !stopped {
		if err := in.run.states.DeleteAllForEntity(ctx, job.key); err != nil {
			in.declare(job, reasonSave, "", fmt.Errorf("delete the deleted entity's records: %w", err))
		}
	}
	in.settle(ctx, job, outcomes)
	if !stopped {
		in.follower.Complete(job.key, job.revision)
	}
}

// evaluate evaluates each of the job's rules for ev, in order. A rule
// whose evaluation failed transiently before any action is evaluated again
// alone, on the same ev, up to entityAttempts times; no retry waits once the
// processor has stopped taking input, and stopped then says so. A rule that
// attempted an action is never evaluated again for ev.
func (in *entityInput) evaluate(ctx context.Context, job entityJob, ev evaluation) (outcomes []ruleOutcome, stopped bool) {
	r := in.run
	outcomes = make([]ruleOutcome, 0, len(job.rules))
	for _, rule := range job.rules {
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

// settle announces the job's firings and declares each rule that failed.
func (in *entityInput) settle(ctx context.Context, job entityJob, outcomes []ruleOutcome) {
	in.run.announceFirings(ctx, job.key, slog.Uint64("revision", job.revision), outcomes, in.run.p.metrics.entityFailures)
	for _, o := range outcomes {
		if o.err == nil {
			continue
		}
		in.declare(job, entityFailureReason(o), o.rule.def.ID, o.err)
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
// value or a delete was applied, else unread.
func (in *entityInput) complete(job entityJob, read bool) {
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

// owesRecovery, oweRecovery and endRecovery read, record and end the
// recovery owed for key.
func (in *entityInput) owesRecovery(key string) bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	_, owed := in.recovering[key]
	return owed
}

func (in *entityInput) oweRecovery(key string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.recovering[key] = struct{}{}
}

func (in *entityInput) endRecovery(key string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	delete(in.recovering, key)
}

// follow runs the entity follower, when there is one, on a goroutine of its
// own under a child of runCtx, which stopEntityInput ends, as does an
// interruption that stops the processor taking input, before or after. With
// a debounce window it first runs the coalescer the same way, under a child
// of its own that only stopEntityInput ends.
func (r *runState) follow(runCtx context.Context) {
	if r.entity == nil {
		return
	}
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
// same for the coalescer, so nothing is folded after it stops; writes still
// folded then stay incomplete, and the next start's replay evaluates them. A
// follower or coalescer that never ran, or was already joined, needs
// nothing. If ctx ends first it returns ctx's error with what is left kept,
// and a later call waits again.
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
	if stopFolding == nil {
		return nil
	}
	stopFolding()
	select {
	case <-folding:
	case <-ctx.Done():
		return ctx.Err()
	}
	r.mu.Lock()
	r.stopFolding, r.foldingDone = nil, nil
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
