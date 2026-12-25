package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/processor/rule/expression"
	"github.com/c360studio/semengine/vocabulary"
)

// stepType is the product action type the firing tests use. Its body names a
// label, which the handler records, and a result: "" or "ok" returns nil,
// "fail" an unclassified error, "transient" a transient one and "deny" a deny
// verdict.
const stepType = "test_step"

// stepHandler is a product's handler for stepType that records the label of
// each action it runs, in order. Safe for concurrent use.
type stepHandler struct {
	mu  sync.Mutex
	ran []string
}

func (h *stepHandler) Check(Action) error { return nil }

func (h *stepHandler) Run(_ context.Context, a Action, ec *ExecutionContext, _ Outputs) error {
	var body struct {
		Label  string `json:"label"`
		Result string `json:"result"`
	}
	if err := json.Unmarshal(a.Body, &body); err != nil {
		return err
	}
	h.mu.Lock()
	h.ran = append(h.ran, body.Label)
	h.mu.Unlock()
	switch body.Result {
	case "", "ok":
		return nil
	case "fail":
		return errors.New("step " + body.Label + " failed")
	case "transient":
		return errs.Classified(errs.ErrorTransient, errors.New("step "+body.Label+" failed for now"))
	case "deny":
		return &DenyVerdict{RuleID: ec.RuleID(), Reason: "step " + body.Label + " denies"}
	}
	return fmt.Errorf("step %s: unknown result %q", body.Label, body.Result)
}

// take returns the labels run since the last take.
func (h *stepHandler) take() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ran := h.ran
	h.ran = nil
	return ran
}

// firing is an executor over stand-ins, with a product step handler and a
// metrics registry, as a rule processor builds it.
type firing struct {
	testExecutor
	handlers Handlers
	steps    *stepHandler
	registry *metric.MetricsRegistry
}

// newFiring builds the executor for a NewHandlers set holding the step
// handler, with cfg's settings, a stand-in for each writer the set needs and
// a fresh registry.
func newFiring(t *testing.T, cfg HandlerConfig) firing {
	t.Helper()
	steps := &stepHandler{}
	h, err := NewHandlers(map[string]ActionHandler{stepType: steps}, cfg)
	require.NoError(t, err)
	registry := metric.NewMetricsRegistry()
	return firing{testExecutor: newTestExecutorWith(t, h, registry), handlers: h, steps: steps, registry: registry}
}

// load decodes rule and loads it with the firing's handler set.
func (f firing) load(t *testing.T, rule string) *Rule {
	t.Helper()
	def, err := DecodeDefinition([]byte(rule), decodeSource)
	require.NoError(t, err)
	loaded, err := Load(def, decodeSource, f.handlers)
	require.NoError(t, err)
	return loaded
}

// counter reads pack testPackID's series of the counter name, with exactly
// labels besides pack_id, from the registry as a scrape would, 0 when it has
// no such series.
func (f firing) counter(t failer, name string, labels map[string]string) float64 {
	t.Helper()
	families, err := f.registry.PrometheusRegistry().Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
	series:
		for _, m := range family.GetMetric() {
			if len(m.GetLabel()) != len(labels)+1 {
				continue
			}
			for _, pair := range m.GetLabel() {
				want, ok := labels[pair.GetName()]
				if pair.GetName() == "pack_id" {
					want, ok = testPackID, true
				}
				if !ok || want != pair.GetValue() {
					continue series
				}
			}
			return m.GetCounter().GetValue()
		}
	}
	return 0
}

const (
	cappedTotal   = "semengine_rule_action_capped_total"
	failuresTotal = "semengine_rule_action_failures_total"
)

// fireAt is the firing tests' clock: each call names its own time.
var fireAt = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// at is fireAt plus d.
func at(d time.Duration) time.Time { return fireAt.Add(d) }

// cloneFireState copies st deeply, so a test can compare what fire left with
// what it was handed.
func cloneFireState(st FireState) FireState {
	out := st
	if st.ActionIterations != nil {
		out.ActionIterations = make(map[string]int, len(st.ActionIterations))
		for k, v := range st.ActionIterations {
			out.ActionIterations[k] = v
		}
	}
	out.ReportedCaps = append([]string(nil), st.ReportedCaps...)
	if st.ReportedCaps == nil {
		out.ReportedCaps = nil
	}
	return out
}

// statuses lists the status of each action outcome in r.
func statuses(r fireResult) []actionStatus {
	out := make([]actionStatus, 0, len(r.actions))
	for _, a := range r.actions {
		out = append(out, a.status)
	}
	return out
}

// gatesRule has every list and both gates: a one-minute cooldown and
// fire_every_n_events 2. Each list holds one step labelled for its list.
const gatesRule = `{"id": "gates", "type": "expression", "cooldown": "1m", "fire_every_n_events": 2,
  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
  "on_enter": [{"type": "test_step", "label": "enter"}],
  "while_true": [{"type": "test_step", "label": "while"}],
  "on_recovery": [{"type": "test_step", "label": "recover"}],
  "on_exit": [{"type": "test_step", "label": "exit"}]}`

// gatesCronRule is gatesRule's cron counterpart.
const gatesCronRule = `{"id": "gates-cron", "type": "cron", "schedule": "@hourly",
  "cooldown": "1m", "fire_every_n_events": 2,
  "actions": [{"type": "test_step", "label": "cron"}]}`

