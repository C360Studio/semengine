//go:build integration

package graphingest

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/config"
)

// lastDeliveryAckWait is the probe consumer's acknowledgement wait, and the delay a
// negative acknowledgement on the last delivery asks for, as graph-ingest asks for its
// consumer's wait when it sends a held input back. Short, so the server's timer fires
// within the test; the server, not the test, decides when.
const lastDeliveryAckWait = 2 * time.Second

// maxDeliveriesAdvisory is the part of the server's max-deliveries advisory the probe reads.
type maxDeliveriesAdvisory struct {
	Stream     string `json:"stream"`
	Consumer   string `json:"consumer"`
	StreamSeq  uint64 `json:"stream_seq"`
	Deliveries uint64 `json:"deliveries"`
}

// TestIntegration_LastDeliveryIsParkedAndRecorded drives the pinned nats.go and the pinned
// NATS image to show what graph-ingest relies on when it stops waiting behind an input sent
// back on its last delivery: the server delivers that input no more, and publishes a
// max-deliveries advisory, which the framework's MAX_DELIVERY_EVENTS stream records. Two ways
// an input leaves its last delivery are checked: a negative acknowledgement asking for a
// delay of the consumer's acknowledgement wait (a held or retried input), and no answer at
// all until that wait runs out (an interrupted application). The consumer allows one input
// outstanding at a time, so the next input's delivery also shows the parked input no longer
// takes a place in that window.
func TestIntegration_LastDeliveryIsParkedAndRecorded(t *testing.T) {
	cases := []struct {
		name       string
		settleLast func(jetstream.Msg) error
	}{
		{name: "negative acknowledgement with a delay", settleLast: func(m jetstream.Msg) error {
			return m.NakWithDelay(lastDeliveryAckWait)
		}},
		{name: "left unacknowledged", settleLast: func(jetstream.Msg) error { return nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			client := newFixtureClient(t, fixtureStream{name: "PROBE_INPUT", subjects: []string{"probe.input"}})
			streams := config.NewStreamsManager(client, slog.New(slog.DiscardHandler))
			require.NoError(t, streams.EnsureStreams(ctx, &config.Config{
				Version:  "1.0.0",
				Platform: config.PlatformConfig{Org: "acme", ID: "test"},
			}))
			js, err := client.JetStream()
			require.NoError(t, err)

			// Read MAX_DELIVERY_EVENTS from its start, so the advisory is seen however soon
			// the server records it.
			events, err := js.CreateConsumer(ctx, "MAX_DELIVERY_EVENTS", jetstream.ConsumerConfig{
				AckPolicy: jetstream.AckNonePolicy,
			})
			require.NoError(t, err)
			eventIter, err := events.Messages()
			require.NoError(t, err)
			t.Cleanup(eventIter.Stop)

			input, err := js.CreateConsumer(ctx, "PROBE_INPUT", jetstream.ConsumerConfig{
				Durable:    "probe",
				AckPolicy:  jetstream.AckExplicitPolicy,
				AckWait:    lastDeliveryAckWait,
				MaxDeliver: 2,
				// One outstanding input at a time: the next input is delivered only once the
				// parked one no longer counts against the window.
				MaxAckPending: 1,
			})
			require.NoError(t, err)
			inputIter, err := input.Messages()
			require.NoError(t, err)
			t.Cleanup(inputIter.Stop)

			_, err = js.Publish(ctx, "probe.input", []byte("parked"))
			require.NoError(t, err)

			first := nextDelivery(t, inputIter)
			require.Equal(t, uint64(1), first.stream)
			require.Equal(t, uint64(1), first.delivered)
			require.NoError(t, first.msg.Nak())

			last := nextDelivery(t, inputIter)
			require.Equal(t, uint64(1), last.stream)
			require.Equal(t, uint64(2), last.delivered, "the second delivery is the last MaxDeliver allows")
			require.NoError(t, tc.settleLast(last.msg))

			// The advisory is the event that orders the reads below after the server gave up.
			eventMsg, err := eventIter.Next()
			require.NoError(t, err)
			var advisory maxDeliveriesAdvisory
			require.NoError(t, json.Unmarshal(eventMsg.Data(), &advisory))
			assert.Equal(t, maxDeliveriesAdvisory{Stream: "PROBE_INPUT", Consumer: "probe", StreamSeq: 1, Deliveries: 2}, advisory)
			eventMeta, err := eventMsg.Metadata()
			require.NoError(t, err)
			t.Logf("MAX_DELIVERY_EVENTS seq %d, subject %s: %s", eventMeta.Sequence.Stream, eventMsg.Subject(), eventMsg.Data())

			info, err := input.Info(ctx)
			require.NoError(t, err)
			t.Logf("consumer after the advisory: delivered %d, ack floor %d, ack pending %d, redelivered %d, pending %d",
				info.Delivered.Stream, info.AckFloor.Stream, info.NumAckPending, info.NumRedelivered, info.NumPending)
			// NumRedelivered counts the server's per-sequence delivery counts, which keep the
			// parked input's entry, so it is logged, not asserted.
			assert.Zero(t, info.NumAckPending, "the parked input is no longer outstanding")

			// The next delivery is a new input, not the parked one.
			_, err = js.Publish(ctx, "probe.input", []byte("next"))
			require.NoError(t, err)
			next := nextDelivery(t, inputIter)
			assert.Equal(t, uint64(2), next.stream, "the parked input was delivered again")
			assert.Equal(t, uint64(1), next.delivered)
			require.NoError(t, next.msg.DoubleAck(ctx))
			info, err = input.Info(ctx)
			require.NoError(t, err)
			assert.Equal(t, uint64(2), info.Delivered.Stream)
			assert.Zero(t, info.NumAckPending)
		})
	}
}

// probeDelivery is one delivery and its stream sequence and delivery count.
type probeDelivery struct {
	msg       jetstream.Msg
	stream    uint64
	delivered uint64
}

func nextDelivery(t *testing.T, iter jetstream.MessagesContext) probeDelivery {
	t.Helper()
	msg, err := iter.Next()
	require.NoError(t, err)
	meta, err := msg.Metadata()
	require.NoError(t, err)
	return probeDelivery{msg: msg, stream: meta.Sequence.Stream, delivered: meta.NumDelivered}
}
