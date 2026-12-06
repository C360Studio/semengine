package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/lifecycle"
)

// probeType is a product action type that records what each run of it saw:
// the record it was handed and two tokens filled from it. A body with
// "scribble": true then writes over every part of that record.
const probeType = "test_probe"

// probeRun is what one run of a probe action saw.
type probeRun struct {
	label string
	// state is a deep copy of ec.State as the run found it.
	state MatchState
	// iteration and phase are $state.iteration and $entity.lifecycle.phase
	// filled from the run's context.
	iteration, phase string
}

// probeHandler records each probe action it runs. Safe for concurrent use.
type probeHandler struct {
	mu   sync.Mutex
	runs []probeRun
}

func (p *probeHandler) Check(Action) error { return nil }

func (p *probeHandler) Run(ctx context.Context, a Action, ec *ExecutionContext, _ Outputs) error {
	var body struct {
		Label    string `json:"label"`
		Scribble bool   `json:"scribble"`
	}
	if err := json.Unmarshal(a.Body, &body); err != nil {
		return err
	}
	run := probeRun{label: body.Label,
		iteration: ec.SubstituteVariables(ctx, "$state.iteration"),
		phase:     ec.SubstituteVariables(ctx, "$entity.lifecycle.phase")}
	if ec.State != nil {
		run.state = cloneMatchState(*ec.State)
	}
	p.mu.Lock()
	p.runs = append(p.runs, run)
	p.mu.Unlock()
	if body.Scribble && ec.State != nil {
		scribble(ec.State)
	}
	return nil
}

// scribble writes over every field of st, the maps and the slice in place, as
// a handler that ignored the read-only rule would.
func scribble(st *MatchState) {
	st.IsMatching = !st.IsMatching
	st.LastTransition = "scribbled"
	st.TransitionAt = time.Time{}
	st.SourceRevision = 999
	st.LastChecked = time.Time{}
	st.Iteration = 99
	st.MaxIterations = 99
	for k := range st.FieldValues {
		st.FieldValues[k] = "scribbled"
	}
	st.FiredAt = time.Time{}
	st.MatchCount = 99
	for k := range st.ActionIterations {
		st.ActionIterations[k] = 99
	}
	for i := range st.ReportedCaps {
		st.ReportedCaps[i] = "scribbled"
	}
}

// take returns the runs since the last take.
func (p *probeHandler) take() []probeRun {
	p.mu.Lock()
	defer p.mu.Unlock()
	runs := p.runs
	p.runs = nil
	return runs
}

// cloneMatchState copies st deeply, so a test can keep what a record was.
func cloneMatchState(st MatchState) MatchState {
	out := st
	out.FieldValues = maps.Clone(st.FieldValues)
	out.FireState = cloneFireState(st.FireState)
	return out
}

// evalHarness drives the record step as the evaluation will: it keeps each
// rule and key's record encoded as the state tracker stores it, hands the step
// the stored record read back, and stores what the step says to save.
type evalHarness struct {
	executor *actionExecutor
	handlers Handlers
	steps    *stepHandler
	probes   *probeHandler
	stored   map[string][]byte
}

// newEvalHarness builds the executor for a NewHandlers set holding the step
// and probe handlers, with cfg's settings and manager as the lifecycle
// manager when cfg has lifecycle actions on.
func newEvalHarness(t *testing.T, cfg HandlerConfig, manager LifecycleManager) *evalHarness {
	t.Helper()
	declareTestPredicates()
	steps, probes := &stepHandler{}, &probeHandler{}
	h, err := NewHandlers(map[string]ActionHandler{stepType: steps, probeType: probes}, cfg)
	require.NoError(t, err)
	deps := executorDeps{publisher: &standInPublisher{}, kv: &standInKV{}}
	if cfg.TripleWrites {
		deps.triples = &standInTriples{}
	}
	if cfg.LifecycleActions {
		deps.lifecycle = manager
	}
	executor, err := newActionExecutor(h, deps)
	require.NoError(t, err)
	return &evalHarness{executor: executor, handlers: h, steps: steps, probes: probes, stored: map[string][]byte{}}
}

func (h *evalHarness) load(t *testing.T, rule string) *Rule {
	t.Helper()
	def, err := DecodeDefinition([]byte(rule), decodeSource)
	require.NoError(t, err)
	loaded, err := Load(def, decodeSource, h.handlers)
	require.NoError(t, err)
	return loaded
}

// put stores rec as the state tracker would.
func (h *evalHarness) put(t *testing.T, rec MatchState) {
	t.Helper()
	data, err := json.Marshal(rec)
	require.NoError(t, err)
	h.stored[rec.RuleID+"."+rec.EntityKey] = data
}

// record reads the stored record for r and key back.
func (h *evalHarness) record(t *testing.T, r *Rule, key string) (MatchState, bool) {
	t.Helper()
	data, ok := h.stored[r.def.ID+"."+key]
	if !ok {
		return MatchState{}, false
	}
	var rec MatchState
	require.NoError(t, json.Unmarshal(data, &rec))
	return rec, true
}

