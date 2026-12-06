//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
)

// eventsOutput is the rule_events output port as a nats port on subject.
func eventsOutput(subject string) map[string]any {
	return map[string]any{"name": "rule_events", "config": map[string]any{"kind": "nats", "subject": subject}}
}

// subscribeEvents subscribes to subject on client, whose cleanup ends the
// subscription, and returns what it receives.
func subscribeEvents(t *testing.T, client *natsclient.Client, subject string) <-chan *nats.Msg {
	t.Helper()
	received := make(chan *nats.Msg, 16)
	sub, err := client.Subscribe(t.Context(), subject, func(_ context.Context, msg *nats.Msg) { received <- msg })
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	return received
}

// countRuleEvents counts, by rule, the notifications received on subject so far.
// The processor publishes on client, the rig's connection, so a marker
// published on it after a message was settled arrives after that message's
// notifications; the count stops at it.
func countRuleEvents(t *testing.T, client *natsclient.Client, subject string, received <-chan *nats.Msg) map[string]int {
	t.Helper()
	require.NoError(t, client.Publish(t.Context(), subject, []byte("marker")))
	counts := map[string]int{}
	for {
		// go test -timeout is the deadline for the marker to arrive.
		msg := <-received
		if string(msg.Data) == "marker" {
			return counts
		}
		var fields map[string]any
		require.NoError(t, json.Unmarshal(msg.Data, &fields), "a notification, not %q", msg.Data)
		rule, _ := fields["rule_id"].(string)
		counts[rule]++
	}
}

// Requirement: rule-processor/"A firing notifies the rule-events port". With a
// rule_events output, each evaluation that attempted an action sends one JSON
// object with exactly the keys rule_id, pack_id, entity_id (the key, empty for
// an unkeyed message), event_type and timestamp, counted as
// event_type="rule_event"; an evaluation that fires nothing sends nothing. A
// send that fails is logged and counted, and the message is still settled by
// its rules.
func TestRuleEventNotification(t *testing.T) {
	const events = "rule.events.out"
	in := streamPort("in", "rule.input.events", nil)

	t.Run("each firing notifies", func(t *testing.T) {
		rig := newRig(t)
		rig.metrics = metric.NewMetricsRegistry()
		rig.p = rig.build(t, testPackID, nil, map[string]any{"ports": map[string]any{
			"inputs": []any{in}, "outputs": []any{eventsOutput(events)},
		}}, scriptRule("acted", "acted", ""))
		received := make(chan *nats.Msg, 8)
		sub, err := rig.client.Subscribe(t.Context(), events, func(_ context.Context, msg *nats.Msg) { received <- msg })
		require.NoError(t, err)
		t.Cleanup(func() { _ = sub.Unsubscribe() })
		// The subscription and the processor's publishes travel on one
		// connection, so the server registers the subscription first.
		require.NoError(t, rig.p.Start(t.Context()))
		entity := droneID(t)
		before := time.Now()

		// A message that matches no rule, then a keyed and an unkeyed one
		// that each fire the rule.
		rig.publish(t, "rule.input.events", wireMessage(t, levelFor(entity, 1)))
		rig.publish(t, "rule.input.events", wireMessage(t, levelFor(entity, 5)))
		last := rig.publish(t, "rule.input.events", wireMessage(t, message.NewGenericJSON(map[string]any{"level": 5})))
		rig.awaitAcked(t, "in", last)
		// Each notification is sent before its message's acknowledgement,
		// and the marker after the last, all on the processor's one
		// connection, so the subscriber receives every notification before
		// the marker.
		require.NoError(t, rig.client.Publish(t.Context(), events, []byte("marker")))

		// The two messages have different keys, so their lanes run side by
		// side and their notifications arrive in either order.
		keys := map[string]int{}
		for range 2 {
			// go test -timeout is the deadline for each message to arrive.
			msg := <-received
			var fields map[string]any
			require.NoError(t, json.Unmarshal(msg.Data, &fields), "a notification, not %q", msg.Data)
			stamp, ok := fields["timestamp"].(string)
			require.True(t, ok, "timestamp is a string: %v", fields)
			at, err := time.Parse(time.RFC3339Nano, stamp)
			require.NoError(t, err)
			assert.False(t, at.Before(before.Truncate(time.Second)), "timestamp %s is the firing's", stamp)
			key, _ := fields["entity_id"].(string)
			keys[key]++
			delete(fields, "timestamp")
			assert.Equal(t, map[string]any{
				"rule_id": "acted", "pack_id": testPackID, "entity_id": key, "event_type": "triggered",
			}, fields)
		}
		assert.Equal(t, map[string]int{entity: 1, "": 1}, keys, "the keyed message's entity, and empty for the unkeyed one")
		assert.Equal(t, "marker", string((<-received).Data), "one notification per firing, none for no firing")
		// The acknowledgements follow each notification's send and count.
		assert.Equal(t, map[string]float64{"action_publish": 0, "rule_event": 2},
			gathered(t, rig.metrics, eventsPublishedFamily, "event_type"))
		assert.Zero(t, declaredTotal(rig.p))
	})

	t.Run("a failed send is declared and leaves settlement to the rules", func(t *testing.T) {
		rig := newRig(t)
		rig.metrics = metric.NewMetricsRegistry()
		// The rule_events port is a stream port whose stream does not exist,
		// so its send fails.
		rig.p = rig.build(t, testPackID, nil, map[string]any{"ports": map[string]any{
			"inputs": []any{in},
			"outputs": []any{map[string]any{"name": "rule_events", "config": map[string]any{
				"kind": "jetstream", "stream_name": "RULE_EVENTS", "subjects": []string{events}}}},
		}}, scriptRule("acted", "acted", ""))
		require.NoError(t, rig.p.Start(t.Context()))
		entity := droneID(t)

		rig.awaitAcked(t, "in", rig.publish(t, "rule.input.events", wireMessage(t, levelFor(entity, 5))))
		last := rig.publish(t, "rule.input.events", wireMessage(t, message.NewGenericJSON(map[string]any{"level": 5})))
		info := rig.awaitAcked(t, "in", last)
		assert.Equal(t, uint64(2), info.Delivered.Consumer, "each message delivered once")
		assert.Zero(t, info.NumRedelivered)
		// Each acknowledgement follows its failed send's declaration. Every
		// failure is counted; only the first is logged, so a port that cannot
		// take notifications does not flood the log.
		assert.Equal(t, 2.0, failures(rig.p, reasonNotification))
		lines := rig.log.declared(t)
		require.Len(t, lines, 1, "%+v", lines)
		assert.Equal(t, reasonNotification, lines[0].Reason)
		assert.Equal(t, "acted", lines[0].RuleID)
		assert.Equal(t, entity, lines[0].Key)
		assert.Equal(t, []actionRun{{"acted", entity}, {"acted", ""}}, rig.script.recorded())
		assert.Equal(t, map[string]float64{"action_publish": 0, "rule_event": 0},
			gathered(t, rig.metrics, eventsPublishedFamily, "event_type"))
	})
}
