package rule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/c360studio/semengine/pkg/errs"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

// A firing that comes due while its rule is disabled, or missing from the
// live set, is settled stale and gone, while the rule's record still holds
// the pending deadline. The re-arm sweep restores the delivery of those
// pending deadlines when the rule becomes live again: at Start, or after an
// apply enables or adds it. It reads the rule's records and publishes each
// pending timer again with the record's own pair; it evaluates no rule,
// writes no record and runs no action. The normal firing path then decides
// the firing as any other.

const (
	// sweepAttempts bounds each listing, record read and timer publish of
	// the sweep, as entityAttempts bounds an entity read.
	sweepAttempts = entityAttempts
	// sweepStallAfter is how long a rule sweep may go without progress
	// before Health reports it: long enough for the retry waits and a
	// JetStream call, short enough to show a sweep stuck behind a lane.
	sweepStallAfter = time.Minute
)

// The steps of a rule sweep, as Health names them.
const (
	sweepListing    = "listing"
	sweepSubmitting = "submitting"
	sweepWaiting    = "waiting for records"
)

// sweepDeps is what the sweeper reads, publishes and submits through; the
// processor wires each to its store, deadline publisher and keyed pool.
type sweepDeps struct {
	// live is the live enabled entity rule with a deadline and ID id, or nil.
	live func(id string) *Rule
	// list returns the entity keys of the rule's records.
	list func(ctx context.Context, ruleID string) ([]string, error)
	// read returns the rule's record for key, or nil when it has none.
	read func(ctx context.Context, ruleID, key string) (*MatchState, error)
	// arm publishes the timer of the pending deadline again, falling due no
	// earlier than notBefore.
	arm func(ctx context.Context, r *Rule, key string, pending PendingDeadline, notBefore time.Time) error
	// submit hands job to key's lane, waiting while the lane is full.
	submit func(ctx context.Context, key string, job laneJob) error
	// wait waits before attempt+1, reporting false when the sweep stops.
	wait func(ctx context.Context, attempt int) bool
	// fail logs and counts an exhausted listing (key empty) or record.
	fail func(ruleID, key string, err error)
}

// ruleSweep is the progress of one rule's sweep.
type ruleSweep struct {
	rule                                string
	step                                string
	listed, submitted, completed        int
	rearmed, skipped, failed, cancelled int
}

// sweepEnding is what one record's re-arm came to.
type sweepEnding int

const (
	sweepRearmed sweepEnding = iota + 1
	sweepSkipped
	sweepFailed
	sweepCancelled
)

// deadlineSweeper runs the re-arm sweeps of one run, one rule at a time, in
// the Run(ctx) shape: Run sweeps the rules asked for until its context ends.
type deadlineSweeper struct {
	packID string
	deps   sweepDeps

	// wake has one slot: request fills it, Run empties it.
	wake chan struct{}
	// changed has one slot: a record job filled it when it completed.
	changed chan struct{}

	// mu guards the fields below.
	mu        sync.Mutex
	requested []string
	current   *ruleSweep
	// progressAt is the time of the current sweep's last progress.
	progressAt time.Time
}

func newDeadlineSweeper(packID string, deps sweepDeps) *deadlineSweeper {
	return &deadlineSweeper{packID: packID, deps: deps, wake: make(chan struct{}, 1),
		changed: make(chan struct{}, 1)}
}

// request asks for a sweep of each rule in ids, after the ones already asked
// for; a rule asked for again before its sweep starts is swept once. It
// never waits and does no I/O.
func (s *deadlineSweeper) request(ids ...string) {
	if len(ids) == 0 {
		return
	}
	s.mu.Lock()
	for _, id := range ids {
		if !slices.Contains(s.requested, id) {
			s.requested = append(s.requested, id)
		}
	}
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// take returns the rules asked for and forgets them.
func (s *deadlineSweeper) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := s.requested
	s.requested = nil
	return ids
}

// Run sweeps each rule asked for, in turn, until ctx ends, and returns
// ctx.Err(). A nil ctx is refused before anything starts. Record jobs it
// submitted and that are still queued when ctx ends return without I/O; the
// keyed pool joins them.
func (s *deadlineSweeper) Run(ctx context.Context) error {
	if ctx == nil {
		return errs.WrapInvalid(errors.New("nil context"), processorName, "deadline sweep", "run")
	}
	for {
		for _, id := range s.take() {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.sweep(ctx, id)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.wake:
		}
	}
}

