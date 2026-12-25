//go:build integration

package rule

import (
	"context"
	"fmt"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
)

// Requirement: rule-processor/"A failed stream publish leaves the input's
// outcome to its rules". A jetstream output port declares agent.task.*, and
// its stream does not exist, so a rule's publish to agent.task.coordinator
// fails, classified transient, and counts as an attempted action. When the
// rest of the evaluation completes the message is acknowledged and not
// delivered again; when the rule's save then meets a record another writer
// changed, the message is terminated and reason="conflict" is counted.
func TestStreamPublishFailureSettlement(t *testing.T) {
	const entityInput = "rule.input.events"
	ports := map[string]any{
		"inputs": []any{streamPort("in", entityInput, map[string]any{"max_deliver": 3})},
		"outputs": []any{map[string]any{"name": "tasks", "config": map[string]any{
			"kind": "jetstream", "stream_name": "AGENT_TASKS", "subjects": []string{"agent.task.*"}}}},
	}
	// publishing is a message rule whose on_enter runs script(before), then
	// publishes to agent.task.coordinator.
	publishing := func(before string) string {
		return fmt.Sprintf(`{"id": "dispatch", "type": "expression",
		  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
		  "on_enter": [{"type": %q, "id": %q, "label": %q, "max_iterations": 0},
		    {"type": "publish", "id": "task", "subject": "agent.task.coordinator", "max_iterations": 0}]}`,
			scriptType, before, before)
	}
	publishFailures := func(p *Processor) float64 {
		p.mu.Lock()
		defer p.mu.Unlock()
		return testutil.ToFloat64(p.executor.metrics.failures.WithLabelValues(testPackID, ActionTypePublish, "transient"))
	}

	t.Run("the rest completes", func(t *testing.T) {
		rig := newRig(t)
		rig.p = rig.build(t, testPackID, nil, map[string]any{"ports": ports}, publishing("first"))
		require.NoError(t, rig.p.Start(t.Context()))
		entity := droneID(t)

		seq := rig.publish(t, entityInput, wireMessage(t, levelFor(entity, 5)))
		info := rig.awaitAcked(t, "in", seq)
		assert.Equal(t, uint64(1), info.Delivered.Consumer, "delivered once, never again")
		assert.Zero(t, info.NumRedelivered)
		// The acknowledgement follows the evaluation and its counts.
		assert.Equal(t, 1.0, publishFailures(rig.p), "the stream publish failed, classified transient")
		assert.Zero(t, declaredTotal(rig.p))
		assert.Empty(t, rig.log.declared(t))
		assert.Equal(t, []actionRun{{"first", entity}}, rig.script.recorded())
		record, err := rig.p.states.Get(t.Context(), "dispatch", entity)
		require.NoError(t, err)
		assert.True(t, record.IsMatching, "the failed publish was an attempted action, and the record was saved")
	})

	t.Run("the save then conflicts", func(t *testing.T) {
		rig := newRig(t)
		rig.p = rig.build(t, testPackID, nil, map[string]any{"ports": ports}, publishing("conflict"))
		require.NoError(t, rig.p.Start(t.Context()))
		entity := droneID(t)
		bucket, err := rig.js.KeyValue(t.Context(), graph.BucketRuleState)
		require.NoError(t, err)
		other := NewStateTracker(rig.client.NewKVStore(bucket), testPackID)
		rig.script.on("conflict", func(ctx context.Context) error {
			// Another writer saves the record before the publish.
			return other.save(ctx, MatchState{RuleID: "dispatch", EntityKey: entity}, 0)
		})
		advisories := rig.terminations(t, "in")
		seq := rig.publish(t, entityInput, wireMessage(t, levelFor(entity, 5)))

		awaitFailures(t, rig.p, reasonConflict, 1)
		requireOneError(t, rig.log, reasonConflict, "dispatch", entity)
		rig.requireTerminated(t, advisories, "in", seq)
		assert.Equal(t, 1.0, publishFailures(rig.p), "the stream publish failed, classified transient")
		assert.Equal(t, []actionRun{{"conflict", entity}}, rig.script.recorded())
	})
}