// Requirement: rule-firing/"The gates run in one order". Each row is a row of
// the gate table: which kinds cooldown holds, which every-N counts and gates,
// which the cap binds and which stamp FiredAt.
func TestFireGates(t *testing.T) {
	rows := []struct {
		kind                          fireKind
		label                         string
		cron                          bool
		cooldown, everyN, cap, stamps bool
	}{
		{kind: fireEntry, label: "enter", cooldown: true, everyN: true, cap: true, stamps: true},
		{kind: fireWhileTrue, label: "while", cooldown: true, everyN: true, cap: true, stamps: true},
		{kind: fireRecovery, label: "recover", cap: true, stamps: true},
		{kind: fireExit, label: "exit", cap: true},
		{kind: fireCron, label: "cron", cron: true, cooldown: true, everyN: true},
	}
	for _, row := range rows {
		t.Run(row.label, func(t *testing.T) {
			f := newFiring(t, HandlerConfig{})
			rule := f.load(t, gatesRule)
			if row.cron {
				rule = f.load(t, gatesCronRule)
			}
			ec := &ExecutionContext{EntityID: droneID(t)}

			t.Run("inside the cooldown", func(t *testing.T) {
				st := FireState{FiredAt: at(-30 * time.Second)}
				before := cloneFireState(st)
				got := f.fire(t.Context(), rule, row.kind, &st, ec, fireAt)
				if row.cooldown {
					assert.Equal(t, gateCooldown, got.heldBy)
					assert.Empty(t, got.actions)
					assert.Empty(t, f.steps.take(), "a held call runs nothing")
					assert.Equal(t, before, st, "a held call changes no firing state")
					return
				}
				assert.Equal(t, gateNone, got.heldBy)
				assert.Equal(t, []string{row.label}, f.steps.take(), "never held")
				assert.Zero(t, st.MatchCount, "never counted")
				if row.stamps {
					assert.Equal(t, fireAt, st.FiredAt)
				} else {
					assert.Equal(t, before.FiredAt, st.FiredAt, "an exit never stamps")
				}
			})

			t.Run("every-N", func(t *testing.T) {
				var st FireState
				first := f.fire(t.Context(), rule, row.kind, &st, ec, fireAt)
				if !row.everyN {
					assert.Equal(t, gateNone, first.heldBy)
					assert.Equal(t, []string{row.label}, f.steps.take(), "not gated")
					assert.Zero(t, st.MatchCount, "not counted")
					return
				}
				assert.Equal(t, gateEveryN, first.heldBy)
				assert.Empty(t, f.steps.take(), "the first of two matches runs nothing")
				assert.Equal(t, 1, st.MatchCount)
				assert.True(t, st.FiredAt.IsZero(), "a call that attempted nothing does not stamp")

				second := f.fire(t.Context(), rule, row.kind, &st, ec, at(time.Second))
				assert.Equal(t, gateNone, second.heldBy)
				assert.Equal(t, []string{row.label}, f.steps.take(), "the second of two matches runs the list")
				assert.Equal(t, 2, st.MatchCount)
				assert.Equal(t, at(time.Second), st.FiredAt)
			})

			t.Run("a when that does not hold", func(t *testing.T) {
				// A cron guard may not read $state. fields, which a tick never
				// fills, so it reads a predicate the tick has no entity for.
				when := `"when": [{"field": "$state.iteration", "operator": "gte", "value": 5}]`
				if row.cron {
					declareTestPredicates()
					when = `"when": [{"field": "` + structuralPredicate + `", "operator": "eq", "value": "open"}]`
				}
				guarded := f.load(t, guardedOnEveryList(row.cron, when))
				guardEC := &ExecutionContext{EntityID: droneID(t), conditionFields: expression.StateFields{"$state.iteration": 1}}
				var st FireState
				got := f.fire(t.Context(), guarded, row.kind, &st, guardEC, fireAt)
				assert.Equal(t, []actionStatus{actionSkippedWhen}, statuses(got))
				assert.Empty(t, f.steps.take())
				assert.Empty(t, st.ActionIterations, "a skipped guard counts nothing")
				assert.True(t, st.FiredAt.IsZero(), "nothing attempted, nothing stamped")
			})

			t.Run("an action at its cap", func(t *testing.T) {
				capped := f.load(t, guardedOnEveryList(row.cron, `"id": "step", "max_iterations": 1`))
				st := FireState{ActionIterations: map[string]int{"step": 1}}
				got := f.fire(t.Context(), capped, row.kind, &st, ec, fireAt)
				if row.cap {
					assert.Equal(t, []actionStatus{actionSkippedCap}, statuses(got))
					assert.Empty(t, f.steps.take())
					assert.Equal(t, map[string]int{"step": 1}, st.ActionIterations)
					return
				}
				// A cron call has no cap: it runs and sets FiredAt.
				assert.Equal(t, []actionStatus{actionRan}, statuses(got))
				assert.Equal(t, []string{row.label}, f.steps.take())
				assert.Equal(t, fireAt, st.FiredAt)
			})
		})
	}
}

// guardedOnEveryList is a rule with no gates whose every list holds one step,
// labelled for its list, carrying extra core keys; the cron one when cron is
// set.
func guardedOnEveryList(cron bool, extra string) string {
	step := func(label string) string {
		return fmt.Sprintf(`[{"type": "test_step", "label": %q, %s}]`, label, extra)
	}
	if cron {
		return fmt.Sprintf(`{"id": "guarded-cron", "type": "cron", "schedule": "@hourly",
		  "actions": %s}`, step("cron"))
	}
	return fmt.Sprintf(`{"id": "guarded", "type": "expression",
	  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
	  "on_enter": %s, "while_true": %s, "on_recovery": %s, "on_exit": %s}`,
		step("enter"), step("while"), step("recover"), step("exit"))
}