// sweep re-arms the pending deadlines of rule id's records, if id is a live
// deadline rule: it lists the records, submits one job per key to its lane
// and waits for the jobs to complete, or for ctx to end.
func (s *deadlineSweeper) sweep(ctx context.Context, id string) {
	r := s.deps.live(id)
	if r == nil {
		return
	}
	run := &ruleSweep{rule: id, step: sweepListing}
	s.mu.Lock()
	s.current, s.progressAt = run, time.Now()
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.current = nil
		s.mu.Unlock()
	}()

	var keys []string
	err := s.attempt(ctx, func() error {
		var err error
		keys, err = s.deps.list(ctx, id)
		return err
	})
	switch {
	case ctx.Err() != nil:
		s.cutShort(run)
		return
	case err != nil:
		s.deps.fail(id, "", fmt.Errorf("list the rule's records: %w", err))
		return
	}
	s.advance(func() { run.listed, run.step = len(keys), sweepSubmitting })
	slog.Default().Info("rule processor: deadline re-arm sweep started",
		slog.String("pack_id", s.packID), slog.String("rule_id", id), slog.Int("records", len(keys)))

	for _, key := range keys {
		job := func(context.Context) { s.complete(run, s.rearm(ctx, r, key)) }
		if err := s.deps.submit(ctx, key, job); err != nil {
			s.cutShort(run)
			return
		}
		s.advance(func() { run.submitted++ })
	}
	s.advance(func() { run.step = sweepWaiting })
	for !s.finished(run) {
		select {
		case <-ctx.Done():
			s.cutShort(run)
			return
		case <-s.changed:
		}
	}
	s.mu.Lock()
	done := *run
	s.mu.Unlock()
	if done.cancelled > 0 {
		// ctx ended, and every job returned before the wait above saw it.
		s.cutShort(run)
		return
	}
	slog.Default().Info("rule processor: deadline re-arm sweep finished",
		slog.String("pack_id", s.packID), slog.String("rule_id", id), slog.Int("records", done.listed),
		slog.Int("rearmed", done.rearmed), slog.Int("skipped", done.skipped), slog.Int("failed", done.failed))
}

// rearm publishes again the timer of key's pending deadline for r, when r's
// record for key matches with one and key is inside r's pattern.
func (s *deadlineSweeper) rearm(ctx context.Context, r *Rule, key string) sweepEnding {
	if ctx.Err() != nil {
		return sweepCancelled
	}
	if inside, err := semtypes.MatchEntityIDPattern(r.def.Entity.Pattern, key); err != nil || !inside {
		return sweepSkipped
	}
	var rec *MatchState
	err := s.attempt(ctx, func() error {
		var err error
		rec, err = s.deps.read(ctx, r.def.ID, key)
		return err
	})
	if err != nil {
		return s.failed(ctx, r.def.ID, key, fmt.Errorf("read the record: %w", err))
	}
	if rec == nil || !rec.IsMatching || rec.PendingDeadline == nil {
		return sweepSkipped
	}
	pending := *rec.PendingDeadline
	// A re-armed timer fires no sooner than a second from now, whether its
	// due time has passed or is just ahead; its body keeps the due time.
	rearm := func() error { return s.deps.arm(ctx, r, key, pending, time.Now().Add(time.Second)) }
	if err := s.attempt(ctx, rearm); err != nil {
		return s.failed(ctx, r.def.ID, key, fmt.Errorf("re-arm the pending deadline: %w", err))
	}
	return sweepRearmed
}

// failed reports a record's re-arm that ran out of attempts, or cancelled
// when ctx ended first.
func (s *deadlineSweeper) failed(ctx context.Context, ruleID, key string, err error) sweepEnding {
	if ctx.Err() != nil {
		return sweepCancelled
	}
	s.deps.fail(ruleID, key, err)
	return sweepFailed
}

// attempt runs op at most sweepAttempts times, again only after a transient
// failure, and counts each attempt as progress.
func (s *deadlineSweeper) attempt(ctx context.Context, op func() error) error {
	for attempt := 1; ; attempt++ {
		s.advance(func() {})
		err := op()
		if err == nil || !errs.IsTransient(err) || attempt == sweepAttempts || !s.deps.wait(ctx, attempt) {
			return err
		}
	}
}

// advance applies change under the lock and records progress now.
func (s *deadlineSweeper) advance(change func()) {
	s.mu.Lock()
	change()
	s.progressAt = time.Now()
	s.mu.Unlock()
}

// complete records a record job's ending for run and wakes the sweep.
func (s *deadlineSweeper) complete(run *ruleSweep, ending sweepEnding) {
	s.advance(func() {
		run.completed++
		switch ending {
		case sweepRearmed:
			run.rearmed++
		case sweepSkipped:
			run.skipped++
		case sweepFailed:
			run.failed++
		case sweepCancelled:
			run.cancelled++
		}
	})
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// finished says whether every job run submitted has completed.
func (s *deadlineSweeper) finished(run *ruleSweep) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return run.completed == run.submitted
}

