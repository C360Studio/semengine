package rule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync/atomic"
	"time"

	cronlib "github.com/robfig/cron/v3"

	"github.com/c360studio/semengine/pkg/errs"
)

// scheduleRecordKey is the key token a cron rule's one record is stored
// under: `<pack ID>.<rule ID>.schedule`.
const scheduleRecordKey = "schedule"

// missedTickCap bounds the startup report's count for one rule, so a rule
// stopped for years is reported as "at least 100" rather than walked tick by
// tick.
const missedTickCap = 100

// The statuses of semengine_rule_cron_ticks_total: what became of a tick.
const (
	cronStatusSuccess         = "success"
	cronStatusError           = "error"
	cronStatusDenied          = "denied"
	cronStatusCooldownSkipped = "cooldown_skipped"
	cronStatusEveryNSkipped   = "every_n_skipped"
	cronStatusInflightSkipped = "inflight_skipped"
	cronStatusHalted          = "halted"
)

// reasonRead is the cron failure reason for a record that could not be read;
// a failed save and a panic are counted under reasonSave and reasonPanic.
const reasonRead = "read"

// cronEntry is one enabled cron rule's entry on the timer. rule is the rule
// a tick admitted from the entry runs, replaced when an apply keeps the
// entry's schedule; removed is set once an apply has taken the entry off the
// timer, after which a callback of it admits nothing. runState.mu guards
// both. busy is the rule ID's in-flight flag (runState.busy).
type cronEntry struct {
	id      cronlib.EntryID
	rule    *Rule
	removed bool
	busy    *atomic.Bool
}

// startCron starts the rules' cron schedule: from now on every tick of an
// entry is admitted under runCtx with work as its work (admitTick), and rules,
// the live set's enabled cron rules, become the timer's entries (setCron).
//
// Each tick's admit runs on a goroutine of its own, and the timer does not
// skip a tick while the last one's admit or work runs, so admitTick does
// (TestCronTickAdmission). The context Stop returns ends once every admit
// the timer started has returned, a removed entry's included; drain waits on
// it before the lanes shut down (TestCronDrainJoinsTimerCallback).
func (r *runState) startCron(runCtx context.Context, work func(context.Context, *Rule, time.Time), rules []*Rule,
	now time.Time,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.admit = func(e *cronEntry) { r.admitTick(runCtx, e, work) }
	r.cron, r.busy = map[string]*cronEntry{}, map[string]*atomic.Bool{}
	r.setCronLocked(rules, now)
}

// cronStarted says whether startCron has run; false for a nil run state.
func (r *runState) cronStarted() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.admit != nil
}

// setCron makes rules, the live set's enabled cron rules, the timer's
// entries, as of now. It is called only after startCron, and never once Stop
// has begun.
func (r *runState) setCron(rules []*Rule, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setCronLocked(rules, now)
}

// setCronLocked is setCron with r.mu held. A rule whose ID has an entry with
// the same schedule keeps it, the entry running the new rule from its next
// admitted tick. Any other entry is removed from the timer and marked
// removed, and its series removed unless its ID stays. A rule with no entry
// gets one and its next-tick series; the first one starts the timer. The
// timer's Schedule and Remove hand the change to its loop, which never waits
// on r.mu, so they are called with it held.
func (r *runState) setCronLocked(rules []*Rule, now time.Time) {
	wanted := make(map[string]*Rule, len(rules))
	for _, rule := range rules {
		wanted[rule.def.ID] = rule
	}
	for id, e := range r.cron {
		next, kept := wanted[id]
		if kept && next.def.Schedule == e.rule.def.Schedule {
			e.rule = next
			continue
		}
		r.timer.Remove(e.id)
		e.removed = true
		delete(r.cron, id)
		if !kept {
			r.p.metrics.cronNextTick.DeleteLabelValues(r.p.packID, id)
		}
	}
	for _, rule := range rules {
		id := rule.def.ID
		if _, ok := r.cron[id]; ok {
			continue
		}
		if r.timer == nil {
			r.timer = cronlib.New()
			r.timer.Start()
		}
		busy := r.busy[id]
		if busy == nil {
			busy = new(atomic.Bool)
			r.busy[id] = busy
		}
		e := &cronEntry{rule: rule, busy: busy}
		admit := r.admit
		e.id = r.timer.Schedule(rule.schedule, cronlib.FuncJob(func() { admit(e) }))
		r.cron[id] = e
		r.setNextTick(rule, now)
	}
}

// removeNextTicks removes the next-tick series of every entry; Stop calls it
// once the timer has stopped and its callbacks have returned.
func (r *runState) removeNextTicks() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id := range r.cron {
		r.p.metrics.cronNextTick.DeleteLabelValues(r.p.packID, id)
	}
}

