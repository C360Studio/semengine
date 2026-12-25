package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	cronlib "github.com/robfig/cron/v3"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Requirement: rule-state/"A cron tick reads and saves the rule's one record",
// scenario "The step". Each row runs one tick over a stored record and
// reads what the step says to save: a tick inside the cooldown and one
// every-N skips run no action and keep FiredAt; a tick whose first action
// denies runs no later action; every tick sets LastChecked to its own time.
// The expected records are written from the requirement, not from fire.
func TestCronStep(t *testing.T) {
	tick := at(0)
	earlier := at(-30 * time.Minute)
	cases := []struct {
		name   string
		rule   string
		saved  *MatchState
		ran    []string
		want   MatchState
		status string
	}{
		{
			name: "the first tick",
			rule: `{"id": "pulse", "type": "cron", "schedule": "@hourly",
			  "actions": [{"type": "test_step", "label": "a"}]}`,
			ran: []string{"a"},
			want: MatchState{RuleID: "pulse", EntityKey: "schedule", LastChecked: tick,
				FireState: FireState{FiredAt: tick}},
			status: "success",
		},
		{
			name: "inside the cooldown",
			rule: `{"id": "pulse", "type": "cron", "schedule": "@hourly", "cooldown": "1h",
			  "actions": [{"type": "test_step", "label": "a"}]}`,
			saved: &MatchState{RuleID: "pulse", EntityKey: "schedule", LastChecked: earlier,
				FireState: FireState{FiredAt: earlier}},
			want: MatchState{RuleID: "pulse", EntityKey: "schedule", LastChecked: tick,
				FireState: FireState{FiredAt: earlier}},
			status: "cooldown_skipped",
		},
		{
			name: "a count every-N skips",
			rule: `{"id": "pulse", "type": "cron", "schedule": "@hourly", "fire_every_n_events": 3,
			  "actions": [{"type": "test_step", "label": "a"}]}`,
			saved: &MatchState{RuleID: "pulse", EntityKey: "schedule", LastChecked: earlier,
				FireState: FireState{FiredAt: at(-3 * time.Hour), MatchCount: 3}},
			want: MatchState{RuleID: "pulse", EntityKey: "schedule", LastChecked: tick,
				FireState: FireState{FiredAt: at(-3 * time.Hour), MatchCount: 4}},
			status: "every_n_skipped",
		},
		{
			name: "the count every-N fires on",
			rule: `{"id": "pulse", "type": "cron", "schedule": "@hourly", "fire_every_n_events": 3,
			  "actions": [{"type": "test_step", "label": "a"}]}`,
			saved: &MatchState{RuleID: "pulse", EntityKey: "schedule", LastChecked: earlier,
				FireState: FireState{FiredAt: at(-3 * time.Hour), MatchCount: 5}},
			ran: []string{"a"},
			want: MatchState{RuleID: "pulse", EntityKey: "schedule", LastChecked: tick,
				FireState: FireState{FiredAt: tick, MatchCount: 6}},
			status: "success",
		},
		{
			name: "the first action denies",
			rule: `{"id": "pulse", "type": "cron", "schedule": "@hourly",
			  "actions": [{"type": "test_step", "label": "a", "result": "deny"},
			              {"type": "test_step", "label": "b"}]}`,
			saved: &MatchState{RuleID: "pulse", EntityKey: "schedule", LastChecked: earlier,
				FireState: FireState{FiredAt: earlier}},
			ran: []string{"a"},
			want: MatchState{RuleID: "pulse", EntityKey: "schedule", LastChecked: tick,
				FireState: FireState{FiredAt: tick}},
			status: "denied",
		},
		{
			name: "an action fails and the next still runs",
			rule: `{"id": "pulse", "type": "cron", "schedule": "@hourly",
			  "actions": [{"type": "test_step", "label": "a", "result": "fail"},
			              {"type": "test_step", "label": "b"}]}`,
			ran: []string{"a", "b"},
			want: MatchState{RuleID: "pulse", EntityKey: "schedule", LastChecked: tick,
				FireState: FireState{FiredAt: tick}},
			status: "error",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFiring(t, HandlerConfig{})
			r := f.load(t, tc.rule)
			var before MatchState
			if tc.saved != nil {
				before = cloneRecord(*tc.saved)
			}
			next, fired := f.cronStep(t.Context(), r, tc.saved, tick)
			assert.Equal(t, tc.ran, f.steps.take(), "the actions run")
			assert.Equal(t, tc.want, next, "the record to save")
			assert.Equal(t, tc.status, tickStatus(fired), "the tick's status")
			if tc.saved != nil {
				assert.Equal(t, before, *tc.saved, "the stored record is not changed")
			}
		})
	}
}

