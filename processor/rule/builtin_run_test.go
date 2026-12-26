package rule

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/semantictest"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
)

// envelopeOf decodes a publish action's message into its top-level keys, as
// written.
func envelopeOf(t *testing.T, data []byte) map[string]json.RawMessage {
	t.Helper()
	var envelope map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &envelope))
	return envelope
}

func rawString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	require.NoError(t, json.Unmarshal(raw, &s))
	return s
}

// Requirement: rule-actions/"A publish action sends the rule envelope" and
// "Every publish refuses a reserved or empty subject".
func TestPublishAction(t *testing.T) {
	entity := droneID(t)
	run := func(t *testing.T, body string, messageData map[string]any) (testExecutor, error) {
		t.Helper()
		executor := newTestExecutor(t, writingHandlers(t, nil))
		err := executor.run(t.Context(), "r1", loadedTestAction(t, "r1", body),
			&ExecutionContext{EntityID: entity, MessageData: messageData})
		return executor, err
	}

	t.Run("the envelope's keys and values", func(t *testing.T) {
		before := time.Now()
		executor, err := run(t, `{"type": "publish", "subject": "alerts.$message.zone",
		  "properties": {"level": "$message.level", "n": 3, "big": 12345678901234567890, "none": null,
		                 "nested": {"k": "$message.level"}, "list": ["$message.level"]}}`,
			map[string]any{"zone": "z1", "level": float64(2)})
		require.NoError(t, err)
		after := time.Now()

		sent := executor.publisher.messages()
		require.Len(t, sent, 1)
		assert.Equal(t, "alerts.z1", sent[0].subject)
		envelope := envelopeOf(t, sent[0].data)
		keys := make([]string, 0, len(envelope))
		for key := range envelope {
			keys = append(keys, key)
		}
		assert.ElementsMatch(t, []string{"entity_id", "subject", "timestamp", "source", "properties"}, keys,
			"exactly these keys; no related_id")
		assert.Equal(t, entity, rawString(t, envelope["entity_id"]))
		assert.Equal(t, "alerts.z1", rawString(t, envelope["subject"]))
		assert.Equal(t, "rule_engine", rawString(t, envelope["source"]))

		stamp := rawString(t, envelope["timestamp"])
		assert.True(t, strings.HasSuffix(stamp, "Z"), "UTC: %s", stamp)
		at, err := time.Parse(time.RFC3339Nano, stamp)
		require.NoError(t, err)
		assert.False(t, at.Before(before) || at.After(after), "%s is the publish time", stamp)

		// A top-level string is filled as text; every other value is as
		// written, a nested template and a number past float64's precision
		// included.
		assert.JSONEq(t, `{"level": "2", "n": 3, "big": 12345678901234567890, "none": null,
		  "nested": {"k": "$message.level"}, "list": ["$message.level"]}`, string(envelope["properties"]))
		assert.Contains(t, string(envelope["properties"]), "12345678901234567890")
	})

	t.Run("properties are null when the action has none", func(t *testing.T) {
		executor, err := run(t, `{"type": "publish", "subject": "alerts.raised"}`, nil)
		require.NoError(t, err)
		sent := executor.publisher.messages()
		require.Len(t, sent, 1)
		assert.Equal(t, "null", string(envelopeOf(t, sent[0].data)["properties"]))
	})

	t.Run("semboids' food-attract envelope", func(t *testing.T) {
		path := filepath.Join("testdata", "semboids-zone-steering", "food.json")
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var elements []json.RawMessage
		require.NoError(t, json.Unmarshal(data, &elements))
		h := writingHandlers(t, nil)
		var attract *Rule
		for _, element := range elements {
			def, err := DecodeDefinition(element, path)
			require.NoError(t, err)
			if def.ID == "food-attract" {
				attract, err = Load(def, path, h)
				require.NoError(t, err)
			}
		}
		require.NotNil(t, attract)
		require.Len(t, attract.onEnter, 1)

		executor := newTestExecutor(t, h)
		// The message as decoded from JSON: its number is a float64.
		require.NoError(t, executor.run(t.Context(), "food-attract", attract.onEnter[0], &ExecutionContext{
			EntityID: entity,
			MessageData: map[string]any{
				"boid_id": float64(7), "zone_id": "food-1", "zone_type": "food", "event": "entered",
			},
		}))
		sent := executor.publisher.messages()
		require.Len(t, sent, 1)
		assert.Equal(t, "boids.steering", sent[0].subject)
		envelope := envelopeOf(t, sent[0].data)
		assert.JSONEq(t, `{"boid_id": "7", "zone_id": "food-1", "kind": "attract", "ttl_ticks": 90}`,
			string(envelope["properties"]))
		assert.Equal(t, "rule_engine", rawString(t, envelope["source"]))
	})

	// A rule answering a refused tool call builds the reply's subject and its
	// properties from the message that fired it.
	t.Run("the subject and string properties are filled from the message", func(t *testing.T) {
		executor, err := run(t, `{"type": "publish", "subject": "agent.toolcall.rejected.$message.execution_id",
		  "properties": {"decision": "rejected", "request_id": "$message.request_id", "call_id": "$message.call_id",
		                 "loop_id": "$message.loop_id", "tool_name": "$message.tool_name",
		                 "reason": "writes outside worktree blocked", "priority": 3, "sticky": true}}`,
			map[string]any{
				"loop_id": "loop-abc", "request_id": "request-001", "execution_id": "tool-exec-001",
				"call_id": "call-001", "tool_name": "bash",
			})
		require.NoError(t, err)
		sent := executor.publisher.messages()
		require.Len(t, sent, 1)
		assert.Equal(t, "agent.toolcall.rejected.tool-exec-001", sent[0].subject)
		assert.JSONEq(t, `{"decision": "rejected", "request_id": "request-001", "call_id": "call-001",
		  "loop_id": "loop-abc", "tool_name": "bash", "reason": "writes outside worktree blocked",
		  "priority": 3, "sticky": true}`, string(envelopeOf(t, sent[0].data)["properties"]))
	})

	t.Run("a subject naming the firing entity", func(t *testing.T) {
		executor, err := run(t, `{"type": "publish", "subject": "events.$entity.id"}`, nil)
		require.NoError(t, err)
		sent := executor.publisher.messages()
		require.Len(t, sent, 1)
		assert.Equal(t, "events."+entity, sent[0].subject)
	})

	t.Run("an action with no subject is refused", func(t *testing.T) {
		executor, err := run(t, `{"type": "publish", "properties": {"level": 1}}`, nil)
		requireInvalidNaming(t, err, "subject")
		assert.Empty(t, executor.publisher.messages(), "nothing is published")
	})

	t.Run("a publisher's failure returns, naming the subject", func(t *testing.T) {
		executor := newTestExecutor(t, writingHandlers(t, nil))
		failure := errors.New("nats: connection closed")
		executor.publisher.fail = failure
		err := executor.run(t.Context(), "r1", loadedTestAction(t, "r1", `{"type": "publish", "subject": "alerts.raised"}`),
			&ExecutionContext{EntityID: entity})
		require.ErrorIs(t, err, failure)
		assert.ErrorContains(t, err, `"alerts.raised"`)
		assert.ErrorContains(t, err, `"r1"`)
	})

	for _, tc := range []struct{ template, value, filled, cause string }{
		{"$message.value", "user.response.x", "user.response.x", "user.response.>"},
		{"$message.value", "$KV.ENTITY_STATES.x", "$KV.ENTITY_STATES.x", "update_kv"},
		{"graph.$message.value", "mutation.entity.delete", "graph.mutation.entity.delete", "graph.mutation.>"},
		{"$message.value", "rule-deadline.p.arm.r.e", "rule-deadline.p.arm.r.e", "rule-deadline.>"},
		{"alerts.$message.value", "", "alerts.", "empty part"},
	} {
		t.Run("a subject filled to "+tc.filled+" is refused", func(t *testing.T) {
			executor, err := run(t, `{"type": "publish", "subject": "`+tc.template+`"}`, map[string]any{"value": tc.value})
			requireInvalidNaming(t, err, tc.filled, tc.cause)
			assert.Empty(t, executor.publisher.messages(), "nothing is published")
		})
	}
}