// stopTimer stops the timer, the first time, so it admits no further tick,
// and returns the channel that closes once every tick callback it started has
// returned: the first call's, on every call. It returns nil when no timer
// was started.
func (r *runState) stopTimer() <-chan struct{} {
	r.mu.Lock()
	timer, done := r.timer, r.timerDone
	r.mu.Unlock()
	if timer == nil || done != nil {
		return done
	}
	// Stop waits for the timer's loop, which never waits on r.mu, so it is
	// called with the lock released.
	done = timer.Stop().Done()
	r.mu.Lock()
	r.timerDone = done
	r.mu.Unlock()
	return done
}

// setNextTick sets rule's next-tick series to its schedule's first tick
// after now.
func (r *runState) setNextTick(rule *Rule, now time.Time) {
	r.p.metrics.cronNextTick.WithLabelValues(r.p.packID, rule.def.ID).Set(float64(rule.schedule.Next(now).Unix()))
}

// admitTick is the timer's callback for one tick of e. A callback of an
// entry an apply has removed admits nothing and counts nothing, and sets no
// series. Otherwise it takes e's rule, sets its next-tick series and admits
// the tick in one order: once the processor has stopped taking input it runs
// nothing and counts it halted; while a tick of the rule ID is queued or
// running it runs nothing, warns and counts it inflight_skipped; otherwise it
// submits work, with the rule and the tick's time, to the lane
// `schedule:<rule ID>` and keeps the ID busy until work returns. A submit
// waits while the lane's queue is full.
func (r *runState) admitTick(runCtx context.Context, e *cronEntry, work func(context.Context, *Rule, time.Time)) {
	p := r.p
	at := time.Now()
	r.mu.Lock()
	if e.removed {
		r.mu.Unlock()
		return
	}
	rule := e.rule
	r.setNextTick(rule, at)
	r.mu.Unlock()
	id := rule.def.ID
	if r.haltReason() != "" {
		p.metrics.cronTicks.WithLabelValues(p.packID, id, cronStatusHalted).Inc()
		return
	}
	if !e.busy.CompareAndSwap(false, true) {
		slog.Default().Warn("rule processor: cron tick skipped: the rule's previous tick is still queued or running",
			slog.String("pack_id", p.packID), slog.String("rule_id", id), slog.Time("tick", at),
			slog.String("remedy", "give the rule a longer schedule or a cooldown, or make its actions faster"))
		p.metrics.cronTicks.WithLabelValues(p.packID, id, cronStatusInflightSkipped).Inc()
		return
	}
	job := func(ctx context.Context) {
		defer e.busy.Store(false)
		work(ctx, rule, at)
	}
	if err := r.pool.SubmitBlocking(runCtx, "schedule:"+id, job); err != nil {
		// Stop stops the timer and waits for its callbacks before the pool
		// stops or the run context ends, so no submit is refused while that
		// order holds; were one refused, it is logged rather than dropped
		// unseen.
		e.busy.Store(false)
		slog.Default().Error("rule processor: cron tick not run: it did not reach its lane",
			slog.String("pack_id", p.packID), slog.String("rule_id", id), slog.Time("tick", at), slog.Any("error", err))
		p.lifecycle.CountError()
	}
}

// runTick is one admitted tick of rule at at, on its lane, under ctx,
// the run context. It reads the rule's record, absent before its first tick;
// a read that fails otherwise is counted and runs nothing. It then runs the
// tick (cronStep) and saves the record once, only if it is unchanged since
// the read: at the revision read, or as a create. An action that ran is not
// undone by a failed save, which is logged and counted; the next tick reads
// whatever record is stored. The save runs under a context the run
// context's end does not cut short, within recordSaveBudget. A panic in the
// tick, a product action's included, is recovered, logged and counted, and
// nothing is saved.
func (r *runState) runTick(ctx context.Context, rule *Rule, at time.Time) {
	defer func() {
		if recovered := recover(); recovered != nil {
			r.declareCron(rule.def.ID, reasonPanic, fmt.Errorf("the tick at %s panicked: %v", at.Format(time.RFC3339Nano), recovered))
		}
	}()
	var saved *MatchState
	stored, revision, err := r.states.read(ctx, rule.def.ID, scheduleRecordKey)
	switch {
	case err == nil:
		saved = &stored
	case !errors.Is(err, ErrStateNotFound):
		r.declareCron(rule.def.ID, reasonRead, fmt.Errorf("the tick at %s ran nothing: %w", at.Format(time.RFC3339Nano), err))
		return
	}
	next, fired := r.executor.cronStep(ctx, rule, saved, at)
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordSaveBudget)
	defer cancel()
	if err := r.states.save(saveCtx, next, revision); err != nil {
		r.declareCron(rule.def.ID, reasonSave, fmt.Errorf("the tick at %s: %w", at.Format(time.RFC3339Nano), err))
	}
	r.p.metrics.cronTicks.WithLabelValues(r.p.packID, rule.def.ID, tickStatus(fired)).Inc()
}

