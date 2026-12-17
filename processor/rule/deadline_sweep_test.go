package rule

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/pkg/errs"
)

// sweepRule is an enabled entity rule on every drone with a one-hour
// deadline, publishing on entry and on its deadline.
func sweepRule(id string) string {
	return fmt.Sprintf(`{"id": %q, "type": "expression", "entity": {"pattern": "c360.platform1.robotics.mav1.drone.*"},
	  "conditions": [{"field": %q, "operator": "gte", "value": 2}], "deadline": "1h",
	  "on_enter": [{"type": "publish", "subject": "alerts.raised"}],
	  "on_deadline": [{"type": "publish", "subject": "alerts.late"}]}`, id, conditionPredicate)
}

// sweepKey is drone instance's entity ID.
func sweepKey(instance string) string { return "c360.platform1.robotics.mav1.drone." + instance }

// pendingRecord is a matching record with a pending deadline.
func pendingRecord() *MatchState {
	return &MatchState{IsMatching: true, SourceRevision: 4,
		PendingDeadline: &PendingDeadline{EntityRevision: 4, Due: time.Unix(1_700_000_000, 0)}}
}

// syncBuffer is a log sink safe for the sweep's goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureSweepLogs routes the default logger to a buffer for the test.
func captureSweepLogs(t *testing.T) *syncBuffer {
	t.Helper()
	buf := &syncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

// sweepFakes stands in for the record store and the deadline publisher, and
// can pause the listing, a submission or the record reads until its gate
// closes or the sweep's context ends. The lanes, retry waits and failure
// count are the run's own.
type sweepFakes struct {
	keys    map[string][]string
	listErr map[string]error
	records map[string]*MatchState
	readErr map[string]error
	// listGate pauses every listing; submitGate pauses the submission of
	// key submitPausedAt; readGate pauses every record read.
	listGate, submitGate, readGate chan struct{}
	submitPausedAt                 string

	mu        sync.Mutex
	lists     map[string]int
	reads     map[string]int
	armed     []string
	notBefore []time.Time
	jobs      int
	ended     int
	inList    bool
}

func newSweepFakes() *sweepFakes {
	return &sweepFakes{keys: map[string][]string{}, listErr: map[string]error{}, records: map[string]*MatchState{},
		readErr: map[string]error{}, lists: map[string]int{}, reads: map[string]int{}}
}

// pause waits for gate to close, or returns ctx's error; nil gate: no wait.
func pause(ctx context.Context, gate chan struct{}) error {
	if gate == nil {
		return nil
	}
	select {
	case <-gate:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// deps are run's sweep dependencies with the store and publisher replaced.
func (f *sweepFakes) deps(run *runState) sweepDeps {
	d := run.sweepDeps()
	d.list = func(ctx context.Context, ruleID string) ([]string, error) {
		f.mu.Lock()
		f.lists[ruleID]++
		f.inList = true
		f.mu.Unlock()
		defer func() {
			f.mu.Lock()
			f.inList = false
			f.mu.Unlock()
		}()
		if err := pause(ctx, f.listGate); err != nil {
			return nil, err
		}
		return f.keys[ruleID], f.listErr[ruleID]
	}
	d.read = func(ctx context.Context, _, key string) (*MatchState, error) {
		f.mu.Lock()
		f.reads[key]++
		f.mu.Unlock()
		if err := pause(ctx, f.readGate); err != nil {
			return nil, err
		}
		return f.records[key], f.readErr[key]
	}
	d.arm = func(_ context.Context, r *Rule, key string, _ PendingDeadline, notBefore time.Time) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.armed = append(f.armed, r.def.ID+"/"+key)
		f.notBefore = append(f.notBefore, notBefore)
		return nil
	}
	submit := d.submit
	d.submit = func(ctx context.Context, key string, job laneJob) error {
		if key == f.submitPausedAt {
			if err := pause(ctx, f.submitGate); err != nil {
				return err
			}
		}
		f.mu.Lock()
		f.jobs++
		f.mu.Unlock()
		return submit(ctx, key, func(laneCtx context.Context) {
			job(laneCtx)
			f.mu.Lock()
			f.ended++
			f.mu.Unlock()
		})
	}
	return d
}

func (f *sweepFakes) snapshot() (armed []string, jobs, ended int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.armed...), f.jobs, f.ended
}

// sweptPack builds a pack of the given deadline rules with an entity input
// and starts it the way Start does, with no NATS: a run state, its rules,
// and the re-arm sweep of every enabled deadline rule over fakes. Stop then
// runs the real cleanup.
func sweptPack(t *testing.T, f *sweepFakes, rules ...string) *Processor {
	t.Helper()
	inline := make([]any, 0, len(rules))
	for _, rule := range rules {
		inline = append(inline, rawRule(t, rule))
	}
	p := mustBuild(t, entityPack(t, map[string]any{"inline_rules": inline}))
	require.NoError(t, p.Initialize())
	require.NoError(t, p.lifecycle.Start(t.Context(), func(context.Context) error {
		runCtx, cancel := context.WithCancel(context.Background())
		run, err := newRunState(runCtx, cancel, p, nil, nil, nil, nil)
		if err != nil {
			cancel()
			return err
		}
		p.mu.Lock()
		p.run = run
		p.mu.Unlock()
		p.startRules(runCtx, run, func(context.Context, *Rule, time.Time) {})
		run.startSweeper(runCtx, f.deps(run), liveDeadlineRules(nil, p.set.Load()))
		return nil
	}, p.cleanup))
	return p
}

// sweepFailures is p's count of failures with reason.
func sweepFailures(p *Processor, reason string) float64 {
	return testutil.ToFloat64(p.metrics.failures.WithLabelValues(p.packID, reason))
}

// Requirement: rule-processor/"A failed re-arm is retried, then declared".
// The retry waits run on the bubble's fake clock.
func TestDeadlineSweepFailure(t *testing.T) {
	transient := errs.WrapTransient(fmt.Errorf("no responders"), "test", "read", "store")

	t.Run("a record that cannot be read", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			logs := captureSweepLogs(t)
			f := newSweepFakes()
			f.keys["linger"] = []string{sweepKey("a"), sweepKey("b")}
			f.readErr[sweepKey("a")] = transient
			f.records[sweepKey("b")] = pendingRecord()
			p := sweptPack(t, f, sweepRule("linger"))
			<-time.After(10 * time.Second) // the bubble's fake clock: past both retry waits
			synctest.Wait()                // the sweep has finished

			armed, _, _ := f.snapshot()
			assert.Equal(t, []string{"linger/" + sweepKey("b")}, armed, "the next record is re-armed")
			assert.Equal(t, 3, f.reads[sweepKey("a")], "at most three attempts in total")
			assert.InDelta(t, 1, sweepFailures(p, reasonExhausted), 0, "counted once")
			assert.Contains(t, logs.String(), "key="+sweepKey("a"))
			assert.Contains(t, logs.String(), "rule_id=linger")
			assert.Contains(t, logs.String(), "deadline re-arm sweep finished")
			require.NoError(t, p.Stop(t.Context()))
		})
	})

	t.Run("a rule whose records cannot be listed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			logs := captureSweepLogs(t)
			f := newSweepFakes()
			f.listErr["first"] = transient
			f.keys["second"] = []string{sweepKey("a")}
			f.records[sweepKey("a")] = pendingRecord()
			p := sweptPack(t, f, sweepRule("first"), sweepRule("second"))
			<-time.After(10 * time.Second) // the bubble's fake clock: past both retry waits
			synctest.Wait()                // both sweeps have finished

			armed, _, _ := f.snapshot()
			assert.Equal(t, []string{"second/" + sweepKey("a")}, armed, "the other rule is still swept")
			assert.Equal(t, 3, f.lists["first"], "at most three attempts in total")
			assert.InDelta(t, 1, sweepFailures(p, reasonExhausted), 0, "counted once")
			assert.Contains(t, logs.String(), "rule_id=first")
			assert.Contains(t, logs.String(), "list the rule's records")
			require.NoError(t, p.Stop(t.Context()))
		})
	})

	t.Run("a failure not classified transient", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			captureSweepLogs(t)
			f := newSweepFakes()
			f.keys["linger"] = []string{sweepKey("a")}
			f.readErr[sweepKey("a")] = errs.WrapInvalid(fmt.Errorf("undecodable"), "test", "read", "decode")
			p := sweptPack(t, f, sweepRule("linger"))
			synctest.Wait()
			assert.Equal(t, 1, f.reads[sweepKey("a")], "one attempt")
			assert.InDelta(t, 1, sweepFailures(p, reasonInvalid), 0)
			require.NoError(t, p.Stop(t.Context()))
		})
	})
}