// captureLogs points the process logger at a buffer, every level included, for
// the rest of the test. The logger is process-wide, so no test that calls this
// runs in parallel.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// Requirement: rule-actions/"An unfilled name stops the action".
func TestUnfilledNameStopsAction(t *testing.T) {
	declareTestPredicates()
	logs := captureLogs(t)
	entity := droneID(t)

	cases := []struct {
		name, body, field, token string
	}{
		{"a triple subject", `{"type": "add_triple", "subject": "$message.target",
		  "predicate": "` + declaredPredicate + `", "object": "on"}`, "subject", "$message.target"},
		{"a triple object", `{"type": "add_triple", "predicate": "` + declaredPredicate + `",
		  "object": "$entity.triple.coordinator.decision.reason"}`, "object", "$entity.triple.coordinator.decision.reason"},
		{"an update's object", `{"type": "update_triple", "predicate": "` + declaredPredicate + `",
		  "object": "set by $message.who"}`, "object", "$message.who"},
		{"an update's subject", `{"type": "update_triple", "subject": "$entity.triple.agent.loop.parent",
		  "predicate": "` + declaredPredicate + `", "object": "on"}`, "subject", "$entity.triple.agent.loop.parent"},
		{"a remove's subject", `{"type": "remove_triple", "subject": "$entity.triple.agent.run.entity-id",
		  "predicate": "` + declaredPredicate + `"}`, "subject", "$entity.triple.agent.run.entity-id"},
		{"a publish subject", `{"type": "publish", "subject": "alerts.$message.zone"}`, "subject", "$message.zone"},
		{"a publish property", `{"type": "publish", "subject": "boids.steering",
		  "properties": {"kind": "attract", "boid_id": "$message.boid_id"}}`, "properties.boid_id", "$message.boid_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			executor := newTestExecutor(t, writingHandlers(t, nil))
			// The entity holds no triple, and the message no field, that a
			// token names.
			err := executor.run(t.Context(), "r1", loadedTestAction(t, "r1", tc.body), &ExecutionContext{
				EntityID: entity, Entity: entityWith(entity), MessageData: map[string]any{"other": "x"},
			})
			requireInvalidNaming(t, err, tc.field, tc.token)
			assert.Empty(t, executor.triples.writes(), "nothing is written")
			assert.Empty(t, executor.publisher.messages(), "nothing is published")
			assert.Empty(t, logs.String(), "nothing is logged")
		})
	}
}