// evaluate runs the record step for ev over the stored record and stores
// what it says to save.
func (h *evalHarness) evaluate(t *testing.T, r *Rule, ev evaluation) (recorded, error) {
	t.Helper()
	var saved *MatchState
	if rec, ok := h.record(t, r, ev.key); ok {
		saved = &rec
	}
	got, err := h.executor.recordStep(t.Context(), r, saved, ev)
	if got.save != nil {
		h.put(t, *got.save)
	}
	return got, err
}

// mustEvaluate is evaluate for a step that must not fail.
func (h *evalHarness) mustEvaluate(t *testing.T, r *Rule, ev evaluation) recorded {
	t.Helper()
	got, err := h.evaluate(t, r, ev)
	require.NoError(t, err)
	return got
}

// atLevel is an evaluation of the drone whose test.status.level is level, at
// revision rev and time at(rev seconds).
func atLevel(t *testing.T, level int, rev uint64) evaluation {
	t.Helper()
	id := droneID(t)
	return evaluation{key: id, entity: entityWith(id, message.Triple{Predicate: conditionPredicate, Object: level}),
		revision: rev, now: at(time.Duration(rev) * time.Second)}
}

// listsRule matches while test.status.level is 2 or more; each list holds one
// uncapped step labelled and keyed for its list.
const listsRule = `{"id": "lists", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
  "on_enter": [{"type": "test_step", "id": "enter", "label": "enter", "max_iterations": 0}],
  "while_true": [{"type": "test_step", "id": "while", "label": "while", "max_iterations": 0}],
  "on_exit": [{"type": "test_step", "id": "exit", "label": "exit", "max_iterations": 0}]}`