// Requirement: rule-firing/"Cooldown holds back entries per rule and entity".
// Each call names its own time, so no test waits for a window to end.
func TestCooldown(t *testing.T) {
	const rule = `{"id": "cool", "type": "expression", "cooldown": "1m",
	  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
	  "on_enter": [{"type": "test_step", "label": "enter", "max_iterations": 0}],
	  "while_true": [{"type": "test_step", "label": "while", "max_iterations": 0}],
	  "on_exit": [{"type": "test_step", "label": "exit", "max_iterations": 0}]}`
	entityA := semanticDrone(t, "a")
	entityB := semanticDrone(t, "b")

	t.Run("two entities in one window", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, rule)
		var stA, stB FireState
		f.fire(t.Context(), r, fireEntry, &stA, &ExecutionContext{EntityID: entityA}, fireAt)
		require.Equal(t, []string{"enter"}, f.steps.take())
		got := f.fire(t.Context(), r, fireEntry, &stB, &ExecutionContext{EntityID: entityB}, at(10*time.Second))
		assert.Equal(t, gateNone, got.heldBy, "A's window does not hold B")
		assert.Equal(t, []string{"enter"}, f.steps.take())
	})

	t.Run("a held entry fires after the window, and an exit is never held", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, rule)
		ec := &ExecutionContext{EntityID: entityA}
		var st FireState
		f.fire(t.Context(), r, fireEntry, &st, ec, fireAt)
		require.Equal(t, []string{"enter"}, f.steps.take())

		got := f.fire(t.Context(), r, fireExit, &st, ec, at(20*time.Second))
		assert.Equal(t, gateNone, got.heldBy)
		assert.Equal(t, []string{"exit"}, f.steps.take(), "an exit inside the window runs")
		assert.Equal(t, fireAt, st.FiredAt, "an exit does not restart the window")

		got = f.fire(t.Context(), r, fireEntry, &st, ec, at(30*time.Second))
		assert.Equal(t, gateCooldown, got.heldBy)
		assert.Empty(t, f.steps.take(), "the second entry inside the window runs nothing")

		got = f.fire(t.Context(), r, fireWhileTrue, &st, ec, at(40*time.Second))
		assert.Equal(t, gateCooldown, got.heldBy, "while_true is held too")
		assert.Empty(t, f.steps.take())

		got = f.fire(t.Context(), r, fireEntry, &st, ec, at(61*time.Second))
		assert.Equal(t, gateNone, got.heldBy)
		assert.Equal(t, []string{"enter"}, f.steps.take(), "the evaluation after the window enters")
		assert.Equal(t, at(61*time.Second), st.FiredAt)
	})

	t.Run("the window is the cooldown from FiredAt, its end excluded", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, rule)
		ec := &ExecutionContext{EntityID: entityA}
		st := FireState{FiredAt: fireAt}
		assert.Equal(t, gateCooldown, f.fire(t.Context(), r, fireEntry, &st, ec, at(time.Minute-time.Nanosecond)).heldBy)
		assert.Equal(t, gateNone, f.fire(t.Context(), r, fireEntry, &st, ec, at(time.Minute)).heldBy)
	})

	t.Run("a replay of a held call after the window fires", func(t *testing.T) {
		// The same call twice, as a replay of one revision is: held inside the
		// window, it changed nothing, so the replay after it fires.
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, rule)
		ec := &ExecutionContext{EntityID: entityA}
		st := FireState{FiredAt: fireAt}
		held := cloneFireState(st)
		require.Equal(t, gateCooldown, f.fire(t.Context(), r, fireEntry, &st, ec, at(5*time.Second)).heldBy)
		require.Equal(t, held, st)
		got := f.fire(t.Context(), r, fireEntry, &st, ec, at(2*time.Minute))
		assert.Equal(t, gateNone, got.heldBy)
		assert.Equal(t, []string{"enter"}, f.steps.take())
	})

	t.Run("a stored window survives a restart", func(t *testing.T) {
		// The firing state travels in the stored record: one saved and read
		// back, as a new process reads it, still holds the window.
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, rule)
		ec := &ExecutionContext{EntityID: entityA}
		var st FireState
		f.fire(t.Context(), r, fireEntry, &st, ec, fireAt)
		require.Equal(t, []string{"enter"}, f.steps.take())
		restored := storeAndReload(t, st)
		assert.Equal(t, gateCooldown, f.fire(t.Context(), r, fireEntry, &restored, ec, at(30*time.Second)).heldBy)
		assert.Empty(t, f.steps.take())
	})

	t.Run("no cooldown holds nothing", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, strings.Replace(rule, `"cooldown": "1m",`, "", 1))
		ec := &ExecutionContext{EntityID: entityA}
		st := FireState{FiredAt: fireAt}
		assert.Equal(t, gateNone, f.fire(t.Context(), r, fireEntry, &st, ec, fireAt).heldBy)
		assert.Equal(t, []string{"enter"}, f.steps.take())
	})
}

// semanticDrone is a drone entity ID with the given instance.
func semanticDrone(t *testing.T, instance string) string {
	t.Helper()
	return strings.TrimSuffix(droneID(t), "001") + instance
}