// cutShort logs a rule sweep that stopped before it finished.
func (s *deadlineSweeper) cutShort(run *ruleSweep) {
	s.mu.Lock()
	cut := *run
	s.mu.Unlock()
	slog.Default().Info("rule processor: deadline re-arm sweep stopped before it finished; the next start sweeps again",
		slog.String("pack_id", s.packID), slog.String("rule_id", cut.rule), slog.String("step", cut.step),
		slog.Int("listed", cut.listed), slog.Int("submitted", cut.submitted), slog.Int("completed", cut.completed))
}

// stuck names the current rule sweep when it has made no progress for more
// than sweepStallAfter; empty otherwise, and for a nil sweeper.
func (s *deadlineSweeper) stuck() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.current
	if run == nil {
		return ""
	}
	age := time.Since(s.progressAt)
	if age <= sweepStallAfter {
		return ""
	}
	return fmt.Sprintf("deadline re-arm sweep of rule %s made no progress for %s: %s, %d listed, %d submitted, %d completed",
		run.rule, age.Round(time.Second), run.step, run.listed, run.submitted, run.completed)
}

// liveDeadlineRules are the IDs of set's enabled entity rules with a
// deadline that old has not as such, in set's order; every one when old is
// nil.
func liveDeadlineRules(old, set *ruleSet) []string {
	var ids []string
	for _, r := range set.entityRules {
		if r.deadline > 0 && (old == nil || !hasDeadlineRule(old, r.def.ID)) {
			ids = append(ids, r.def.ID)
		}
	}
	return ids
}

func hasDeadlineRule(set *ruleSet, id string) bool {
	for _, r := range set.entityRules {
		if r.def.ID == id && r.deadline > 0 {
			return true
		}
	}
	return false
}

// startSweeper starts the run's re-arm sweeper over deps under a context
// derived from runCtx, which endInput ends, and asks it to sweep ids; drain
// joins it. With input already stopped, the sweeper starts stopped.
func (r *runState) startSweeper(runCtx context.Context, deps sweepDeps, ids []string) {
	ctx, stop := context.WithCancel(runCtx)
	s := newDeadlineSweeper(r.p.packID, deps)
	s.request(ids...)
	done := make(chan struct{})
	r.mu.Lock()
	r.sweeper, r.stopSweep, r.sweepDone = s, stop, done
	if r.inputHasStopped() {
		stop()
	}
	r.mu.Unlock()
	go func() {
		defer close(done)
		_ = s.Run(ctx)
	}()
}

// requestSweep asks the run's sweeper, if started, to sweep ids; a nil run
// state, before Start, asks nothing, as Start sweeps every deadline rule.
func (r *runState) requestSweep(ids []string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	s := r.sweeper
	r.mu.Unlock()
	if s != nil {
		s.request(ids...)
	}
}

// sweepStuck is the sweeper's stuck state; empty for none.
func (r *runState) sweepStuck() string {
	r.mu.Lock()
	s := r.sweeper
	r.mu.Unlock()
	return s.stuck()
}

// joinSweeper waits for the sweeper's Run to return, or for ctx to end, and
// returns ctx's error then; a later call waits again.
func (r *runState) joinSweeper(ctx context.Context) error {
	r.mu.Lock()
	done := r.sweepDone
	r.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// sweepDeps wires the sweep to the run's record store, deadline publisher,
// keyed pool and retry wait, and its exhausted failures to the deadline
// input's failure count.
func (r *runState) sweepDeps() sweepDeps {
	return sweepDeps{
		live: func(id string) *Rule {
			if rule := r.p.liveEntityRule(id); rule != nil && rule.deadline > 0 {
				return rule
			}
			return nil
		},
		list: r.states.ruleKeys,
		read: func(ctx context.Context, ruleID, key string) (*MatchState, error) {
			rec, _, err := r.states.read(ctx, ruleID, key)
			switch {
			case errors.Is(err, ErrStateNotFound):
				return nil, nil
			case err != nil:
				return nil, err
			}
			return &rec, nil
		},
		arm: r.executor.armDeadline,
		submit: func(ctx context.Context, key string, job laneJob) error {
			return r.pool.SubmitBlocking(ctx, key, job)
		},
		wait: r.waitRetry,
		fail: func(ruleID, key string, err error) {
			reason := reasonInvalid
			if errs.IsTransient(err) {
				reason = reasonExhausted
			}
			r.p.recordFailure(deadlineInput, verdict{reason: reason, rule: ruleID, cause: err}, key, "",
				"deadline re-arm sweep: a pending deadline was not re-armed; it is re-armed when the entity enters "+
					"again or at the next start")
		},
	}
}
