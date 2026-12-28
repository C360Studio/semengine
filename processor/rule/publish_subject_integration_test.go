//go:build integration

package rule

import (
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
)

// Requirement: rule-actions/"Every publish refuses a reserved or empty
// subject". A message fills a publish action's subject with a bucket's own
// subject. The action fails and the bucket's key keeps the value and revision
// it had.
func TestPublishNeverWritesABucket(t *testing.T) {
	rig := newRig(t)
	bucket, err := rig.js.CreateOrUpdateKeyValue(t.Context(), jetstream.KeyValueConfig{Bucket: graph.BucketEntityStates})
	require.NoError(t, err)
	const key = "c360.platform1.robotics.mav1.drone.007"
	revision, err := bucket.Put(t.Context(), key, []byte("as stored"))
	require.NoError(t, err)

	rig.p = rig.build(t, testPackID, nil, map[string]any{"ports": map[string]any{
		"inputs": []any{streamPort("in", "rule.input.events", nil)},
	}}, `{"id": "forward", "type": "expression",
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
	  "on_enter": [{"type": "publish", "subject": "$message.topic", "max_iterations": 0}]}`)
	require.NoError(t, rig.p.Start(t.Context()))

	seq := rig.publish(t, "rule.input.events", wireMessage(t, message.NewGenericJSON(map[string]any{
		"level": 5, "topic": "$KV." + graph.BucketEntityStates + "." + key,
	})))
	// The action ran, and its publish was sent or refused, before the message
	// was acknowledged. The write below then goes out behind it, on the same
	// connection to the same bucket. In this setup, with nats-server 2.15.4 and
	// the refusal taken out, the read after it finds the rule's message; that
	// is an observation about this fixture, not an ordering NATS promises.
	rig.awaitAcked(t, "in", seq)
	_, err = bucket.Put(t.Context(), "after", nil)
	require.NoError(t, err)

	entry, err := bucket.Get(t.Context(), key)
	require.NoError(t, err)
	assert.Equal(t, "as stored", string(entry.Value()))
	assert.Equal(t, revision, entry.Revision())
	failures := testutil.ToFloat64(rig.p.executor.metrics.failures.WithLabelValues(testPackID, ActionTypePublish, "invalid"))
	assert.Equal(t, 1.0, failures, "the action ran and was refused, classified invalid")
}

// Requirement: rule-actions/"Every publish refuses a reserved or empty
// subject". While a deadline is pending, another rule's publish action has its
// subject filled with that timer's own. The action fails and the stream still
// holds the timer.
func TestPublishNeverReplacesADeadline(t *testing.T) {
	rig := newEntityRig(t)
	// The forwarding rule reads other entities than the deadline rule does.
	p := rig.start(t, deadlineEntityRule("linger", "1h"),
		`{"id": "forward", "type": "expression", "entity": {"pattern": "c360.platform1.robotics.mav2.drone.*"},
		  "conditions": [{"field": "`+conditionPredicate+`", "operator": "ne", "value": ""}],
		  "on_enter": [{"type": "publish", "subject": "$entity.triple.`+conditionPredicate+`", "max_iterations": 0}]}`)
	awaitSwept(t, p)
	id := drone("d1")
	rig.awaitIndexed(t, rig.put(t, id, 3))
	arm, _, err := deadlineSubjects(testPackID, "linger", id)
	require.NoError(t, err)
	stream := rig.deadlineStreamHandle(t)
	timer, err := stream.GetLastMsgForSubject(t.Context(), arm)
	require.NoError(t, err, "a timer is pending")

	// The write is complete once the action ran, and its publish was sent or
	// refused. The message below then goes out behind it, on the same
	// connection to the same stream. In this setup, with nats-server 2.15.4 and
	// the refusal taken out, the read after it finds the rule's message; that
	// is an observation about this fixture, not an ordering NATS promises.
	rig.awaitIndexed(t, rig.put(t, "c360.platform1.robotics.mav2.drone.d9", arm))
	_, err = rig.js.Publish(t.Context(), deadlineSubjectRoot+".probe", nil)
	require.NoError(t, err)

	held, err := stream.GetLastMsgForSubject(t.Context(), arm)
	require.NoError(t, err)
	assert.Equal(t, timer.Sequence, held.Sequence, "the timer was not replaced")
	assert.Equal(t, string(timer.Data), string(held.Data))
	failures := testutil.ToFloat64(p.executor.metrics.failures.WithLabelValues(testPackID, ActionTypePublish, "invalid"))
	assert.Equal(t, 1.0, failures, "the action ran and was refused, classified invalid")
}