// missedLine is the part of the startup report's Warn line these tests read.
type missedLine struct {
	Level          string    `json:"level"`
	Msg            string    `json:"msg"`
	RuleID         string    `json:"rule_id"`
	MissedTicks    string    `json:"missed_ticks"`
	CountedAfter   time.Time `json:"counted_after"`
	CountedThrough time.Time `json:"counted_through"`
}

// captureMissed points the process logger at a buffer for the rest of the
// test and returns a reader of the startup report's lines. The logger is
// process-wide, so no test that calls this runs in parallel.
func captureMissed(t *testing.T) func() []missedLine {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return func() []missedLine {
		var out []missedLine
		for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
			if line == "" {
				continue
			}
			var parsed missedLine
			require.NoError(t, json.Unmarshal([]byte(line), &parsed), "log line %q", line)
			out = append(out, parsed)
		}
		buf.Reset()
		return out
	}
}

// Requirement: rule-processor/"Missed ticks are reported once at startup" and
// "The startup report is logged, counted and runs nothing". Each row reports
// one rule's stored record at a report time and reads the Warn line and the
// missed counter. The expected instants are counted by hand from the
// schedule; a named zone and @every have rows of their own.
func TestMissedTicks(t *testing.T) {
	day := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, time.UTC) }
	cases := []struct {
		name     string
		schedule string
		saved    *MatchState
		report   time.Time
		// missed is the logged count, "" when nothing is reported; counted
		// is the counter's value and through the last instant counted.
		missed  string
		counted float64
		through time.Time
	}{
		{
			name:     "a day down",
			schedule: "TZ=UTC 0 * * * *",
			saved:    &MatchState{LastChecked: day(28, 8, 0)},
			report:   day(29, 8, 30),
			missed:   "24", counted: 24, through: day(29, 8, 30),
		},
		{
			name:     "last checked at 08:00, restarted at 10:30",
			schedule: "TZ=UTC 0 * * * *",
			saved:    &MatchState{LastChecked: day(28, 8, 0)},
			report:   day(28, 10, 30),
			missed:   "2", counted: 2, through: day(28, 10, 30),
		},
		{
			name:     "a tick on the report time is counted",
			schedule: "TZ=UTC 0 * * * *",
			saved:    &MatchState{LastChecked: day(28, 8, 0)},
			report:   day(28, 10, 0),
			missed:   "2", counted: 2, through: day(28, 10, 0),
		},
		{
			name:     "cooldown and every-N skips are not missed",
			schedule: "TZ=UTC 0 * * * *",
			saved:    &MatchState{LastChecked: day(28, 8, 0), FireState: FireState{FiredAt: day(28, 5, 0)}},
			report:   day(28, 10, 30),
			missed:   "2", counted: 2, through: day(28, 10, 30),
		},
		{
			// 09:00 in Tokyo is 00:00 UTC; read in UTC it would be two.
			name:     "a named zone",
			schedule: "CRON_TZ=Asia/Tokyo 0 9 * * *",
			saved:    &MatchState{LastChecked: day(27, 12, 0)},
			report:   day(30, 6, 0),
			missed:   "3", counted: 3, through: day(30, 6, 0),
		},
		{
			// @every counts from the last check: 09:30 and 11:00.
			name:     "@every from the last check",
			schedule: "@every 90m",
			saved:    &MatchState{LastChecked: day(28, 8, 0)},
			report:   day(28, 11, 0),
			missed:   "2", counted: 2, through: day(28, 11, 0),
		},
		{
			// Three hundred minutes pass; counting stops at the hundredth.
			name:     "the cap",
			schedule: "TZ=UTC * * * * *",
			saved:    &MatchState{LastChecked: day(28, 8, 0)},
			report:   day(28, 13, 0),
			missed:   "at least 100", counted: 100, through: day(28, 9, 40),
		},
		{
			name:     "no tick due",
			schedule: "TZ=UTC 0 * * * *",
			saved:    &MatchState{LastChecked: day(28, 8, 0)},
			report:   day(28, 8, 59),
		},
		{
			name:     "a missing record",
			schedule: "TZ=UTC 0 * * * *",
			report:   day(28, 10, 30),
		},
		{
			name:     "a record never checked",
			schedule: "TZ=UTC 0 * * * *",
			saved:    &MatchState{FireState: FireState{FiredAt: day(28, 8, 0)}},
			report:   day(28, 10, 30),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines := captureMissed(t)
			f := newFiring(t, HandlerConfig{})
			r := f.load(t, `{"id": "pulse", "type": "cron", "schedule": "`+tc.schedule+`",
			  "actions": [{"type": "test_step", "label": "a"}]}`)
			metrics, err := newProcessorMetrics(nil, testPackID)
			require.NoError(t, err)
			p := &Processor{packID: testPackID, metrics: metrics}

			p.reportMissed(r, tc.saved, tc.report)

			assert.Empty(t, f.steps.take(), "reporting runs no action")
			logged := lines()
			if tc.missed == "" {
				assert.Empty(t, logged)
				assert.Zero(t, testutil.CollectAndCount(metrics.cronMissed), "no series")
				return
			}
			require.Len(t, logged, 1)
			assert.Equal(t, "WARN", logged[0].Level)
			assert.Equal(t, "pulse", logged[0].RuleID)
			assert.Equal(t, tc.missed, logged[0].MissedTicks)
			assert.True(t, tc.saved.LastChecked.Equal(logged[0].CountedAfter), "counted after %s", logged[0].CountedAfter)
			assert.True(t, tc.through.Equal(logged[0].CountedThrough), "counted through %s", logged[0].CountedThrough)
			assert.Equal(t, tc.counted, testutil.ToFloat64(metrics.cronMissed.WithLabelValues(testPackID, "pulse")))
		})
	}
}