// Requirement: rule-processor/"A deadline rule that becomes live re-arms its
// pending deadlines": only matching records with a pending deadline inside
// the pattern are re-armed, and only rules that become live are swept.
func TestDeadlineSweepSelects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		captureSweepLogs(t)
		start := time.Now() // the bubble's clock, which stands still until the test waits
		f := newSweepFakes()
		f.keys["linger"] = []string{sweepKey("a"), sweepKey("b"), sweepKey("c"), "c360.platform1.robotics.mav1.rover.d"}
		f.records[sweepKey("a")] = pendingRecord()
		f.records[sweepKey("b")] = &MatchState{IsMatching: true}
		f.records[sweepKey("c")] = &MatchState{IsMatching: false, PendingDeadline: pendingRecord().PendingDeadline}
		f.records["c360.platform1.robotics.mav1.rover.d"] = pendingRecord()
		p := sweptPack(t, f, sweepRule("linger"))
		synctest.Wait()
		armed, _, _ := f.snapshot()
		assert.Equal(t, []string{"linger/" + sweepKey("a")}, armed)
		assert.Equal(t, []time.Time{start.Add(time.Second)}, f.notBefore,
			"a re-armed timer falls due no sooner than a second after the sweep publishes it")

		// An apply that keeps linger live sweeps nothing; one that adds
		// late sweeps late alone.
		f.keys["late"] = []string{sweepKey("e")}
		f.records[sweepKey("e")] = pendingRecord()
		require.NoError(t, p.ApplyRules(decoded(t, sweepRule("linger"), sweepRule("late"))))
		synctest.Wait()
		armed, _, _ = f.snapshot()
		assert.Equal(t, []string{"linger/" + sweepKey("a"), "late/" + sweepKey("e")}, armed)
		assert.Equal(t, 1, f.lists["linger"], "a rule that stayed live is not swept again")
		require.NoError(t, p.Stop(t.Context()))
	})
}