// storeAndReload writes st inside a record as the state tracker stores it and
// reads it back.
func storeAndReload(t *testing.T, st FireState) FireState {
	t.Helper()
	data, err := json.Marshal(MatchState{RuleID: "r", EntityKey: "k", FireState: st})
	require.NoError(t, err)
	var back MatchState
	require.NoError(t, json.Unmarshal(data, &back))
	return back.FireState
}

// Requirement: rule-firing/"A gated entry waits for a later evaluation", the
// count's part, and "The gates run in one order", every-N's part.
func TestFireEveryN(t *testing.T) {
	ruleWithN := func(n int) string {
		return fmt.Sprintf(`{"id": "every-n", "type": "expression", "fire_every_n_events": %d,
		  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
		  "on_enter": [{"type": "test_step", "label": "enter", "max_iterations": 0}],
		  "while_true": [{"type": "test_step", "label": "while", "max_iterations": 0}],
		  "on_exit": [{"type": "test_step", "label": "exit", "max_iterations": 0}]}`, n)
	}
	entityA := semanticDrone(t, "a")
	entityB := semanticDrone(t, "b")

	t.Run("the Nth match in a row enters", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, ruleWithN(3))
		ec := &ExecutionContext{EntityID: entityA}
		var st FireState
		for i := 1; i <= 2; i++ {
			got := f.fire(t.Context(), r, fireEntry, &st, ec, at(time.Duration(i)*time.Second))
			assert.Equal(t, gateEveryN, got.heldBy, "match %d", i)
		}
		assert.Empty(t, f.steps.take())
		got := f.fire(t.Context(), r, fireEntry, &st, ec, at(3*time.Second))
		assert.Equal(t, gateNone, got.heldBy)
		assert.Equal(t, []string{"enter"}, f.steps.take(), "on_enter runs once, on the third")
		assert.Equal(t, 3, st.MatchCount)
	})

	t.Run("the count carries across an exit", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, ruleWithN(3))
		ec := &ExecutionContext{EntityID: entityA}
		var st FireState
		var ran []string
		for _, kind := range []fireKind{fireEntry, fireEntry, fireEntry, fireWhileTrue, fireWhileTrue, fireExit, fireEntry} {
			f.fire(t.Context(), r, kind, &st, ec, fireAt)
			ran = append(ran, strings.Join(f.steps.take(), "+"))
		}
		// Entered at 3, matched on to 5, exited (not counted), then the first
		// match after the exit is the 6th.
		assert.Equal(t, []string{"", "", "enter", "", "", "exit", "enter"}, ran)
		assert.Equal(t, 6, st.MatchCount)
	})

	t.Run("N of 0 and 1 count nothing and run every call", func(t *testing.T) {
		for _, n := range []int{0, 1} {
			f := newFiring(t, HandlerConfig{})
			r := f.load(t, ruleWithN(n))
			ec := &ExecutionContext{EntityID: entityA}
			var st FireState
			for range 4 {
				assert.Equal(t, gateNone, f.fire(t.Context(), r, fireWhileTrue, &st, ec, fireAt).heldBy, "N = %d", n)
			}
			assert.Equal(t, []string{"while", "while", "while", "while"}, f.steps.take(), "N = %d", n)
			assert.Zero(t, st.MatchCount, "N = %d", n)
		}
	})

	t.Run("each multiple of N fires", func(t *testing.T) {
		for _, tc := range []struct {
			n, calls int
			fires    []int
		}{
			{n: 2, calls: 6, fires: []int{2, 4, 6}},
			{n: 10, calls: 31, fires: []int{10, 20, 30}},
		} {
			f := newFiring(t, HandlerConfig{})
			r := f.load(t, ruleWithN(tc.n))
			ec := &ExecutionContext{EntityID: entityA}
			var st FireState
			var fired []int
			for call := 1; call <= tc.calls; call++ {
				if f.fire(t.Context(), r, fireWhileTrue, &st, ec, fireAt).heldBy == gateNone {
					fired = append(fired, call)
				}
			}
			assert.Equal(t, tc.fires, fired, "N = %d", tc.n)
		}
	})

	t.Run("a list with no actions still counts", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, `{"id": "every-n-empty", "type": "expression", "fire_every_n_events": 2,
		  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
		  "on_enter": [{"type": "test_step", "label": "enter"}]}`)
		ec := &ExecutionContext{EntityID: entityA}
		var st FireState
		f.fire(t.Context(), r, fireWhileTrue, &st, ec, fireAt)
		assert.Equal(t, 1, st.MatchCount, "a while_true with no list is counted")
		f.fire(t.Context(), r, fireEntry, &st, ec, fireAt)
		assert.Equal(t, []string{"enter"}, f.steps.take(), "so the entry is the second match")
	})

	t.Run("keys count apart", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, ruleWithN(3))
		var stA, stB FireState
		for range 3 {
			f.fire(t.Context(), r, fireEntry, &stA, &ExecutionContext{EntityID: entityA}, fireAt)
		}
		assert.Equal(t, []string{"enter"}, f.steps.take(), "A's third match enters")
		for range 2 {
			f.fire(t.Context(), r, fireEntry, &stB, &ExecutionContext{EntityID: entityB}, fireAt)
		}
		assert.Empty(t, f.steps.take(), "B has matched only twice")
	})

	t.Run("a stored count survives a restart", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, ruleWithN(3))
		ec := &ExecutionContext{EntityID: entityA}
		var st FireState
		f.fire(t.Context(), r, fireEntry, &st, ec, fireAt)
		f.fire(t.Context(), r, fireEntry, &st, ec, fireAt)
		restored := storeAndReload(t, st)
		f.fire(t.Context(), r, fireEntry, &restored, ec, fireAt)
		assert.Equal(t, []string{"enter"}, f.steps.take())
	})
}

