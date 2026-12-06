package rule

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/lifecycle"
)

// Requirements: rule-actions/"A lifecycle action moves its participant
// through the manager" and "An unfilled name stops the action" for a
// lifecycle action; rule-definitions/"Lifecycle built-ins are refused when the
// handler set has none" (at load).
func TestLifecycleActions(t *testing.T) {
	declareTestPredicates()
	h, err := NewHandlers(nil, HandlerConfig{LifecycleActions: true})
	require.NoError(t, err)

	// setup builds an executor whose fake manager holds a mission participant
	// at instance in the given phase, changed by adjust when it is not nil.
	setup := func(t *testing.T, instance, phase string, adjust func(*fakeParticipant)) (testExecutor, string) {
		t.Helper()
		executor := newTestExecutor(t, h)
		id := lifecycleEntityID(t, instance)
		p := &fakeParticipant{entityID: id, phase: phase}
		if adjust != nil {
			adjust(p)
		}
		executor.lifecycle.seed("mission", p)
		return executor, id
	}
	run := func(t *testing.T, e testExecutor, body string, ec *ExecutionContext) error {
		t.Helper()
		rule, err := loadOneAction(t, h, body)
		require.NoError(t, err)
		return e.run(t.Context(), "r1", rule.onEnter[0], ec)
	}

	t.Run("a transition moves the phase with source rule and its filled reason", func(t *testing.T) {
		e, id := setup(t, "m-1", "planning", nil)
		err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying",
		  "reason": "cleared by $message.by"}`, &ExecutionContext{EntityID: id, MessageData: map[string]any{"by": "tower"}})
		require.NoError(t, err)
		assert.Equal(t, "flying", e.lifecycle.participants[id].phase)
		require.Len(t, e.lifecycle.transitions, 1)
		assert.Equal(t, transitionCall{
			workflow: "mission", entityID: id, phase: "flying", source: lifecycle.TransitionSourceRule,
			note: "cleared by tower",
		}, e.lifecycle.transitions[0])
	})

	t.Run("set changes fields in the transition's one update", func(t *testing.T) {
		e, id := setup(t, "m-2", "planning", func(p *fakeParticipant) { p.Counter, p.UCounter = 5, 3 })
		err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying",
		  "set": {"owner": "$message.owner", "counter": {"op": "increment"}, "u_counter": {"op": "decrement"},
		          "pct": {"op": "set", "value": 0.75}}}`,
			&ExecutionContext{EntityID: id, MessageData: map[string]any{"owner": "alice"}})
		require.NoError(t, err)
		p := e.lifecycle.participants[id]
		assert.Equal(t, "flying", p.phase)
		assert.Equal(t, "alice", p.Owner, "a string value is filled")
		assert.Equal(t, 6, p.Counter)
		assert.Equal(t, uint32(2), p.UCounter)
		assert.InDelta(t, 0.75, p.Pct, 0)
		require.Len(t, e.lifecycle.transitions, 1)
		assert.True(t, e.lifecycle.transitions[0].hadMutator, "the fields go to TransitionWith, not a second call")
		assert.ElementsMatch(t, []string{"owner", "counter", "u_counter", "pct"}, e.lifecycle.asserts,
			"each key is checked first")
	})

	t.Run("a typed set value is filled", func(t *testing.T) {
		e, id := setup(t, "m-2b", "planning", nil)
		err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying",
		  "set": {"owner": {"op": "set", "value": "$message.owner"}}}`,
			&ExecutionContext{EntityID: id, MessageData: map[string]any{"owner": "bob"}})
		require.NoError(t, err)
		assert.Equal(t, "bob", e.lifecycle.participants[id].Owner)
	})

	t.Run("a decrement of an unsigned field stops at zero", func(t *testing.T) {
		e, id := setup(t, "m-3", "planning", nil)
		err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying",
		  "set": {"u_counter": {"op": "decrement"}}}`, &ExecutionContext{EntityID: id})
		require.NoError(t, err)
		assert.Equal(t, uint32(0), e.lifecycle.participants[id].UCounter)
	})

	// A number is assigned only when the field holds it: a fraction drops its
	// fractional part, and a value past the field's range stops the
	// transition with nothing applied.
	for _, tc := range []struct {
		name, set string
		counter   int
		uCounter  uint32
		big       uint64
	}{
		{"the largest uint32", `{"u_counter": 4294967295}`, 0, 4294967295, 0},
		{"the largest uint32 with an exponent", `{"u_counter": 4.294967295e9}`, 0, 4294967295, 0},
		{"the largest uint32 with a fraction, truncated", `{"u_counter": 4294967295.9}`, 0, 4294967295, 0},
		{"the largest uint64", `{"big": 18446744073709551615}`, 0, 0, 18446744073709551615},
		{"the largest uint64 with a decimal point", `{"big": 18446744073709551615.0}`, 0, 0, 18446744073709551615},
		{"an unsigned integer past 2^53, to the digit", `{"big": 9007199254740993}`, 0, 0, 9007199254740993},
		{"an unsigned integer past 2^53 with an exponent", `{"big": 9007199254740993e0}`, 0, 0, 9007199254740993},
		{"an unsigned integer past 2^53 with a decimal point", `{"big": 9007199254740993.0}`, 0, 0, 9007199254740993},
		{"the largest int, to the digit", `{"counter": 9223372036854775807}`, 9223372036854775807, 0, 0},
		{"the largest int with an exponent", `{"counter": 9.223372036854775807e18}`, 9223372036854775807, 0, 0},
		{"an integer past 2^53, to the digit", `{"counter": 9007199254740993}`, 9007199254740993, 0, 0},
		{"an integer past 2^53 with an exponent", `{"counter": 9007199254740993e0}`, 9007199254740993, 0, 0},
		{"an integer past 2^53 with a decimal point", `{"counter": 9007199254740993.0}`, 9007199254740993, 0, 0},
		{"a fraction, truncated", `{"counter": 2.7, "u_counter": {"op": "set", "value": 3.9}}`, 2, 3, 0},
		{"a negative fraction, truncated toward zero", `{"counter": -2.7}`, -2, 0, 0},
		{"the smallest int", `{"counter": -9223372036854775808}`, -9223372036854775808, 0, 0},
		{"the smallest int with a decimal point", `{"counter": -9223372036854775808.0}`, -9223372036854775808, 0, 0},
		{"the smallest int with an exponent", `{"counter": -9.223372036854775808e18}`, -9223372036854775808, 0, 0},
	} {
		t.Run("set assigns "+tc.name, func(t *testing.T) {
			e, id := setup(t, "m-n", "planning", nil)
			err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying",
			  "set": `+tc.set+`}`, &ExecutionContext{EntityID: id})
			require.NoError(t, err)
			p := e.lifecycle.participants[id]
			assert.Equal(t, tc.counter, p.Counter)
			assert.Equal(t, tc.uCounter, p.UCounter)
			assert.Equal(t, tc.big, p.Big)
			assert.Equal(t, "flying", p.phase)
		})
	}
	for _, tc := range []struct{ name, set, field string }{
		{"one past the largest uint32", `{"u_counter": 4294967296}`, "u_counter"},
		{"a typed value past the largest uint32", `{"u_counter": {"op": "set", "value": 4294967296}}`, "u_counter"},
		{"a negative number into an unsigned field", `{"u_counter": -1}`, "u_counter"},
		{"a negative fraction into an unsigned field", `{"u_counter": -0.5}`, "u_counter"},
		{"one past the largest int", `{"counter": 9223372036854775808}`, "counter"},
		{"one below the smallest int", `{"counter": -9223372036854775809}`, "counter"},
		{"a huge exponent into an int", `{"counter": 1e300}`, "counter"},
		{"one below the smallest int with a decimal point", `{"counter": -9223372036854775809.0}`, "counter"},
		{"one past the largest int with an exponent", `{"counter": 9.223372036854775808e18}`, "counter"},
		{"one past the largest uint32 with a decimal point", `{"u_counter": 4294967296.0}`, "u_counter"},
		{"one past the largest uint32 with an exponent", `{"u_counter": 4.294967296e9}`, "u_counter"},
		{"one past the largest uint64", `{"big": 18446744073709551616}`, "big"},
		{"one past the largest uint64 with a decimal point", `{"big": 18446744073709551616.0}`, "big"},
		{"one past the largest uint64 with an exponent", `{"big": 1.8446744073709551616e19}`, "big"},
		{"a negative number with an exponent into an unsigned field", `{"big": -1e0}`, "big"},
		{"one below the smallest int with an exponent", `{"counter": -9.223372036854775809e18}`, "counter"},
		{"one past the largest int with a decimal point", `{"counter": 9223372036854775808.0}`, "counter"},
	} {
		t.Run("set refuses "+tc.name, func(t *testing.T) {
			e, id := setup(t, "m-o", "planning", func(p *fakeParticipant) { p.Counter, p.UCounter = 5, 3 })
			err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying",
			  "set": `+tc.set+`}`, &ExecutionContext{EntityID: id})
			requireInvalidNaming(t, err, `"`+tc.field+`"`)
			assert.Equal(t, fakeParticipant{entityID: id, workflow: "mission", phase: "planning", Counter: 5, UCounter: 3},
				*e.lifecycle.participants[id], "nothing is applied")
		})
	}
	for _, tc := range []struct {
		name, set string
		adjust    func(*fakeParticipant)
		field     string
	}{
		{"an increment past the largest uint32", `{"u_counter": {"op": "increment"}}`,
			func(p *fakeParticipant) { p.UCounter = 4294967295 }, "u_counter"},
		{"an increment past the largest int", `{"counter": {"op": "increment"}}`,
			func(p *fakeParticipant) { p.Counter = 9223372036854775807 }, "counter"},
		{"a decrement past the smallest int", `{"counter": {"op": "decrement"}}`,
			func(p *fakeParticipant) { p.Counter = -9223372036854775808 }, "counter"},
	} {
		t.Run("set refuses "+tc.name, func(t *testing.T) {
			e, id := setup(t, "m-p", "planning", tc.adjust)
			want := *e.lifecycle.participants[id]
			err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying",
			  "set": `+tc.set+`}`, &ExecutionContext{EntityID: id})
			requireInvalidNaming(t, err, `"`+tc.field+`"`)
			assert.Equal(t, want, *e.lifecycle.participants[id], "nothing is applied")
		})
	}

	// A field rules may not write: the identity, the phase, and a field the
	// workflow does not let operators write. Each is refused before anything
	// moves.
	for _, field := range []string{"entity_id", "phase", "secret"} {
		t.Run("set refuses the field "+field, func(t *testing.T) {
			e, id := setup(t, "b1-"+field, "planning", nil)
			err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying",
			  "set": {"`+field+`": "x"}}`, &ExecutionContext{EntityID: id})
			require.Error(t, err)
			assert.True(t, errors.Is(err, lifecycle.ErrFieldNotOperatorWritable), "%v", err)
			assert.ErrorContains(t, err, `"`+field+`"`)
			assert.Empty(t, e.lifecycle.transitions, "no transition is asked for")
			assert.Equal(t, fakeParticipant{entityID: id, workflow: "mission", phase: "planning"},
				*e.lifecycle.participants[id], "the participant is unchanged")
		})
	}

	t.Run("a field the participant does not have stops the transition", func(t *testing.T) {
		e, id := setup(t, "m-4", "planning", nil)
		e.lifecycle.writable["mission"]["not_a_field"] = true
		err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying",
		  "set": {"owner": "alice", "not_a_field": "value"}}`, &ExecutionContext{EntityID: id})
		require.Error(t, err)
		assert.ErrorContains(t, err, `"not_a_field"`)
		assert.Equal(t, fakeParticipant{entityID: id, workflow: "mission", phase: "planning"},
			*e.lifecycle.participants[id], "nothing is applied")
	})

	t.Run("a value of the wrong type stops the transition", func(t *testing.T) {
		e, id := setup(t, "m-4b", "planning", nil)
		err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying",
		  "set": {"owner": 5}}`, &ExecutionContext{EntityID: id})
		require.Error(t, err)
		assert.ErrorContains(t, err, `"owner"`)
		assert.Equal(t, "planning", e.lifecycle.participants[id].phase)
	})

	t.Run("with no workflow the manager's lookup names it", func(t *testing.T) {
		e, id := setup(t, "m-5", "planning", nil)
		require.NoError(t, run(t, e, `{"type": "lifecycle_transition", "phase": "flying"}`, &ExecutionContext{EntityID: id}))
		require.Len(t, e.lifecycle.transitions, 1)
		assert.Equal(t, "mission", e.lifecycle.transitions[0].workflow)
	})

	t.Run("with lifecycle actions off the action is refused at load", func(t *testing.T) {
		off, err := NewHandlers(nil, HandlerConfig{})
		require.NoError(t, err)
		_, err = loadOneAction(t, off, `{"type": "lifecycle_transition", "phase": "flying"}`)
		requireInvalidNaming(t, err, `"r1"`, decodeSource, "on_enter[0]", "the rule processor has no lifecycle manager")
	})

	t.Run("an empty entity ID is refused", func(t *testing.T) {
		e, _ := setup(t, "m-x", "planning", nil)
		for _, body := range []string{
			`{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying"}`,
			`{"type": "lifecycle_complete", "workflow": "mission"}`,
			`{"type": "lifecycle_fail", "workflow": "mission", "reason": "lost"}`,
		} {
			requireInvalidNaming(t, run(t, e, body, &ExecutionContext{}), "entity")
		}
		assert.Zero(t, e.lifecycle.calls(), "the manager is not called")
	})

	t.Run("the phase is filled", func(t *testing.T) {
		e, id := setup(t, "m-6", "planning", nil)
		err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "$message.next_phase"}`,
			&ExecutionContext{EntityID: id, MessageData: map[string]any{"next_phase": "flying"}})
		require.NoError(t, err)
		assert.Equal(t, "flying", e.lifecycle.participants[id].phase)
	})

	t.Run("an empty phase is refused", func(t *testing.T) {
		e, id := setup(t, "m-7", "planning", nil)
		err := run(t, e, `{"type": "lifecycle_transition", "workflow": "mission", "phase": "$message.next_phase"}`,
			&ExecutionContext{EntityID: id, MessageData: map[string]any{"next_phase": ""}})
		requireInvalidNaming(t, err, "phase")
		assert.Zero(t, e.lifecycle.calls(), "the manager is not called")
	})

	t.Run("complete asks the manager to complete the entity", func(t *testing.T) {
		e, id := setup(t, "c-1", "landing", nil)
		require.NoError(t, run(t, e, `{"type": "lifecycle_complete", "workflow": "mission"}`, &ExecutionContext{EntityID: id}))
		assert.Equal(t, []lifecycleCall{{workflow: "mission", entityID: id}}, e.lifecycle.completes)
		assert.True(t, e.lifecycle.participants[id].terminal)
	})

	t.Run("fail asks the manager to fail the entity with its reason", func(t *testing.T) {
		e, id := setup(t, "f-1", "flying", nil)
		require.NoError(t, run(t, e, `{"type": "lifecycle_fail", "workflow": "mission", "reason": "battery critical"}`,
			&ExecutionContext{EntityID: id}))
		assert.Equal(t, []lifecycleCall{{workflow: "mission", entityID: id, reason: "battery critical"}}, e.lifecycle.fails)
	})

	t.Run("fail with no reason is refused", func(t *testing.T) {
		e, id := setup(t, "f-2", "flying", nil)
		err := run(t, e, `{"type": "lifecycle_fail", "workflow": "mission"}`, &ExecutionContext{EntityID: id})
		requireInvalidNaming(t, err, "reason")
		assert.Zero(t, e.lifecycle.calls(), "the manager is not called")
	})

	t.Run("the workflow is filled", func(t *testing.T) {
		e, id := setup(t, "s3-wf", "planning", nil)
		err := run(t, e, `{"type": "lifecycle_transition", "workflow": "$message.workflow_type", "phase": "flying"}`,
			&ExecutionContext{EntityID: id, MessageData: map[string]any{"workflow_type": "mission"}})
		require.NoError(t, err)
		require.Len(t, e.lifecycle.transitions, 1)
		assert.Equal(t, "mission", e.lifecycle.transitions[0].workflow)
	})

	t.Run("the fail reason is filled", func(t *testing.T) {
		e, id := setup(t, "f-3", "flying", nil)
		err := run(t, e, `{"type": "lifecycle_fail", "workflow": "mission", "reason": "denied by $message.by"}`,
			&ExecutionContext{EntityID: id, MessageData: map[string]any{"by": "operator-alice"}})
		require.NoError(t, err)
		require.Len(t, e.lifecycle.fails, 1)
		assert.Equal(t, "denied by operator-alice", e.lifecycle.fails[0].reason)
	})

	// Each template a lifecycle action reads, holding a token the context
	// cannot fill: the action fails naming the field and the token, and the
	// manager is not called, not even to find the workflow.
	unfilled := []struct {
		name, body, field string
	}{
		{"workflow", `{"type": "lifecycle_transition", "workflow": "$message.missing", "phase": "flying"}`, "workflow"},
		{"phase", `{"type": "lifecycle_transition", "phase": "$message.missing"}`, "phase"},
		{"transition reason", `{"type": "lifecycle_transition", "phase": "flying", "reason": "by $message.missing"}`,
			"reason"},
		{"set value", `{"type": "lifecycle_transition", "phase": "flying", "set": {"owner": "$message.missing"}}`,
			"set.owner"},
		{"typed set value", `{"type": "lifecycle_transition", "phase": "flying",
		  "set": {"owner": {"op": "set", "value": "$message.missing"}}}`, "set.owner.value"},
		{"complete workflow", `{"type": "lifecycle_complete", "workflow": "$message.missing"}`, "workflow"},
		{"fail reason", `{"type": "lifecycle_fail", "reason": "denied by $message.missing"}`, "reason"},
		{"fail workflow", `{"type": "lifecycle_fail", "workflow": "$message.missing", "reason": "lost"}`, "workflow"},
	}
	for _, tc := range unfilled {
		t.Run("an unfilled "+tc.name+" stops the action", func(t *testing.T) {
			e, id := setup(t, "s2", "planning", nil)
			err := run(t, e, tc.body, &ExecutionContext{EntityID: id})
			requireInvalidNaming(t, err, tc.field+" ", "$message.missing")
			assert.Zero(t, e.lifecycle.calls(), "the manager is not called")
			assert.Equal(t, "planning", e.lifecycle.participants[id].phase)
		})
	}

	t.Run("a manager's error keeps its meaning", func(t *testing.T) {
		e, id := setup(t, "c-2", "landing", nil)
		err := run(t, e, `{"type": "lifecycle_complete", "workflow": "other"}`, &ExecutionContext{EntityID: id})
		require.Error(t, err)
		assert.True(t, errors.Is(err, lifecycle.ErrEntityNotFound), "%v", err)
		assert.ErrorContains(t, err, `"r1"`)
	})
}