// settleAroundSweepStop makes the stop of run's sweep let every other
// goroutine of the bubble go as far as it can just before the sweep's context
// ends and again just after, so whatever a stop step before or after that one
// sets off has happened by then.
func settleAroundSweepStop(run *runState) {
	run.mu.Lock()
	defer run.mu.Unlock()
	stop := run.stopSweep
	run.stopSweep = func() {
		synctest.Wait()
		stop()
		synctest.Wait()
	}
}

// Requirement: rule-processor/"The re-arm sweep stops when input stops".
// Each case pauses the sweep, then stops the pack; the bubble returning
// proves no goroutine the sweep started is left.
func TestDeadlineSweeperStop(t *testing.T) {
	transient := errs.WrapTransient(fmt.Errorf("no responders"), "test", "read", "store")

	t.Run("a nil context", func(t *testing.T) {
		var ctx context.Context // nil
		s := newDeadlineSweeper(testPackID, sweepDeps{})
		require.Error(t, s.Run(ctx))
	})

	for _, tc := range []struct {
		name  string
		setup func(f *sweepFakes)
		step  string
	}{
		{"while listing", func(f *sweepFakes) { f.listGate = make(chan struct{}) }, sweepListing},
		{"while a submission waits", func(f *sweepFakes) {
			f.submitGate, f.submitPausedAt = make(chan struct{}), sweepKey("b")
		}, sweepSubmitting},
		{"during a retry wait", func(f *sweepFakes) { f.readErr[sweepKey("a")] = transient }, sweepWaiting},
		{"while record jobs run", func(f *sweepFakes) { f.readGate = make(chan struct{}) }, sweepWaiting},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				logs := captureSweepLogs(t)
				f := newSweepFakes()
				f.keys["linger"] = []string{sweepKey("a"), sweepKey("b")}
				f.records[sweepKey("a")] = pendingRecord()
				f.records[sweepKey("b")] = pendingRecord()
				tc.setup(f)
				p := sweptPack(t, f, sweepRule("linger"))
				synctest.Wait() // the sweep is paused where the case put it
				settleAroundSweepStop(p.run)

				require.NoError(t, p.Stop(t.Context()))
				assert.Zero(t, testutil.CollectAndCount(p.metrics.failures), "a stop is not a failure")
				_, jobs, ended := f.snapshot()
				assert.Equal(t, jobs, ended, "Stop returned only after every submitted job ended")
				assert.Contains(t, logs.String(), "stopped before it finished")
				want := "step=" + tc.step
				if strings.Contains(tc.step, " ") { // the text handler quotes a value with spaces
					want = fmt.Sprintf("step=%q", tc.step)
				}
				assert.Contains(t, logs.String(), want)
				assert.NotContains(t, logs.String(), "deadline re-arm sweep finished")
			})
		})
	}

	t.Run("every record job ended before the sweep saw its context end", func(t *testing.T) {
		logs := captureSweepLogs(t)
		ctx, stop := context.WithCancel(t.Context())
		live := mustBuild(t, entityPack(t, map[string]any{"inline_rules": []any{rawRule(t, sweepRule("linger"))}}))
		s := newDeadlineSweeper(testPackID, sweepDeps{
			live: live.liveEntityRule,
			list: func(context.Context, string) ([]string, error) { return []string{sweepKey("a")}, nil },
			read: func(ctx context.Context, _, _ string) (*MatchState, error) {
				stop()
				return nil, ctx.Err()
			},
			wait: func(ctx context.Context, _ int) bool { return ctx.Err() == nil },
			// The job ends before its submission returns, so the sweep finds
			// it complete without waiting.
			submit: func(ctx context.Context, _ string, job laneJob) error {
				job(ctx)
				return nil
			},
		})
		s.request("linger")
		require.ErrorIs(t, s.Run(ctx), context.Canceled)
		assert.Contains(t, logs.String(), "stopped before it finished")
		assert.NotContains(t, logs.String(), "deadline re-arm sweep finished")
	})

	t.Run("a sweep started after input stopped", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			captureSweepLogs(t)
			f := newSweepFakes()
			p := sweptPack(t, f, sweepRule("linger"))
			synctest.Wait()
			p.run.endInput()
			require.NoError(t, p.run.joinSweeper(t.Context()))
			f = newSweepFakes() // the pack's own start listed on the old ones
			p.run.startSweeper(t.Context(), f.deps(p.run), []string{"linger"})
			require.NoError(t, p.run.joinSweeper(t.Context()), "the sweeper starts stopped")
			assert.Zero(t, f.lists["linger"])
			require.NoError(t, p.Stop(t.Context()))
		})
	})

	t.Run("an apply after Stop began", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			captureSweepLogs(t)
			f := newSweepFakes()
			p := sweptPack(t, f, entityRule("on-entities", true))
			synctest.Wait()
			p.closeRules() // what Stop does first
			require.Error(t, p.ApplyRules(decoded(t, sweepRule("linger"))))
			synctest.Wait()
			assert.Zero(t, f.lists["linger"], "no sweep was requested")
			require.NoError(t, p.Stop(t.Context()))
		})
	})
}