// Requirement: rule-firing/"An evaluation runs the list its transition
// selects". Each record below is written out from the requirement and the
// record's field docs: what a transition sets, what every evaluation sets,
// and what an evaluation without a transition keeps.
func TestEvaluatorTransitions(t *testing.T) {
	t.Run("enter, stay, exit", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, listsRule)
		id := droneID(t)

		got := h.mustEvaluate(t, r, atLevel(t, 3, 1))
		assert.Equal(t, fireEntry, got.kind)
		assert.Equal(t, []string{"enter"}, h.steps.take())
		rec, _ := h.record(t, r, id)
		assert.Equal(t, MatchState{RuleID: "lists", EntityKey: id, IsMatching: true, LastTransition: "entered",
			TransitionAt: at(time.Second), SourceRevision: 1, LastChecked: at(time.Second), Iteration: 1,
			FireState: FireState{FiredAt: at(time.Second), ActionIterations: map[string]int{"enter": 1}}}, rec)

		got = h.mustEvaluate(t, r, atLevel(t, 3, 2))
		assert.Equal(t, fireWhileTrue, got.kind)
		assert.Equal(t, []string{"while"}, h.steps.take())
		rec, _ = h.record(t, r, id)
		assert.Equal(t, MatchState{RuleID: "lists", EntityKey: id, IsMatching: true, LastTransition: "entered",
			TransitionAt: at(time.Second), SourceRevision: 2, LastChecked: at(2 * time.Second), Iteration: 1,
			FireState: FireState{FiredAt: at(2 * time.Second), ActionIterations: map[string]int{"enter": 1, "while": 1}}},
			rec, "a while_true keeps the last transition and its time")

		got = h.mustEvaluate(t, r, atLevel(t, 1, 3))
		assert.Equal(t, fireExit, got.kind)
		assert.Equal(t, []string{"exit"}, h.steps.take())
		rec, _ = h.record(t, r, id)
		assert.Equal(t, MatchState{RuleID: "lists", EntityKey: id, LastTransition: "exited",
			TransitionAt: at(3 * time.Second), SourceRevision: 3, LastChecked: at(3 * time.Second), Iteration: 1,
			FireState: FireState{FiredAt: at(2 * time.Second),
				ActionIterations: map[string]int{"enter": 1, "while": 1, "exit": 1}}},
			rec, "an exit keeps the iteration and does not stamp")

		got = h.mustEvaluate(t, r, atLevel(t, 1, 4))
		assert.Zero(t, got.kind)
		assert.Empty(t, got.fired.actions)
		assert.Empty(t, h.steps.take(), "not matching and not matched before runs no list")
		rec, _ = h.record(t, r, id)
		assert.Equal(t, "exited", rec.LastTransition)
		assert.Equal(t, at(3*time.Second), rec.TransitionAt)
		assert.Equal(t, uint64(4), rec.SourceRevision)
		assert.Equal(t, at(4*time.Second), rec.LastChecked, "every evaluation is checked")
	})

	t.Run("no record and no match saves a record that does not match", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, listsRule)
		got := h.mustEvaluate(t, r, atLevel(t, 1, 1))
		assert.Zero(t, got.kind)
		require.NotNil(t, got.save)
		assert.Equal(t, MatchState{RuleID: "lists", EntityKey: droneID(t), SourceRevision: 1, LastChecked: at(time.Second)},
			*got.save)
	})

	t.Run("on_enter runs once per entry, and each entry counts", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, listsRule)
		var ran []string
		for i, level := range []int{1, 3, 3, 1, 3, 3} {
			h.mustEvaluate(t, r, atLevel(t, level, uint64(i+1)))
			ran = append(ran, h.steps.take()...)
		}
		assert.Equal(t, []string{"enter", "while", "exit", "enter", "while"}, ran)
		rec, _ := h.record(t, r, droneID(t))
		assert.Equal(t, 2, rec.Iteration)
	})

	t.Run("every action of a list runs, a when that does not hold skips its own", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, `{"id": "when", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "on_enter": [
		    {"type": "test_step", "label": "level-3", "when": [{"field": "test.status.level", "operator": "eq", "value": 3}]},
		    {"type": "test_step", "label": "level-5", "when": [{"field": "test.status.level", "operator": "eq", "value": 5}]},
		    {"type": "test_step", "label": "always"}]}`)
		h.mustEvaluate(t, r, atLevel(t, 3, 1))
		assert.Equal(t, []string{"level-3", "always"}, h.steps.take())
	})

	// Every product guard reads $state.iteration. A guard and a $state token
	// in the same action read the record the actions are handed, after its
	// entry was counted.
	t.Run("a $state.iteration guard reads the record the actions get", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, `{"id": "budget", "type": "expression", "max_iterations": 3, "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "on_enter": [
		    {"type": "test_probe", "label": "retry", "max_iterations": 0,
		     "when": [{"field": "$state.iteration", "operator": "lte", "value": 3}]},
		    {"type": "test_probe", "label": "escalate", "max_iterations": 0,
		     "when": [{"field": "$state.iteration", "operator": "gt", "value": 3}]}]}`)
		for entry := 1; entry <= 4; entry++ {
			h.mustEvaluate(t, r, atLevel(t, 3, uint64(2*entry)))
			runs := h.probes.take()
			require.Len(t, runs, 1, "entry %d", entry)
			want := "retry"
			if entry > 3 {
				want = "escalate"
			}
			assert.Equal(t, want, runs[0].label, "entry %d", entry)
			assert.Equal(t, fmt.Sprint(entry), runs[0].iteration, "entry %d: the token reads what the guard read", entry)
			assert.Equal(t, entry, runs[0].state.Iteration, "entry %d", entry)
			assert.Equal(t, 3, runs[0].state.MaxIterations)
			h.mustEvaluate(t, r, atLevel(t, 1, uint64(2*entry+1)))
		}
	})

	t.Run("a message rule's guards read the message", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, `{"id": "governance", "type": "expression",
		  "conditions": [{"field": "$message.tool_name", "operator": "eq", "value": "bash"}],
		  "on_enter": [
		    {"type": "test_step", "label": "reject-cd",
		     "when": [{"field": "$message.command", "operator": "contains", "value": "cd /workspace"}]},
		    {"type": "test_step", "label": "reject-rm",
		     "when": [{"field": "$message.tool_args.command", "operator": "starts_with", "value": "rm"}]},
		    {"type": "test_step", "label": "entity-field",
		     "when": [{"field": "test.status.level", "operator": "eq", "value": 3}]},
		    {"type": "test_step", "label": "first-entry",
		     "when": [{"field": "$state.iteration", "operator": "eq", "value": 1}]},
		    {"type": "test_step", "label": "fallback"}]}`)

		h.mustEvaluate(t, r, evaluation{key: "msg-1", now: fireAt, message: map[string]any{
			"tool_name": "bash", "command": "cd /workspace && ls", "tool_args": map[string]any{"command": "rm -rf /tmp/x"}}})
		assert.Equal(t, []string{"reject-cd", "reject-rm", "first-entry", "fallback"}, h.steps.take())

		h.mustEvaluate(t, r, evaluation{key: "msg-2", now: fireAt, message: map[string]any{
			"tool_name": "bash", "command": "ls /tmp"}})
		assert.Equal(t, []string{"first-entry", "fallback"}, h.steps.take())

		got := h.mustEvaluate(t, r, evaluation{key: "msg-3", now: fireAt, message: map[string]any{"tool_name": "sh"}})
		assert.Zero(t, got.kind)
		assert.Empty(t, h.steps.take())
	})

	t.Run("a transition condition reads the values the last evaluation saved", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, `{"id": "drafting", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "transition", "value": "drafting",
		                  "from": ["created", "rejected"]}],
		  "on_enter": [{"type": "test_step", "label": "drafting"}]}`)
		id := droneID(t)
		status := func(s string, rev uint64) evaluation {
			return evaluation{key: id, entity: entityWith(id, message.Triple{Predicate: conditionPredicate, Object: s}),
				revision: rev, now: at(time.Duration(rev) * time.Second)}
		}

		got := h.mustEvaluate(t, r, status("created", 1))
		assert.Zero(t, got.kind, "no previous value yet")
		rec, _ := h.record(t, r, id)
		assert.Equal(t, map[string]string{conditionPredicate: "created"}, rec.FieldValues)

		got = h.mustEvaluate(t, r, status("drafting", 2))
		assert.Equal(t, fireEntry, got.kind)
		assert.Equal(t, []string{"drafting"}, h.steps.take())
		rec, _ = h.record(t, r, id)
		assert.Equal(t, map[string]string{conditionPredicate: "drafting"}, rec.FieldValues)
	})

	// The previous values are kept for every list's guards, on_recovery's
	// included.
	t.Run("a recovery guard reads the previous value", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, `{"id": "resume", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "on_recovery": [{"type": "test_step", "label": "moved",
		    "when": [{"field": "test.private.status", "operator": "transition", "value": "b"}]}]}`)
		id := droneID(t)
		ev := func(status string, rev uint64, bootstrap bool) evaluation {
			return evaluation{key: id, entity: entityWith(id,
				message.Triple{Predicate: conditionPredicate, Object: 3},
				message.Triple{Predicate: structuralPredicate, Object: status}),
				revision: rev, bootstrap: bootstrap, now: at(time.Duration(rev) * time.Second)}
		}
		h.mustEvaluate(t, r, ev("a", 1, false))
		rec, _ := h.record(t, r, id)
		assert.Equal(t, map[string]string{structuralPredicate: "a"}, rec.FieldValues)

		got := h.mustEvaluate(t, r, ev("b", 2, true))
		assert.Equal(t, fireRecovery, got.kind)
		assert.Equal(t, []string{"moved"}, h.steps.take())
	})

	t.Run("a match that cannot be answered changes nothing and is returned", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, `{"id": "broken", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "length_eq", "value": "abc"}],
		  "on_enter": [{"type": "test_step", "label": "enter"}],
		  "on_exit": [{"type": "test_step", "label": "exit"}]}`)
		saved := MatchState{RuleID: "broken", EntityKey: droneID(t), IsMatching: true, LastTransition: "entered",
			SourceRevision: 1, Iteration: 1}
		h.put(t, saved)

		got, err := h.evaluate(t, r, atLevel(t, 3, 2))
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"broken"`)
		assert.Nil(t, got.save)
		assert.False(t, got.fired.attempted(), "no action ran")
		assert.Empty(t, h.steps.take())
		rec, _ := h.record(t, r, droneID(t))
		assert.Equal(t, saved, rec)
	})

	t.Run("recovery", func(t *testing.T) {
		savedMatch := func(t *testing.T, h *evalHarness, ruleID string, rev uint64) MatchState {
			rec := MatchState{RuleID: ruleID, EntityKey: droneID(t), IsMatching: true, LastTransition: "entered",
				TransitionAt: at(-time.Minute), SourceRevision: rev, LastChecked: at(-time.Minute), Iteration: 1}
			h.put(t, rec)
			return rec
		}
		bootstrap := func(t *testing.T, level int, rev uint64) evaluation {
			ev := atLevel(t, level, rev)
			ev.bootstrap = true
			return ev
		}

		t.Run("on_recovery runs, not on_enter, and a live delivery after does not", func(t *testing.T) {
			h := newEvalHarness(t, HandlerConfig{}, nil)
			r := h.load(t, `{"id": "rec", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
			  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
			  "on_enter": [{"type": "test_step", "label": "enter"}],
			  "while_true": [{"type": "test_step", "label": "while"}],
			  "on_recovery": [{"type": "test_step", "label": "recover"}]}`)
			savedMatch(t, h, "rec", 7)

			got := h.mustEvaluate(t, r, bootstrap(t, 3, 7))
			assert.Equal(t, fireRecovery, got.kind)
			assert.Equal(t, []string{"recover"}, h.steps.take())
			rec, _ := h.record(t, r, droneID(t))
			assert.True(t, rec.IsMatching)
			assert.Equal(t, 2, rec.Iteration, "a recovery counts as an entry")
			assert.Equal(t, "entered", rec.LastTransition)
			assert.Equal(t, at(7*time.Second), rec.TransitionAt)
			assert.Equal(t, uint64(7), rec.SourceRevision)

			got = h.mustEvaluate(t, r, atLevel(t, 3, 7))
			assert.Nil(t, got.save, "a live delivery of the saved revision changes nothing")
			assert.Empty(t, h.steps.take())

			h.mustEvaluate(t, r, atLevel(t, 3, 8))
			assert.Equal(t, []string{"while"}, h.steps.take())
		})

		t.Run("rerun_on_recovery runs on_enter", func(t *testing.T) {
			h := newEvalHarness(t, HandlerConfig{}, nil)
			r := h.load(t, `{"id": "rerun", "type": "expression", "rerun_on_recovery": true,
			  "entity": {"pattern": "c360.*.*.*.*.*"},
			  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
			  "on_enter": [{"type": "test_step", "label": "enter"}]}`)
			saved := savedMatch(t, h, "rerun", 7)
			saved.Iteration = 2
			h.put(t, saved)

			got := h.mustEvaluate(t, r, bootstrap(t, 3, 7))
			assert.Equal(t, fireRecovery, got.kind)
			assert.Equal(t, []string{"enter"}, h.steps.take())
			rec, _ := h.record(t, r, droneID(t))
			assert.Equal(t, 3, rec.Iteration)
		})

		t.Run("a rule that did not opt in runs nothing on its saved revision", func(t *testing.T) {
			h := newEvalHarness(t, HandlerConfig{}, nil)
			r := h.load(t, `{"id": "plain", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
			  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
			  "on_enter": [{"type": "test_step", "label": "enter"}],
			  "while_true": [{"type": "test_step", "label": "while"}]}`)
			saved := savedMatch(t, h, "plain", 7)

			got := h.mustEvaluate(t, r, bootstrap(t, 3, 7))
			assert.Zero(t, got.kind)
			assert.Nil(t, got.save)
			assert.Empty(t, h.steps.take())
			rec, _ := h.record(t, r, droneID(t))
			assert.Equal(t, saved, rec)

			// A snapshot newer than the record is a change the rule has not
			// seen: it is evaluated as a live one would be.
			got = h.mustEvaluate(t, r, bootstrap(t, 3, 8))
			assert.Equal(t, fireWhileTrue, got.kind)
			assert.Equal(t, []string{"while"}, h.steps.take())
		})

		t.Run("an on_recovery-only rule records a live entry, and recovers at bootstrap", func(t *testing.T) {
			h := newEvalHarness(t, HandlerConfig{}, nil)
			r := h.load(t, `{"id": "only", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
			  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
			  "on_recovery": [{"type": "test_step", "label": "recover"}]}`)

			got := h.mustEvaluate(t, r, atLevel(t, 3, 1))
			assert.Equal(t, fireEntry, got.kind)
			assert.Empty(t, h.steps.take())
			rec, _ := h.record(t, r, droneID(t))
			assert.True(t, rec.IsMatching)

			h.mustEvaluate(t, r, atLevel(t, 3, 2))
			assert.Empty(t, h.steps.take())

			got = h.mustEvaluate(t, r, bootstrap(t, 3, 2))
			assert.Equal(t, fireRecovery, got.kind)
			assert.Equal(t, []string{"recover"}, h.steps.take())
		})
	})
}

// Requirement: rule-firing/"A replayed revision changes nothing".
func TestEvaluatorStaleRevision(t *testing.T) {
	const rule = `{"id": "stale", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
	  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
	  "on_enter": [{"type": "test_step", "label": "enter", "max_iterations": 0}],
	  "while_true": [{"type": "test_step", "label": "while", "max_iterations": 0}],
	  "on_recovery": [{"type": "test_step", "label": "recover", "max_iterations": 0}],
	  "on_exit": [{"type": "test_step", "label": "exit", "max_iterations": 0}]}`
	saved := func(t *testing.T, rev uint64, matching bool) MatchState {
		return MatchState{RuleID: "stale", EntityKey: droneID(t), IsMatching: matching, LastTransition: "entered",
			TransitionAt: at(-time.Minute), SourceRevision: rev, LastChecked: at(-time.Minute), Iteration: 1}
	}
	unchanged := func(t *testing.T, h *evalHarness, r *Rule, want MatchState, got recorded) {
		t.Helper()
		assert.Nil(t, got.save)
		assert.Zero(t, got.kind)
		assert.Empty(t, h.steps.take())
		rec, _ := h.record(t, r, droneID(t))
		assert.Equal(t, want, rec)
	}

	t.Run("the saved revision and an older one change nothing, live or at bootstrap", func(t *testing.T) {
		cases := []struct {
			name      string
			rev       uint64
			level     int
			bootstrap bool
			matching  bool
		}{
			{name: "the saved revision, live", rev: 100, level: 3, matching: true},
			{name: "the saved revision, live, that would exit", rev: 100, level: 1, matching: true},
			{name: "an older revision, live", rev: 50, level: 3, matching: true},
			{name: "an older revision at bootstrap", rev: 99, level: 3, bootstrap: true, matching: true},
			{name: "the saved revision at bootstrap, no longer matching", rev: 100, level: 1, bootstrap: true, matching: true},
			{name: "the saved revision at bootstrap, saved not matching", rev: 100, level: 3, bootstrap: true},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				h := newEvalHarness(t, HandlerConfig{}, nil)
				r := h.load(t, rule)
				want := saved(t, 100, c.matching)
				h.put(t, want)
				ev := atLevel(t, c.level, c.rev)
				ev.bootstrap = c.bootstrap
				unchanged(t, h, r, want, h.mustEvaluate(t, r, ev))
			})
		}
	})

	t.Run("a newer revision runs and is saved, so its redelivery changes nothing", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, rule)
		h.put(t, saved(t, 100, true))

		h.mustEvaluate(t, r, atLevel(t, 3, 200))
		assert.Equal(t, []string{"while"}, h.steps.take())
		rec, _ := h.record(t, r, droneID(t))
		assert.Equal(t, uint64(200), rec.SourceRevision)

		unchanged(t, h, r, rec, h.mustEvaluate(t, r, atLevel(t, 3, 200)))
	})

	t.Run("revision 0 is never guarded", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, rule)
		h.put(t, saved(t, 100, true))
		h.mustEvaluate(t, r, atLevel(t, 3, 0))
		assert.Equal(t, []string{"while"}, h.steps.take())
		rec, _ := h.record(t, r, droneID(t))
		assert.Zero(t, rec.SourceRevision, "the record holds the revision evaluated")

		h.mustEvaluate(t, r, atLevel(t, 3, 5))
		assert.Equal(t, []string{"while"}, h.steps.take(), "a record that holds no revision guards none")
	})
}

// gatedRule has a one-minute cooldown and fire_every_n_events, set by the
// test; its on_exit guard names test.private.status, so each recorded
// evaluation keeps that field's value.
const gatedRule = `{"id": "gated", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"}, %s
  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
  "on_enter": [{"type": "test_step", "id": "enter", "label": "enter", "max_iterations": 0}],
  "while_true": [{"type": "test_step", "id": "while", "label": "while", "max_iterations": 0}],
  "on_exit": [{"type": "test_step", "id": "exit", "label": "exit", "max_iterations": 0,
    "when": [{"field": "test.private.status", "operator": "transition", "value": "z"}]}]}`

// Requirement: rule-firing/"A gated entry waits for a later evaluation".
func TestEvaluatorGatedCalls(t *testing.T) {
	id := droneID(t)
	ev := func(level int, status string, rev uint64, now time.Time) evaluation {
		return evaluation{key: id, entity: entityWith(id,
			message.Triple{Predicate: conditionPredicate, Object: level},
			message.Triple{Predicate: structuralPredicate, Object: status}),
			revision: rev, now: now}
	}

	t.Run("an entry every-N stops is not recorded, but its revision and count are", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, fmt.Sprintf(gatedRule, `"fire_every_n_events": 3,`))

		h.mustEvaluate(t, r, ev(1, "s1", 1, at(time.Second)))
		got := h.mustEvaluate(t, r, ev(3, "s2", 2, at(2*time.Second)))
		assert.Equal(t, gateEveryN, got.fired.heldBy)
		assert.Empty(t, h.steps.take())
		rec, _ := h.record(t, r, id)
		assert.Equal(t, MatchState{RuleID: "gated", EntityKey: id, SourceRevision: 2, LastChecked: at(2 * time.Second),
			FieldValues: map[string]string{structuralPredicate: "s1"}, FireState: FireState{MatchCount: 1}}, rec,
			"the match, transition, iteration and previous values stay as they were")

		got = h.mustEvaluate(t, r, ev(3, "s2", 2, at(3*time.Second)))
		assert.Nil(t, got.save, "a replay of a gated revision is not counted again")

		h.mustEvaluate(t, r, ev(3, "s3", 3, at(3*time.Second)))
		assert.Empty(t, h.steps.take(), "the second match is an entry too, and gated")
		got = h.mustEvaluate(t, r, ev(3, "s4", 4, at(4*time.Second)))
		assert.Equal(t, fireEntry, got.kind)
		assert.Equal(t, []string{"enter"}, h.steps.take(), "the third match in a row enters")
		rec, _ = h.record(t, r, id)
		assert.Equal(t, MatchState{RuleID: "gated", EntityKey: id, IsMatching: true, LastTransition: "entered",
			TransitionAt: at(4 * time.Second), SourceRevision: 4, LastChecked: at(4 * time.Second), Iteration: 1,
			FieldValues: map[string]string{structuralPredicate: "s4"},
			FireState:   FireState{FiredAt: at(4 * time.Second), MatchCount: 3, ActionIterations: map[string]int{"enter": 1}}},
			rec)

		got = h.mustEvaluate(t, r, ev(3, "s5", 5, at(5*time.Second)))
		assert.Equal(t, gateEveryN, got.fired.heldBy)
		rec, _ = h.record(t, r, id)
		assert.Equal(t, MatchState{RuleID: "gated", EntityKey: id, IsMatching: true, LastTransition: "entered",
			TransitionAt: at(4 * time.Second), SourceRevision: 5, LastChecked: at(5 * time.Second), Iteration: 1,
			FieldValues: map[string]string{structuralPredicate: "s5"},
			FireState:   FireState{FiredAt: at(4 * time.Second), MatchCount: 4, ActionIterations: map[string]int{"enter": 1}}},
			rec, "a while_true every-N stops is recorded as usual")
	})

	t.Run("a call cooldown holds saves nothing, and its revision fires after the window", func(t *testing.T) {
		h := newEvalHarness(t, HandlerConfig{}, nil)
		r := h.load(t, fmt.Sprintf(gatedRule, `"cooldown": "1m",`))

		h.mustEvaluate(t, r, ev(3, "a", 1, at(0)))
		assert.Equal(t, []string{"enter"}, h.steps.take())
		h.mustEvaluate(t, r, ev(1, "z", 2, at(10*time.Second)))
		assert.Equal(t, []string{"exit"}, h.steps.take(), "an exit is never held")
		afterExit, _ := h.record(t, r, id)

		got := h.mustEvaluate(t, r, ev(3, "b", 3, at(20*time.Second)))
		assert.Equal(t, gateCooldown, got.fired.heldBy)
		assert.Nil(t, got.save)
		assert.Empty(t, h.steps.take())
		rec, _ := h.record(t, r, id)
		assert.Equal(t, afterExit, rec, "a held entry saves nothing, its revision included")

		got = h.mustEvaluate(t, r, ev(3, "b", 3, at(61*time.Second)))
		assert.Equal(t, fireEntry, got.kind)
		assert.Equal(t, []string{"enter"}, h.steps.take(), "the held revision, replayed after the window, enters")

		got = h.mustEvaluate(t, r, ev(3, "c", 4, at(90*time.Second)))
		assert.Equal(t, gateCooldown, got.fired.heldBy)
		assert.Nil(t, got.save, "a held while_true saves nothing")
		rec, _ = h.record(t, r, id)
		assert.Equal(t, uint64(3), rec.SourceRevision)
		assert.Equal(t, map[string]string{structuralPredicate: "b"}, rec.FieldValues,
			"a change read after the window compares against the last saved value")
	})
}

// failingLookup fails the next lookups with the errors in fail, in order, then
// answers from the fake manager.
type failingLookup struct {
	*fakeLifecycleManager
	fail []error
}

func (m *failingLookup) LookupByEntityID(ctx context.Context, entityID string) (lifecycle.Participant, error) {
	if len(m.fail) > 0 {
		err := m.fail[0]
		m.fail = m.fail[1:]
		m.lookups++
		return nil, err
	}
	return m.fakeLifecycleManager.LookupByEntityID(ctx, entityID)
}

// Requirement: rule-firing/"An evaluation runs the list its transition
// selects", a failure before any action.
func TestEvaluatorLifecycleLookup(t *testing.T) {
	lifecycleOn := HandlerConfig{LifecycleActions: true}
	const phaseRule = `{"id": "phase", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
	  "conditions": [{"field": "$entity.lifecycle.phase", "operator": "eq", "value": "flying"}],
	  "on_enter": [{"type": "test_step", "label": "enter"}]}`
	const levelRule = `{"id": "level", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
	  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
	  "on_enter": [{"type": "test_step", "label": "enter"}],
	  "on_recovery": [{"type": "test_step", "label": "recover"}]}`

	t.Run("the phase is read through the lookup", func(t *testing.T) {
		for phase, want := range map[string]bool{"flying": true, "planning": false} {
			mgr := newFakeManager()
			mgr.seed("mission", &fakeParticipant{entityID: droneID(t), phase: phase})
			h := newEvalHarness(t, lifecycleOn, mgr)
			r := h.load(t, phaseRule)
			got := h.mustEvaluate(t, r, atLevel(t, 3, 1))
			assert.Equal(t, want, got.kind == fireEntry, phase)
		}
	})

	// Most entities are not lifecycle participants.
	for name, cause := range map[string]error{
		"not found":               lifecycle.ErrEntityNotFound,
		"not lifecycle-managed":   lifecycle.ErrEntityNotLifecycleManaged,
		"not found, wrapped once": fmt.Errorf("lookup: %w", lifecycle.ErrEntityNotFound),
	} {
		t.Run("an entity that is "+name+" has no lifecycle fields", func(t *testing.T) {
			mgr := &failingLookup{fakeLifecycleManager: newFakeManager(), fail: []error{cause, cause}}
			h := newEvalHarness(t, lifecycleOn, mgr)

			got := h.mustEvaluate(t, h.load(t, levelRule), atLevel(t, 3, 1))
			assert.Equal(t, fireEntry, got.kind, "a rule that reads no lifecycle field answers as without one")
			got = h.mustEvaluate(t, h.load(t, phaseRule), atLevel(t, 3, 1))
			assert.Zero(t, got.kind, "the phase is absent, so the rule does not match")
			assert.Equal(t, []string{"enter"}, h.steps.take())
		})
	}

	t.Run("any other failure changes nothing, and the same snapshot then recovers once", func(t *testing.T) {
		transient := errs.Classified(errs.ErrorTransient, errors.New("lifecycle bucket unavailable"))
		mgr := &failingLookup{fakeLifecycleManager: newFakeManager(), fail: []error{transient}}
		h := newEvalHarness(t, lifecycleOn, mgr)
		r := h.load(t, levelRule)
		saved := MatchState{RuleID: "level", EntityKey: droneID(t), IsMatching: true, LastTransition: "entered",
			SourceRevision: 7, Iteration: 1}
		h.put(t, saved)
		snapshot := atLevel(t, 3, 7)
		snapshot.bootstrap = true

		got, err := h.evaluate(t, r, snapshot)
		require.Error(t, err)
		assert.ErrorIs(t, err, transient)
		assert.True(t, errs.IsTransient(err), "the lookup's class is kept: %v", err)
		assert.Nil(t, got.save)
		assert.False(t, got.fired.attempted(), "the result says no action ran")
		assert.Empty(t, h.steps.take())
		rec, _ := h.record(t, r, droneID(t))
		assert.Equal(t, saved, rec)

		got = h.mustEvaluate(t, r, snapshot)
		assert.Equal(t, fireRecovery, got.kind)
		assert.Equal(t, []string{"recover"}, h.steps.take())
	})

	t.Run("a blocked lookup returns with the caller's context and changes nothing", func(t *testing.T) {
		lookup := &blockingLookup{fakeLifecycleManager: newFakeManager(), started: make(chan struct{})}
		h := newEvalHarness(t, lifecycleOn, lookup)
		r := h.load(t, levelRule)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		type answer struct {
			got recorded
			err error
		}
		done := make(chan answer, 1)
		go func() {
			got, err := h.executor.recordStep(ctx, r, nil, atLevel(t, 3, 1))
			done <- answer{got, err}
		}()

		<-lookup.started
		cancel()
		a := <-done
		require.ErrorIs(t, a.err, context.Canceled)
		assert.Nil(t, a.got.save)
		assert.Empty(t, h.steps.take())
	})

	t.Run("the match, a guard and an action's tokens read one lookup", func(t *testing.T) {
		mgr := newFakeManager()
		mgr.seed("mission", &fakeParticipant{entityID: droneID(t), phase: "flying"})
		h := newEvalHarness(t, lifecycleOn, mgr)
		r := h.load(t, `{"id": "once", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "$entity.lifecycle.phase", "operator": "eq", "value": "$entity.lifecycle.phase"}],
		  "on_enter": [{"type": "test_probe", "label": "probe",
		    "when": [{"field": "$entity.lifecycle.terminal", "operator": "eq", "value": false}]}]}`)
		got := h.mustEvaluate(t, r, atLevel(t, 3, 1))
		assert.Equal(t, fireEntry, got.kind)
		runs := h.probes.take()
		require.Len(t, runs, 1)
		assert.Equal(t, "flying", runs[0].phase)
		assert.Equal(t, 1, mgr.lookups)
	})
}

// Requirement: rule-actions' context is read-only to handlers: a handler that
// writes over the record it is handed changes neither the record saved nor
// the record the step was handed.
func TestHandlersGetRecordCopy(t *testing.T) {
	h := newEvalHarness(t, HandlerConfig{}, nil)
	r := h.load(t, `{"id": "copy", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
	  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
	  "while_true": [{"type": "test_probe", "id": "scribble", "label": "scribble", "scribble": true, "max_iterations": 0},
	                 {"type": "test_probe", "id": "after", "label": "after", "max_iterations": 0}],
	  "on_exit": [{"type": "test_step", "label": "exit",
	    "when": [{"field": "test.private.status", "operator": "transition", "value": "z"}]}]}`)
	id := droneID(t)
	saved := MatchState{RuleID: "copy", EntityKey: id, IsMatching: true, LastTransition: "entered",
		TransitionAt: at(-time.Minute), SourceRevision: 1, LastChecked: at(-time.Minute), Iteration: 2,
		FieldValues: map[string]string{structuralPredicate: "before"},
		FireState: FireState{FiredAt: at(-time.Minute), ActionIterations: map[string]int{"scribble": 1, "other": 5},
			ReportedCaps: []string{"other"}}}
	handed := cloneMatchState(saved)

	got, err := h.executor.recordStep(t.Context(), r, &handed, evaluation{key: id,
		entity: entityWith(id, message.Triple{Predicate: conditionPredicate, Object: 3},
			message.Triple{Predicate: structuralPredicate, Object: "now"}),
		revision: 2, now: fireAt})
	require.NoError(t, err)

	runs := h.probes.take()
	require.Len(t, runs, 2)
	assert.Equal(t, "scribble", runs[0].label)
	assert.Equal(t, 2, runs[0].state.Iteration, "the handler was handed the record")
	assert.Equal(t, []string{"other"}, runs[0].state.ReportedCaps)
	require.NotNil(t, got.save)
	assert.Equal(t, MatchState{RuleID: "copy", EntityKey: id, IsMatching: true, LastTransition: "entered",
		TransitionAt: at(-time.Minute), SourceRevision: 2, LastChecked: fireAt, Iteration: 2,
		FieldValues: map[string]string{structuralPredicate: "now"},
		FireState: FireState{FiredAt: fireAt, ActionIterations: map[string]int{"scribble": 2, "other": 5, "after": 1},
			ReportedCaps: []string{"other"}}}, *got.save)
	assert.Equal(t, saved, handed, "the record the step was handed is unchanged")
}

// Requirement: rule-processor/"A deleted entity exits and loses its records".
// A delete is evaluated as not matching, with no lookup and no match: a saved
// match exits once and saves the exit at the delete's revision; a key with no
// record, a delete at or below the record's revision, and a second delete
// change nothing.
func TestEvaluatorDelete(t *testing.T) {
	mgr := newFakeManager()
	h := newEvalHarness(t, HandlerConfig{LifecycleActions: true}, mgr)
	r := h.load(t, listsRule)
	deleteAt := func(rev uint64) evaluation {
		return evaluation{key: droneID(t), revision: rev, deleted: true, now: at(time.Duration(rev) * time.Second)}
	}

	got := h.mustEvaluate(t, r, deleteAt(3))
	assert.Equal(t, recorded{}, got, "a delete of a key with no record")
	_, stored := h.record(t, r, droneID(t))
	assert.False(t, stored, "a delete of a key with no record saved one")

	h.mustEvaluate(t, r, atLevel(t, 3, 5))
	assert.Equal(t, []string{"enter"}, h.steps.take())
	lookups := mgr.lookups

	assert.Equal(t, recorded{}, h.mustEvaluate(t, r, deleteAt(5)), "a delete at the record's revision")
	got = h.mustEvaluate(t, r, deleteAt(6))
	assert.Equal(t, fireExit, got.kind)
	assert.Equal(t, []string{"exit"}, h.steps.take())
	rec, _ := h.record(t, r, droneID(t))
	assert.False(t, rec.IsMatching)
	assert.Equal(t, uint64(6), rec.SourceRevision)
	assert.Equal(t, string(transitionExited), rec.LastTransition)

	h.mustEvaluate(t, r, deleteAt(7))
	assert.Empty(t, h.steps.take(), "a second delete ran an action")
	assert.Equal(t, lookups, mgr.lookups, "a delete looked the entity up")
}