// typedObjectCases are a source triple's object in every primitive type a
// triple holds.
func typedObjectCases() []struct {
	name   string
	object any
} {
	return []struct {
		name   string
		object any
	}{
		{"a float64", float64(0.8327193260192871)},
		{"a float64 at a power-of-ten boundary", float64(9.9)},
		{"an int", int(42)},
		{"true", true},
		{"false", false},
		{"an entity-ID string", "c360.platform.robotics.mav1.drone.001"},
		{"a short string", "active"},
	}
}

// Requirement: rule-actions/"A triple action targets the firing entity unless
// it names one", and rule-substitution/"One token keeps its type" for a
// triple's object.
func TestTripleActionFields(t *testing.T) {
	declareTestPredicates()
	firing := droneID(t)
	other := semantictest.EntityID(t, "c360", "platform1", "agentic", "loop", "run", "r7")
	runPredicate := semantictest.Predicate(t, "agent", "run", "entity-id")

	run := func(t *testing.T, body string, ec *ExecutionContext) ([]tripleCall, error) {
		t.Helper()
		executor := newTestExecutor(t, writingHandlers(t, nil))
		err := executor.run(t.Context(), "r1", loadedTestAction(t, "r1", body), ec)
		return executor.triples.writes(), err
	}

	types := []struct{ actionType, verb, object string }{
		{"add_triple", "add", `, "object": "on"`},
		{"remove_triple", "remove", ""},
		{"update_triple", "replace", `, "object": "on"`},
	}
	for _, tt := range types {
		subjects := []struct {
			name, subject, want string
		}{
			{"no subject writes to the firing entity", "", firing},
			{"an empty subject writes to the firing entity", `"subject": "", `, firing},
			{"a filled subject writes to the entity it names", `"subject": "$entity.triple.` + runPredicate + `", `, other},
			{"a literal subject writes to the entity it names", `"subject": "` + other + `", `, other},
		}
		for _, sc := range subjects {
			t.Run(tt.actionType+"/"+sc.name, func(t *testing.T) {
				body := `{"type": "` + tt.actionType + `", ` + sc.subject + `"predicate": "` + declaredPredicate + `"` + tt.object + `}`
				calls, err := run(t, body, &ExecutionContext{
					EntityID: firing, Entity: entityWith(firing, message.Triple{Predicate: runPredicate, Object: other}),
				})
				require.NoError(t, err)
				require.Len(t, calls, 1)
				assert.Equal(t, tt.verb, calls[0].verb)
				assert.Equal(t, sc.want, calls[0].subject)
				assert.Equal(t, declaredPredicate, calls[0].predicate, "the predicate as written")
				assert.Equal(t, "r1", calls[0].ruleID)
			})
		}

		t.Run(tt.actionType+"/no subject and no firing entity is refused", func(t *testing.T) {
			calls, err := run(t, `{"type": "`+tt.actionType+`", "predicate": "`+declaredPredicate+`"`+tt.object+`}`,
				&ExecutionContext{})
			requireInvalidNaming(t, err, "subject")
			assert.Empty(t, calls)
		})

		t.Run(tt.actionType+"/a writer's failure returns, keeping its class", func(t *testing.T) {
			executor := newTestExecutor(t, writingHandlers(t, nil))
			failure := errs.Classified(errs.ErrorTransient, errors.New("graph-ingest unavailable"))
			executor.triples.fail = failure
			err := executor.run(t.Context(), "r1",
				loadedTestAction(t, "r1", `{"type": "`+tt.actionType+`", "predicate": "`+declaredPredicate+`"`+tt.object+`}`),
				&ExecutionContext{EntityID: firing})
			require.ErrorIs(t, err, failure)
			assert.True(t, errs.IsTransient(err), "still transient: %v", err)
			assert.ErrorContains(t, err, tt.actionType)
		})

		// A subject that fills to nothing is no entity: the writer refuses it
		// before sending anything, rather than writing to the firing entity.
		t.Run(tt.actionType+"/a subject that fills to nothing is refused before sending", func(t *testing.T) {
			requester := &standInRequester{}
			executor, err := newActionExecutor(writingHandlers(t, nil), executorDeps{
				publisher: &standInPublisher{}, kv: &standInKV{}, triples: newStandInWriter(t, requester),
			})
			require.NoError(t, err)
			err = executor.run(t.Context(), "r1",
				loadedTestAction(t, "r1", `{"type": "`+tt.actionType+`", "subject": "$message.target", "predicate": "`+
					declaredPredicate+`"`+tt.object+`}`),
				&ExecutionContext{EntityID: firing, MessageData: map[string]any{"target": ""}})
			require.Error(t, err)
			assert.True(t, errs.IsInvalid(err), "classified invalid: %v", err)
			assert.Zero(t, requester.requests(), "nothing is sent")
		})
	}

	// A whole-token object keeps the source value's type, for add and update.
	sourcePredicate := semantictest.Predicate(t, "test", "source", "value")
	for _, actionType := range []string{"add_triple", "update_triple"} {
		for _, tc := range typedObjectCases() {
			t.Run(actionType+"/a whole-token object keeps "+tc.name, func(t *testing.T) {
				calls, err := run(t, `{"type": "`+actionType+`", "predicate": "`+declaredPredicate+`",
				  "object": "$entity.triple.`+sourcePredicate+`"}`, &ExecutionContext{
					EntityID: firing, Entity: entityWith(firing, message.Triple{Predicate: sourcePredicate, Object: tc.object}),
				})
				require.NoError(t, err)
				require.Len(t, calls, 1)
				// Value equality alone would pass two values of different types
				// that print the same; the type is the check.
				assert.Equal(t, tc.object, calls[0].object)
				assert.Equal(t, reflect.TypeOf(tc.object), reflect.TypeOf(calls[0].object))
			})
		}
	}

	// A hyphen belongs to a predicate's name, so the text after the token
	// starts with a slash.
	t.Run("a template around a token is filled as text", func(t *testing.T) {
		calls, err := run(t, `{"type": "add_triple", "predicate": "`+declaredPredicate+`",
		  "object": "value-is-$entity.triple.`+sourcePredicate+`/end"}`, &ExecutionContext{
			EntityID: firing, Entity: entityWith(firing, message.Triple{Predicate: sourcePredicate, Object: float64(0.5)}),
		})
		require.NoError(t, err)
		require.Len(t, calls, 1)
		assert.Equal(t, "value-is-0.5/end", calls[0].object)
	})

	t.Run("a literal object stays a string", func(t *testing.T) {
		calls, err := run(t, `{"type": "add_triple", "predicate": "`+declaredPredicate+`", "object": "escalated"}`,
			&ExecutionContext{EntityID: firing})
		require.NoError(t, err)
		require.Len(t, calls, 1)
		assert.Equal(t, "escalated", calls[0].object)
	})

	t.Run("the first triple of a predicate wins by value and type", func(t *testing.T) {
		ambiguous := semantictest.Predicate(t, "test", "fixture", "ambiguous")
		calls, err := run(t, `{"type": "add_triple", "predicate": "`+declaredPredicate+`",
		  "object": "$entity.triple.`+ambiguous+`"}`, &ExecutionContext{
			EntityID: firing, Entity: &gtypes.EntityState{ID: firing, Triples: []message.Triple{
				{Subject: firing, Predicate: ambiguous, Object: float64(1.5)},
				{Subject: firing, Predicate: ambiguous, Object: "second-stamp"},
			}},
		})
		require.NoError(t, err)
		require.Len(t, calls, 1)
		assert.Equal(t, float64(1.5), calls[0].object)
	})
}