// enterTimes calls fire for an entry n times, each followed by an exit, as a
// rule entering and leaving its match does, and returns the labels run.
func enterTimes(t *testing.T, f firing, r *Rule, st *FireState, key string, n int) []string {
	t.Helper()
	ec := &ExecutionContext{EntityID: key}
	for range n {
		f.fire(t.Context(), r, fireEntry, st, ec, fireAt)
		f.fire(t.Context(), r, fireExit, st, ec, fireAt)
	}
	return f.steps.take()
}

// Requirement: rule-firing/"No action runs more than its cap".
func TestFiringCap(t *testing.T) {
	entityA := semanticDrone(t, "a")
	entityB := semanticDrone(t, "b")
	onEnter := func(actions string) string {
		return `{"id": "cap", "type": "expression",
		  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
		  "on_enter": ` + actions + `}`
	}

	t.Run("no max_iterations caps at three", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, onEnter(`[{"type": "test_step", "label": "a"}]`))
		var st FireState
		assert.Len(t, enterTimes(t, f, r, &st, entityA, 5), 3, "five entries, three runs")
		assert.Equal(t, map[string]int{r.onEnter[0].key: 3}, st.ActionIterations)
	})

	t.Run("max_iterations 1 runs once", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, onEnter(`[{"type": "test_step", "label": "a", "max_iterations": 1}]`))
		var st FireState
		assert.Len(t, enterTimes(t, f, r, &st, entityA, 5), 1)
	})

	t.Run("max_iterations 0 is no cap", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, onEnter(`[{"type": "test_step", "label": "a", "max_iterations": 0}]`))
		var st FireState
		assert.Len(t, enterTimes(t, f, r, &st, entityA, 10), 10)
	})

	t.Run("each key has its own count", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, onEnter(`[{"type": "test_step", "label": "a", "max_iterations": 2}]`))
		var stA, stB FireState
		assert.Len(t, enterTimes(t, f, r, &stA, entityA, 5), 2)
		assert.Len(t, enterTimes(t, f, r, &stB, entityB, 5), 2)
	})

	t.Run("the cap holds across while_true calls", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, `{"id": "cap", "type": "expression",
		  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
		  "while_true": [{"type": "test_step", "label": "w", "max_iterations": 2}]}`)
		ec := &ExecutionContext{EntityID: entityA}
		var st FireState
		for range 5 {
			f.fire(t.Context(), r, fireWhileTrue, &st, ec, fireAt)
		}
		assert.Equal(t, []string{"w", "w"}, f.steps.take())
	})

	t.Run("two actions with one id share a count", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, onEnter(`[{"type": "test_step", "label": "a", "id": "shared", "max_iterations": 2},
		  {"type": "test_step", "label": "b", "id": "shared", "max_iterations": 2}]`))
		var st FireState
		assert.Equal(t, []string{"a", "b"}, enterTimes(t, f, r, &st, entityA, 5),
			"both run on the first entry, neither after")
		assert.Equal(t, map[string]int{"shared": 2}, st.ActionIterations)
	})

	t.Run("a failed attempt counts", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, onEnter(`[{"type": "test_step", "label": "a", "result": "fail"}]`))
		var st FireState
		assert.Len(t, enterTimes(t, f, r, &st, entityA, 5), 3, "a failing action is attempted three times")
	})

	t.Run("a stored count survives a restart", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, onEnter(`[{"type": "test_step", "label": "a", "max_iterations": 2}]`))
		var st FireState
		require.Len(t, enterTimes(t, f, r, &st, entityA, 2), 2)
		restored := storeAndReload(t, st)
		assert.Empty(t, enterTimes(t, f, r, &restored, entityA, 3), "the restored count is at the cap")
	})
}

// capWarning is one firing-cap warning as the JSON log handler writes it.
type capWarning struct {
	Level     string `json:"level"`
	Msg       string `json:"msg"`
	RuleID    string `json:"rule_id"`
	CapKey    string `json:"cap_key"`
	EntityKey string `json:"entity_key"`
	Count     int    `json:"count"`
	Cap       int    `json:"cap"`
	NoFact    string `json:"fact_not_written"`
	ErrorText string `json:"error"`
	Class     string `json:"class"`
	Action    string `json:"action_type"`
}

// jsonLog points the process logger at a buffer of JSON lines, every level
// included, for the rest of the test. The logger is process-wide, so no test
// that calls this runs in parallel.
func jsonLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// logLines returns the lines logged with msg since the last call, and empties
// the buffer.
func logLines(t *testing.T, buf *bytes.Buffer, msg string) []capWarning {
	t.Helper()
	var out []capWarning
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var w capWarning
		require.NoError(t, json.Unmarshal([]byte(line), &w), "log line %q", line)
		if w.Msg == msg {
			out = append(out, w)
		}
	}
	buf.Reset()
	return out
}

const (
	capSkipMsg      = "rule action skipped at its firing cap"
	capFactFailMsg  = "rule could not write that an action is capped"
	actionFailedMsg = "rule action failed"
)

