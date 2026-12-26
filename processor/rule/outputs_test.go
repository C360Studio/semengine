package rule

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Requirement: rule-actions/"Every publish refuses a reserved or empty subject".
func TestOutputsPublish(t *testing.T) {
	refused := []struct{ subject, cause string }{
		{"user.response.x", "user.response.>"},
		{"user.response.a.b", "user.response.>"},
		{"$KV.B.k", "update_kv"},
		{"$O.B.M.x", "update_kv"},
		{"$JS.d.API.$KV.B.k", "update_kv"},
		{"$message.topic", "update_kv"}, // sent as it is: the outputs fill no template
		{"graph.mutation.entity.delete", "graph.mutation.>"},
		{"rule-deadline.p.arm.r.e", "rule-deadline.>"},
		{"rule-deadline.p.due.r.e", "rule-deadline.>"},
		{"a..b", "empty part"},
		{"a.", "empty part"},
		{".a", "empty part"},
	}
	for _, tc := range refused {
		subject := tc.subject
		t.Run("refuses "+subject, func(t *testing.T) {
			product := &recordingHandler{publish: subject}
			executor := newTestExecutor(t, writingHandlers(t, map[string]ActionHandler{"test_family": product}))
			err := executor.run(t.Context(), "r1", loadedTestAction(t, "r1", `{"type": "test_family"}`),
				&ExecutionContext{EntityID: droneID(t)})
			requireInvalidNaming(t, err, subject, tc.cause)
			assert.Empty(t, executor.publisher.messages(), "the publisher is not called")
		})
	}

	// Subjects next to a refused one are a product's to publish to.
	for _, subject := range []string{
		"user.response", "user.responses.x", "users.response.x",
		"KV.x", "a.$KV.b", "graph.mutation", "graph.mutations.x", "_INBOX.x", "a.*.b", "a.>",
		"rule-deadline", "rule-deadlines.x", "a.rule-deadline.x",
		"flows.x", "health.x", "metrics.x", "logs.x", "governance.verdict.x",
	} {
		t.Run("publishes "+subject, func(t *testing.T) {
			product := &recordingHandler{publish: subject}
			executor := newTestExecutor(t, writingHandlers(t, map[string]ActionHandler{"test_family": product}))
			require.NoError(t, executor.run(t.Context(), "r1", loadedTestAction(t, "r1", `{"type": "test_family"}`),
				&ExecutionContext{EntityID: droneID(t)}))
			sent := executor.publisher.messages()
			require.Len(t, sent, 1)
			assert.Equal(t, subject, sent[0].subject)
		})
	}
}

// tripleAddingHandler is a product's handler that adds one triple through its
// outputs and returns what the add returned.
type tripleAddingHandler struct{ addErr error }

func (*tripleAddingHandler) Check(Action) error { return nil }

func (h *tripleAddingHandler) Run(ctx context.Context, _ Action, ec *ExecutionContext, out Outputs) error {
	h.addErr = out.AddTriple(ctx, ec.EntityID, declaredPredicate, "on")
	return h.addErr
}

// Requirement: rule-actions/"A product's triple add fails when triple writes
// are off".
func TestOutputsAddTripleWritesOff(t *testing.T) {
	declareTestPredicates()
	product := &tripleAddingHandler{}
	h, err := NewHandlers(map[string]ActionHandler{"test_family": product}, HandlerConfig{})
	require.NoError(t, err)
	// With triple writes off the executor holds no writer at all, so nothing
	// can be sent; the publisher stays untouched too.
	executor := newTestExecutor(t, h)
	require.Nil(t, executor.triples)

	err = executor.run(t.Context(), "r1", loadedTestAction(t, "r1", `{"type": "test_family"}`),
		&ExecutionContext{EntityID: droneID(t)})
	requireInvalidNaming(t, product.addErr, "the rule processor writes no triples")
	assert.ErrorIs(t, err, product.addErr, "the handler decided to return it")
	assert.Empty(t, executor.publisher.messages())
}

// Load refuses a triple action with triple writes off, so a built-in reaches
// its run with them off only when it is run without loading; it still sends
// nothing.
func TestBuiltinTripleRunWritesOff(t *testing.T) {
	declareTestPredicates()
	h, err := NewHandlers(nil, HandlerConfig{})
	require.NoError(t, err)
	for _, body := range []string{
		`{"type": "add_triple", "predicate": "` + declaredPredicate + `", "object": "on"}`,
		`{"type": "remove_triple", "predicate": "` + declaredPredicate + `"}`,
		`{"type": "update_triple", "predicate": "` + declaredPredicate + `", "object": "on"}`,
	} {
		a := loadedTestAction(t, "r1", body)
		t.Run(a.Type, func(t *testing.T) {
			executor := newTestExecutor(t, h)
			err := executor.run(t.Context(), "r1", a, &ExecutionContext{EntityID: droneID(t)})
			requireInvalidNaming(t, err, "the rule processor writes no triples")
			assert.Empty(t, executor.publisher.messages())
		})
	}
}