// declareCron declares one failure on the cron path: one Error line naming
// the pack, rule and reason, one count of the reason and one shell error.
func (r *runState) declareCron(ruleID, reason string, cause error) {
	p := r.p
	slog.Default().Error("rule processor: cron tick not fully handled",
		slog.String("pack_id", p.packID), slog.String("rule_id", ruleID), slog.String("reason", reason),
		slog.Any("error", cause))
	p.metrics.cronFailures.WithLabelValues(p.packID, reason).Inc()
	p.lifecycle.CountError()
}

// cronStep runs one tick of the cron rule r at at over saved, the rule's
// stored record, nil before its first tick, and returns the record to save
// and what fire did. It reads and writes no store and changes nothing saved
// holds. The tick's context has no entity, no message and no state; its
// $schedule.last_fired_at is the stored FiredAt. fire applies the cooldown
// and every-N from the stored firing state, and every tick, held or not,
// takes at as its LastChecked.
func (e *actionExecutor) cronStep(ctx context.Context, r *Rule, saved *MatchState, at time.Time) (MatchState, fireResult) {
	var next MatchState
	if saved != nil {
		next = cloneRecord(*saved)
	}
	next.RuleID, next.EntityKey = r.def.ID, scheduleRecordKey
	ec := &ExecutionContext{schedule: &scheduleTick{ruleID: r.def.ID, spec: r.def.Schedule, lastFiredAt: next.FiredAt}}
	fired := e.fire(ctx, r, fireCron, &next.FireState, ec, at)
	next.LastChecked = at
	return next, fired
}

// tickStatus is the status a tick fire did is counted under: the gate that
// held it, else denied when an action denied, error when an action failed or
// its `when` could not be evaluated, else success.
func tickStatus(fired fireResult) string {
	switch fired.heldBy {
	case gateCooldown:
		return cronStatusCooldownSkipped
	case gateEveryN:
		return cronStatusEveryNSkipped
	}
	status := cronStatusSuccess
	for _, a := range fired.actions {
		switch a.status {
		case actionDenied:
			return cronStatusDenied
		case actionFailed, actionGuardFailed:
			status = cronStatusError
		}
	}
	return status
}

// reportMissedTicks is the startup report of missed ticks, under Start's
// context, before the timer starts: one report time for the pack, then each
// of rules' records read and reported (reportMissed). A missing
// record is a first start. Any other failed read or decode is counted and
// fails Start naming the rule. Once ctx has ended, before a read, after one
// or after the last rule's report, its error does, so a cancelled Start never
// goes on to start the timer.
func (p *Processor) reportMissedTicks(ctx context.Context, states *StateTracker, rules []*Rule) error {
	reportTime := time.Now()
	for _, r := range rules {
		if err := ctx.Err(); err != nil {
			return errs.WrapTransient(err, processorName, "Start", "context ended during startup")
		}
		stored, _, err := states.read(ctx, r.def.ID, scheduleRecordKey)
		switch {
		case err == nil:
			p.reportMissed(r, &stored, reportTime)
		case errors.Is(err, ErrStateNotFound):
		case ctx.Err() != nil:
			return errs.WrapTransient(ctx.Err(), processorName, "Start", "context ended during startup")
		default:
			p.metrics.cronFailures.WithLabelValues(p.packID, reasonRead).Inc()
			return errs.Wrap(fmt.Errorf("cron rule %q: read its record: %w", r.def.ID, err),
				processorName, "Start", "read a cron rule's record")
		}
	}
	if err := ctx.Err(); err != nil {
		return errs.WrapTransient(err, processorName, "Start", "context ended during startup")
	}
	return nil
}

// reportMissed reports the ticks r's schedule named after its record was
// last checked and through reportTime, which the processor was not running
// to handle: a Warn line with the count and the counted interval, and the
// count added to the missed counter. Counting stops at missedTickCap, which
// is reported as "at least 100". A rule with no record, or none checked,
// reports nothing. Nothing is run and nothing is written.
func (p *Processor) reportMissed(r *Rule, saved *MatchState, reportTime time.Time) {
	if saved == nil || saved.LastChecked.IsZero() {
		return
	}
	missed, through := 0, reportTime
	// The last check is read in the local zone, which a schedule's zone
	// prefix overrides, as the timer reads its own clock.
	for next := r.schedule.Next(saved.LastChecked.In(time.Local)); !next.IsZero() && !next.After(reportTime); next = r.schedule.Next(next) {
		missed++
		if missed == missedTickCap {
			through = next
			break
		}
	}
	if missed == 0 {
		return
	}
	count := strconv.Itoa(missed)
	if missed == missedTickCap {
		count = "at least " + count
	}
	slog.Default().Warn("rule processor: cron rule missed ticks while the processor was not running; they are not run",
		slog.String("pack_id", p.packID), slog.String("rule_id", r.def.ID), slog.String("schedule", r.def.Schedule),
		slog.String("missed_ticks", count), slog.Time("counted_after", saved.LastChecked),
		slog.Time("counted_through", through))
	p.metrics.cronMissed.WithLabelValues(p.packID, r.def.ID).Add(float64(missed))
}