// failingRequester is the request/reply call a real triple writer sends
// through, which fails the test when called: a refusal must send nothing.
type failingRequester struct{ t *testing.T }

func (r failingRequester) RequestClassified(context.Context, string, []byte, time.Duration) ([]byte, error) {
	r.t.Errorf("a refused write sent a request")
	return nil, errors.New("not sent")
}

// Requirement: rule-firing/"A capped action is reported".
func TestCapReported(t *testing.T) {
	const capped = `{"id": "capped-rule", "type": "expression",
	  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
	  "on_enter": [{"type": "test_step", "label": "a", "id": "steer", "max_iterations": 1}]}`
	entity := droneID(t)
	stepLabels := map[string]string{"rule_id": "capped-rule", "action_type": stepType}

	t.Run("each skip moves the metric and warns; the first adds one statement", func(t *testing.T) {
		logs := jsonLog(t)
		f := newFiring(t, HandlerConfig{TripleWrites: true})
		r := f.load(t, capped)
		var st FireState
		require.Len(t, enterTimes(t, f, r, &st, entity, 4), 1, "one run, then three skips")

		assert.InDelta(t, 3, f.counter(t, cappedTotal, stepLabels), 0)
		warnings := logLines(t, logs, capSkipMsg)
		require.Len(t, warnings, 3)
		for _, w := range warnings {
			assert.Equal(t, capWarning{Level: "WARN", Msg: capSkipMsg, RuleID: "capped-rule", CapKey: "steer",
				EntityKey: entity, Count: 1, Cap: 1, Action: stepType}, w)
		}
		assert.Equal(t, []tripleCall{{verb: "add", ruleID: "capped-rule", subject: entity,
			predicate: "rule.action.capped", object: "capped-rule:steer"}}, f.triples.writes())
		assert.Equal(t, []string{"steer"}, st.ReportedCaps)
	})

	t.Run("later skips add none, across a restart", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{TripleWrites: true})
		r := f.load(t, capped)
		var st FireState
		enterTimes(t, f, r, &st, entity, 2)
		require.Len(t, f.triples.writes(), 1)
		restored := storeAndReload(t, st)
		enterTimes(t, f, r, &restored, entity, 3)
		assert.InDelta(t, 4, f.counter(t, cappedTotal, stepLabels), 0)
		assert.Len(t, f.triples.writes(), 1, "the stored record notes the statement")
	})

	t.Run("triple writes off write nothing, and the warning says why", func(t *testing.T) {
		logs := jsonLog(t)
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, capped)
		var st FireState
		enterTimes(t, f, r, &st, entity, 3)
		assert.InDelta(t, 2, f.counter(t, cappedTotal, stepLabels), 0)
		warnings := logLines(t, logs, capSkipMsg)
		require.Len(t, warnings, 2)
		for _, w := range warnings {
			assert.Contains(t, w.NoFact, noTripleWritesText)
		}
		assert.Empty(t, st.ReportedCaps)
	})

	t.Run("a key that is not an entity ID writes nothing, and the warning says why", func(t *testing.T) {
		logs := jsonLog(t)
		f := newFiring(t, HandlerConfig{TripleWrites: true})
		r := f.load(t, capped)
		var st FireState
		enterTimes(t, f, r, &st, "message-7f3a", 2)
		assert.Empty(t, f.triples.writes())
		warnings := logLines(t, logs, capSkipMsg)
		require.Len(t, warnings, 1)
		assert.Equal(t, "message-7f3a", warnings[0].EntityKey)
		assert.Contains(t, warnings[0].NoFact, "not an entity ID")
		assert.Empty(t, st.ReportedCaps)
	})

	t.Run("a failed write is logged, counted and tried at the next skip", func(t *testing.T) {
		logs := jsonLog(t)
		f := newFiring(t, HandlerConfig{TripleWrites: true})
		r := f.load(t, capped)
		var st FireState
		f.triples.fail = errs.Classified(errs.ErrorTransient, errors.New("graph-ingest unavailable"))
		enterTimes(t, f, r, &st, entity, 2)
		failures := logLines(t, logs, capFactFailMsg)
		require.Len(t, failures, 1)
		assert.Equal(t, "ERROR", failures[0].Level)
		assert.Equal(t, "capped-rule", failures[0].RuleID)
		assert.Equal(t, "steer", failures[0].CapKey)
		assert.Equal(t, entity, failures[0].EntityKey)
		assert.Contains(t, failures[0].ErrorText, "graph-ingest unavailable")
		assert.InDelta(t, 1, f.counter(t, failuresTotal, map[string]string{"action_type": "cap_fact", "class": "transient"}), 0)
		assert.Empty(t, st.ReportedCaps)

		f.triples.fail = nil
		enterTimes(t, f, r, &st, entity, 1)
		assert.Len(t, f.triples.writes(), 1, "the next skip writes it")
		assert.Equal(t, []string{"steer"}, st.ReportedCaps)
	})

	t.Run("a refused write is logged and counted at each skip", func(t *testing.T) {
		// The real writer refuses, before sending, a predicate the vocabulary
		// does not declare. The vocabulary package declares the cap
		// predicate, so the test empties the vocabulary to have the writer
		// refuse it.
		restore := vocabulary.SnapshotRegistry()
		t.Cleanup(restore)
		vocabulary.ClearRegistry()
		require.Error(t, vocabulary.RequireDeclaredPredicate("rule.action.capped"))

		logs := jsonLog(t)
		steps := &stepHandler{}
		h, err := NewHandlers(map[string]ActionHandler{stepType: steps}, HandlerConfig{TripleWrites: true})
		require.NoError(t, err)
		writer, err := newTripleWriter(failingRequester{t: t})
		require.NoError(t, err)
		registry := metric.NewMetricsRegistry()
		executor, err := newActionExecutor(h, executorDeps{publisher: &standInPublisher{}, kv: &standInKV{},
			triples: writer, registry: registry, packID: testPackID})
		require.NoError(t, err)
		f := firing{testExecutor: testExecutor{actionExecutor: executor}, handlers: h, steps: steps, registry: registry}
		r := f.load(t, capped)
		var st FireState
		enterTimes(t, f, r, &st, entity, 3)

		failures := logLines(t, logs, capFactFailMsg)
		require.Len(t, failures, 2, "each skip tries and is refused")
		for _, w := range failures {
			assert.Contains(t, w.ErrorText, "rule.action.capped")
		}
		assert.InDelta(t, 2, f.counter(t, failuresTotal, map[string]string{"action_type": "cap_fact", "class": "invalid"}), 0)
		assert.Empty(t, st.ReportedCaps)
	})
}