// Requirement: rule-processor/"An enabled cron rule fires on its schedule",
// scenario "Ticks on the schedule". On the bubble's fake clock, a timer
// holding one rule scheduled `0 * * * *` ticks it three times in three hours
// and a minute, each on the hour in the processor's local zone.
func TestCronTimerTicksOnSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, `{"id": "pulse", "type": "cron", "schedule": "0 * * * *",
		  "actions": [{"type": "test_step", "label": "a"}]}`)
		metrics, err := newProcessorMetrics(nil, testPackID)
		require.NoError(t, err)
		runCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		run, err := newRunState(runCtx, cancel, &Processor{packID: testPackID, metrics: metrics}, nil, nil, nil, nil)
		require.NoError(t, err)
		ticks := make(chan time.Time, 8)
		started := time.Now()
		run.startCron(runCtx, func(_ context.Context, tick *Rule, at time.Time) {
			if tick == r {
				ticks <- at
			}
		}, []*Rule{r}, started)
		<-time.After(3*time.Hour + time.Minute) // the bubble's fake clock
		<-run.stopTimer()
		require.NoError(t, run.pool.Shutdown(t.Context())) // every tick's work has returned
		close(ticks)

		var at []time.Time
		for tick := range ticks {
			at = append(at, tick)
		}
		require.Len(t, at, 3)
		for i, tick := range at {
			local := tick.In(time.Local)
			assert.Zero(t, local.Minute(), "tick %d at %s", i, local)
			assert.Zero(t, local.Second(), "tick %d at %s", i, local)
			assert.Zero(t, local.Nanosecond(), "tick %d at %s", i, local)
		}
		assert.True(t, at[0].After(started) && !at[0].After(started.Add(time.Hour)), "the first tick is within the hour")
		assert.Equal(t, time.Hour, at[1].Sub(at[0]))
		assert.Equal(t, time.Hour, at[2].Sub(at[1]))
	})
}

