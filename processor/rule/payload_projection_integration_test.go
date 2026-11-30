//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
)

// Requirement: rule-matching/"A message rule reads the payload's declared
// fields", through a started processor. A typed payload's declared fields
// reach both the rule's conditions and the $message tokens of its action's
// subject and properties; its withheld content (result, prompt) reaches
// neither, and no token is left unfilled. A typed payload is unkeyed, so the
// published message names no entity and no record is stored. A payload of
// the same type whose role does not match publishes nothing.
func TestTypedPayloadFieldsReachActions(t *testing.T) {
	const (
		withheldResult = "model output that must never reach a rule action"
		withheldPrompt = "user prompt text that must never reach a rule action"
		dispatch       = "rule.dispatch.>"
	)
	rule := `{"id": "dispatch", "type": "expression", "logic": "and",
	  "conditions": [{"field": "$message.role", "operator": "eq", "value": "architect"},
	    {"field": "$message.outcome", "operator": "eq", "value": "success"}],
	  "on_enter": [{"type": "publish", "subject": "rule.dispatch.$message.task_id",
	    "properties": {"upstream_loop": "$message.loop_id", "model": "$message.model",
	      "iterations": "$message.iterations"}}]}`
	rig := newRig(t)
	rig.p = rig.build(t, testPackID, []map[string]any{streamPort("in", "rule.input.loops", nil)}, nil, rule)
	received := make(chan *nats.Msg, 4)
	sub, err := rig.client.Subscribe(t.Context(), dispatch, func(_ context.Context, msg *nats.Msg) { received <- msg })
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	// The subscription and the processor's publishes travel on one
	// connection, so the server registers the subscription first.
	require.NoError(t, rig.p.Start(t.Context()))

	report := func(role, loop, task string, iterations int) []byte {
		return wireMessage(t, &loopReportPayload{LoopID: loop, TaskID: task, Role: role, Outcome: "success",
			Model: "model-under-test", Iterations: iterations, Result: withheldResult, Prompt: withheldPrompt})
	}
	// The editor's report is acknowledged before the architect's is sent,
	// and each publish an evaluation makes precedes its message's
	// acknowledgement on the processor's one connection; a marker published
	// after the second acknowledgement therefore follows every message the
	// two evaluations sent.
	rig.awaitAcked(t, "in", rig.publish(t, "rule.input.loops", report("editor", "loop-editor-9", "task-neg", 5)))
	rig.awaitAcked(t, "in", rig.publish(t, "rule.input.loops", report("architect", "loop-architect-7", "task-42", 3)))
	require.NoError(t, rig.client.Publish(t.Context(), "rule.dispatch.marker", []byte("marker")))

	// go test -timeout is the deadline for each message to arrive.
	first := <-received
	require.Equal(t, "rule.dispatch.task-42", first.Subject,
		"the architect's report fired, with $message.task_id filled from its declared field")
	var body struct {
		EntityID   string         `json:"entity_id"`
		Source     string         `json:"source"`
		Properties map[string]any `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(first.Data, &body))
	assert.Equal(t, graph.SourceRule, body.Source)
	assert.Empty(t, body.EntityID, "a typed payload is unkeyed")
	assert.Equal(t, map[string]any{"upstream_loop": "loop-architect-7", "model": "model-under-test", "iterations": "3"},
		body.Properties)
	whole := first.Subject + " " + string(first.Data)
	assert.NotContains(t, whole, withheldResult)
	assert.NotContains(t, whole, withheldPrompt)
	assert.NotContains(t, whole, "$message.", "no token is left unfilled")

	assert.Equal(t, "marker", string((<-received).Data), "the editor's report published nothing")
	assert.Empty(t, ruleStateKeys(t, rig.p), "an unkeyed message stores no record")
	assert.Empty(t, rig.log.declared(t))
}