// Requirement: rule-firing/"A capped action is reported", scenario "The
// predicate is declared with no call". Nothing in this test declares a
// predicate; the spelling is written out, so a renamed predicate fails it.
func TestCapPredicateDeclared(t *testing.T) {
	require.NoError(t, vocabulary.RequireDeclaredPredicate("rule.action.capped"))
}

// Requirement: rule-firing/"A failed action does not stop the list".
func TestFailedActionContinues(t *testing.T) {
	entity := droneID(t)
	list := func(actions string) string {
		return `{"id": "fails", "type": "expression",
		  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
		  "on_enter": ` + actions + `}`
	}

	t.Run("the first of two fails and the second runs", func(t *testing.T) {
		logs := jsonLog(t)
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, list(`[{"type": "test_step", "label": "a", "result": "fail"}, {"type": "test_step", "label": "b"}]`))
		var st FireState
		got := f.fire(t.Context(), r, fireEntry, &st, &ExecutionContext{EntityID: entity}, fireAt)
		assert.Equal(t, []string{"a", "b"}, f.steps.take())
		require.Equal(t, []actionStatus{actionFailed, actionRan}, statuses(got))
		require.Error(t, got.actions[0].err)
		assert.InDelta(t, 1, f.counter(t, failuresTotal, map[string]string{"action_type": stepType, "class": "fatal"}), 0)
		failures := logLines(t, logs, actionFailedMsg)
		require.Len(t, failures, 1)
		assert.Equal(t, "ERROR", failures[0].Level)
		assert.Equal(t, "fails", failures[0].RuleID)
		assert.Equal(t, stepType, failures[0].Action)
		assert.Equal(t, entity, failures[0].EntityKey)
		assert.Equal(t, "fatal", failures[0].Class)
		assert.Equal(t, fireAt, st.FiredAt, "a call that attempted an action stamps, whatever the outcome")
		assert.Equal(t, 1, st.ActionIterations[r.onEnter[0].key], "the failed attempt counts")
	})

	t.Run("the class is the error's", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, list(`[{"type": "test_step", "label": "a", "result": "transient"}]`))
		var st FireState
		f.fire(t.Context(), r, fireEntry, &st, &ExecutionContext{EntityID: entity}, fireAt)
		assert.InDelta(t, 1, f.counter(t, failuresTotal, map[string]string{"action_type": stepType, "class": "transient"}), 0)
	})

	t.Run("a built-in action's failure is counted under its type", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		f.publisher.fail = errors.New("publish refused")
		r := f.load(t, list(`[{"type": "publish", "subject": "alerts.raised"}, {"type": "test_step", "label": "b"}]`))
		var st FireState
		got := f.fire(t.Context(), r, fireEntry, &st, &ExecutionContext{EntityID: entity}, fireAt)
		assert.Equal(t, []actionStatus{actionFailed, actionRan}, statuses(got))
		assert.Equal(t, []string{"b"}, f.steps.take())
		assert.InDelta(t, 1, f.counter(t, failuresTotal, map[string]string{"action_type": ActionTypePublish, "class": "fatal"}), 0)
	})

	t.Run("an executor given no registry still runs and continues", func(t *testing.T) {
		steps := &stepHandler{}
		h, err := NewHandlers(map[string]ActionHandler{stepType: steps}, HandlerConfig{})
		require.NoError(t, err)
		f := firing{testExecutor: newTestExecutorWith(t, h, nil), handlers: h, steps: steps}
		r := f.load(t, list(`[{"type": "test_step", "label": "a", "result": "fail"}, {"type": "test_step", "label": "b"}]`))
		var st FireState
		got := f.fire(t.Context(), r, fireEntry, &st, &ExecutionContext{EntityID: entity}, fireAt)
		assert.Equal(t, []actionStatus{actionFailed, actionRan}, statuses(got))
	})

	t.Run("two executors on one registry count into one counter", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		second, err := newActionExecutor(f.handlers, executorDeps{publisher: &standInPublisher{}, kv: &standInKV{},
			registry: f.registry, packID: testPackID})
		require.NoError(t, err)
		r := f.load(t, list(`[{"type": "test_step", "label": "a", "result": "fail"}]`))
		var stA, stB FireState
		f.fire(t.Context(), r, fireEntry, &stA, &ExecutionContext{EntityID: entity}, fireAt)
		second.fire(t.Context(), r, fireEntry, &stB, &ExecutionContext{EntityID: entity}, fireAt)
		assert.InDelta(t, 2, f.counter(t, failuresTotal, map[string]string{"action_type": stepType, "class": "fatal"}), 0)
	})
}