// Requirement: rule-processor/"A stalled re-arm sweep degrades Health". The
// pack keeps running: progress is paused, the bubble's clock passes the
// stall time, Health reports the sweep, and releasing it clears the report
// with no Stop.
func TestDeadlineSweeperStall(t *testing.T) {
	for _, tc := range []struct {
		name, step string
		counts     string
		setup      func(f *sweepFakes) chan struct{}
	}{
		{"a submission behind a full lane", sweepSubmitting, "2 listed, 1 submitted, 1 completed",
			func(f *sweepFakes) chan struct{} {
				f.submitGate, f.submitPausedAt = make(chan struct{}), sweepKey("b")
				return f.submitGate
			}},
		{"record jobs after the last submission", sweepWaiting, "2 listed, 2 submitted, 0 completed",
			func(f *sweepFakes) chan struct{} {
				f.readGate = make(chan struct{})
				return f.readGate
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				logs := captureSweepLogs(t)
				f := newSweepFakes()
				f.keys["linger"] = []string{sweepKey("a"), sweepKey("b")}
				f.records[sweepKey("a")] = pendingRecord()
				f.records[sweepKey("b")] = pendingRecord()
				gate := tc.setup(f)
				p := sweptPack(t, f, sweepRule("linger"))

				synctest.Wait()
				assert.True(t, p.Health().Healthy, "a paused sweep is not reported before the stall time")
				<-time.After(sweepStallAfter + time.Second) // the bubble's fake clock
				health := p.Health()
				assert.False(t, health.Healthy)
				assert.Equal(t, component.HealthDegraded, health.Status)
				assert.Contains(t, health.LastError, "deadline re-arm sweep of rule linger made no progress for 1m1s")
				assert.Contains(t, health.LastError, tc.step+", "+tc.counts)
				assert.NotContains(t, logs.String(), "deadline re-arm sweep finished",
					"the sweep is not finished while a record job is outstanding")

				close(gate)
				synctest.Wait() // the sweep has finished
				health = p.Health()
				assert.True(t, health.Healthy, "progress clears the report: %s", health.LastError)
				armed, _, _ := f.snapshot()
				assert.Len(t, armed, 2)
				assert.True(t, strings.Contains(logs.String(), "deadline re-arm sweep finished"))
				require.NoError(t, p.Stop(t.Context()))
			})
		})
	}
}