// Requirement: rule-processor/"Cron ticks are admitted in order", scenario
// "Overlap and halt". On the bubble's fake clock, a rule's first tick is held
// in its work while the next hour's tick comes, which is skipped and counted
// inflight_skipped; once the processor has stopped taking input, the next
// tick is counted halted. The work is called once.
func TestCronTickAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, `{"id": "pulse", "type": "cron", "schedule": "0 * * * *",
		  "actions": [{"type": "test_step", "label": "a"}]}`)
		metrics, err := newProcessorMetrics(nil, testPackID)
		require.NoError(t, err)
		p := &Processor{packID: testPackID, metrics: metrics}
		runCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		run, err := newRunState(runCtx, cancel, p, nil, nil, nil, nil)
		require.NoError(t, err)

		var calls atomic.Int32
		entered, release := make(chan struct{}), make(chan struct{})
		work := func(context.Context, *Rule, time.Time) {
			if calls.Add(1) == 1 {
				close(entered)
				<-release
			}
		}
		run.startCron(runCtx, work, []*Rule{r}, time.Now())
		status := func(s string) float64 {
			return testutil.ToFloat64(metrics.cronTicks.WithLabelValues(testPackID, "pulse", s))
		}

		<-entered
		<-time.After(time.Hour + time.Minute) // the bubble's fake clock: the next tick comes
		synctest.Wait()                       // its callback has returned
		assert.Equal(t, 1.0, status(cronStatusInflightSkipped))
		assert.Zero(t, status(cronStatusHalted))

		run.haltIntake("in", errors.New("a delivery was interrupted"))
		<-time.After(time.Hour) // the bubble's fake clock: the tick after the halt
		synctest.Wait()         // its callback has returned
		assert.Equal(t, 1.0, status(cronStatusHalted))
		assert.Equal(t, 1.0, status(cronStatusInflightSkipped))

		close(release)
		<-run.stopTimer()
		require.NoError(t, run.pool.Shutdown(t.Context()))
		assert.Equal(t, int32(1), calls.Load(), "the work was called once")
	})
}

// Requirement: rule-processor/"Stop finishes every accepted message before the
// run context ends": drain stops the timer first and waits for every tick
// callback the timer started before it goes on. A callback is held before it
// returns (before it would submit); drain under a context that then ends
// returns without having passed that wait, and a later drain completes once
// the callback is released.
func TestCronDrainJoinsTimerCallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		rule := f.load(t, `{"id":"pulse","type":"cron","schedule":"@every 1s","actions":[{"type":"test_step","label":"a"}]}`)
		metrics, err := newProcessorMetrics(nil, testPackID)
		require.NoError(t, err)
		p := &Processor{packID: testPackID, metrics: metrics}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		run, err := newRunState(ctx, cancel, p, nil, nil, nil, nil)
		require.NoError(t, err)
		entered, release := make(chan struct{}), make(chan struct{})
		var once atomic.Bool
		run.timer = cronlib.New()
		run.timer.Schedule(rule.schedule, cronlib.FuncJob(func() {
			if once.CompareAndSwap(false, true) {
				close(entered)
				<-release
			}
		}))
		run.timer.Start()
		<-entered

		stopCtx, endStop := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- run.drain(stopCtx) }()
		// Every goroutine in the bubble is blocked: drain is waiting on the
		// held callback, or has returned.
		synctest.Wait()
		select {
		case err := <-done:
			close(release)
			t.Fatalf("drain returned while a timer callback was still running: %v", err)
		default:
		}
		endStop()
		require.ErrorIs(t, <-done, context.Canceled, "a drain whose context ends first returns that error")
		close(release)
		require.NoError(t, run.drain(t.Context()), "a later drain completes once the callback has returned")
	})
}