// Requirement: rule-firing/"A failed action does not stop the list", the
// guard's part.
func TestWhenErrorIsFailure(t *testing.T) {
	entity := droneID(t)
	guarded := func(when string) string {
		return `{"id": "guards", "type": "expression",
		  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
		  "on_enter": [{"type": "test_step", "label": "a", "when": ` + when + `}, {"type": "test_step", "label": "b"}]}`
	}
	ec := func() *ExecutionContext {
		return &ExecutionContext{EntityID: entity, MessageData: map[string]any{"name": "text"}}
	}

	for _, tc := range []struct{ name, when string }{
		// length_eq cannot read "abc" as a length, so the guard has no answer.
		{"an operator that cannot use its value", `[{"field": "$message.name", "operator": "length_eq", "value": "abc"}]`},
		{"a value token that does not resolve", `[{"field": "$message.name", "operator": "eq", "value": "$message.absent"}]`},
	} {
		t.Run(tc.name+" is a failure", func(t *testing.T) {
			logs := jsonLog(t)
			f := newFiring(t, HandlerConfig{})
			r := f.load(t, guarded(tc.when))
			var st FireState
			got := f.fire(t.Context(), r, fireEntry, &st, ec(), fireAt)
			assert.Equal(t, []string{"b"}, f.steps.take(), "the guarded action does not run, the next does")
			require.Equal(t, []actionStatus{actionGuardFailed, actionRan}, statuses(got))
			require.Error(t, got.actions[0].err)
			assert.InDelta(t, 1, f.counter(t, failuresTotal, map[string]string{"action_type": stepType, "class": "fatal"}), 0)
			failures := logLines(t, logs, actionFailedMsg)
			require.Len(t, failures, 1)
			assert.Equal(t, "guards", failures[0].RuleID)
			assert.Zero(t, st.ActionIterations[r.onEnter[0].key], "a guard that failed counts no attempt")
		})
	}

	t.Run("a guard that failed alone attempts nothing", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, `{"id": "guards", "type": "expression",
		  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
		  "on_enter": [{"type": "test_step", "label": "a",
		    "when": [{"field": "$message.name", "operator": "length_eq", "value": "abc"}]}]}`)
		var st FireState
		got := f.fire(t.Context(), r, fireEntry, &st, ec(), fireAt)
		assert.False(t, got.attempted())
		assert.True(t, st.FiredAt.IsZero())
	})

	t.Run("an absent required field is no match, not a failure", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, guarded(`[{"field": "$message.absent", "operator": "eq", "value": "x", "required": true}]`))
		var st FireState
		got := f.fire(t.Context(), r, fireEntry, &st, ec(), fireAt)
		assert.Equal(t, []actionStatus{actionSkippedWhen, actionRan}, statuses(got))
		assert.Equal(t, []string{"b"}, f.steps.take())
		assert.Zero(t, f.counter(t, failuresTotal, map[string]string{"action_type": stepType, "class": "fatal"}))
	})

	t.Run("a guard reads the firing's fields and message", func(t *testing.T) {
		f := newFiring(t, HandlerConfig{})
		r := f.load(t, guarded(`[{"field": "$state.iteration", "operator": "eq", "value": 2},
		  {"field": "$message.name", "operator": "eq", "value": "text"}]`))
		fired := ec()
		fired.conditionFields = expression.StateFields{"$state.iteration": 2}
		var st FireState
		got := f.fire(t.Context(), r, fireEntry, &st, fired, fireAt)
		assert.Equal(t, []actionStatus{actionRan, actionRan}, statuses(got))
		assert.Equal(t, []string{"a", "b"}, f.steps.take())
	})
}

// Requirement: rule-firing/"A deny verdict stops the list".
func TestDenyStopsList(t *testing.T) {
	f := newFiring(t, HandlerConfig{})
	r := f.load(t, `{"id": "denies", "type": "expression",
	  "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}],
	  "on_enter": [{"type": "test_step", "label": "a"}, {"type": "test_step", "label": "deny", "result": "deny"},
	    {"type": "test_step", "label": "c"}]}`)
	ec := &ExecutionContext{EntityID: droneID(t), State: &MatchState{RuleID: "denies"}}
	var st FireState
	got := f.fire(t.Context(), r, fireEntry, &st, ec, fireAt)

	assert.Equal(t, []string{"a", "deny"}, f.steps.take(), "c does not run")
	require.Equal(t, []actionStatus{actionRan, actionDenied, actionNotReached}, statuses(got))
	var verdict *DenyVerdict
	require.ErrorAs(t, got.actions[1].err, &verdict)
	assert.Equal(t, "denies", verdict.RuleID)
	for _, class := range []string{"fatal", "transient", "invalid"} {
		assert.Zero(t, f.counter(t, failuresTotal, map[string]string{"action_type": stepType, "class": class}),
			"a deny is not a failure")
	}
	assert.Equal(t, map[string]int{r.onEnter[0].key: 1, r.onEnter[1].key: 1}, st.ActionIterations,
		"a and the deny were attempted, c was not")
	assert.Equal(t, fireAt, st.FiredAt)
}
