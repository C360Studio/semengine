//go:build integration

package natsclient

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/pkg/errs"
)

// TestConsumerSetupWaitsForStreamThatBecomesVisible proves the wait ENDS on
// visibility rather than on a timer: setup begins while the stream provably does
// not exist, the stream appears while setup is still waiting, and setup succeeds.
//
// A single node cannot reproduce clustered metadata propagation, so a late
// creation stands in for a non-leader node applying the meta assignment. The
// synchronization is the production wait's own wire traffic, not a delay: every
// probe publishes $JS.API.STREAM.INFO.<stream>, and a SECOND probe exists only
// because the first was answered "stream not found". Creating the stream once
// two probes have been observed therefore proves setup was still waiting when
// the stream appeared, without any test-side timing standing in for that proof.
func TestConsumerSetupWaitsForStreamThatBecomesVisible(t *testing.T) {
	testClient := newFixtureClient(t)
	js, err := testClient.Client.JetStream()
	require.NoError(t, err)

	for _, entry := range consumeEntryPoints() {
		t.Run(entry.name, func(t *testing.T) {
			// An hour, not the test's context alone: nats.Conn.FlushWithContext
			// refuses a deadline-free context, and a JetStream call on one gets
			// nats.go's 5 s default. An hour cannot end before go test -timeout.
			ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
			defer cancel()
			streamName := "LATE_VISIBLE_" + strings.ToUpper(entry.name)
			subject := "late.visible." + entry.name + ".>"

			_, err := js.Stream(ctx, streamName)
			require.ErrorIs(t, err, jetstream.ErrStreamNotFound,
				"precondition: the stream must be absent when consumer setup begins")

			conn := dial(t, testClient.URL)
			probes, err := conn.SubscribeSync("$JS.API.STREAM.INFO." + streamName)
			require.NoError(t, err)
			t.Cleanup(func() { _ = probes.Unsubscribe() })
			require.NoError(t, conn.FlushWithContext(ctx))

			created := make(chan error, 1)
			go func() {
				// A setup that stopped re-probing leaves this wait, and the
				// test, hanging until go test -timeout.
				for range 2 {
					if _, waitErr := probes.NextMsgWithContext(ctx); waitErr != nil {
						created <- fmt.Errorf(
							"consumer setup stopped probing for the absent stream: %w", waitErr)
						return
					}
				}
				_, createErr := natsfixture.CreateStream(ctx, js, jetstream.FileStorage, streamName, subject)
				created <- createErr
			}()

			handle, err := entry.consume(ctx, testClient.Client, StreamConsumerConfig{
				StreamName:    streamName,
				ConsumerName:  "late-visible",
				FilterSubject: subject,
				AckPolicy:     "explicit",
				DeliverPolicy: "all",
			}, func(_ context.Context, msg jetstream.Msg) { _ = msg.Ack() })

			require.NoError(t, <-created)
			require.NoError(t, err,
				"consumer setup must absorb the window where the stream is not yet visible")
			require.NotNil(t, handle)
			handle.Drain()
			<-handle.Closed()
		})
	}
}

// TestConsumerSetupFailsLoudlyWhenStreamNeverBecomesVisible is the guard that
// keeps the wait from becoming retry-until-green. A stream that never appears
// must still fail the caller, with the absent classification reachable through
// the transient wrap so callers and tests can branch on it.
func TestConsumerSetupFailsLoudlyWhenStreamNeverBecomesVisible(t *testing.T) {
	testClient := newFixtureClient(t)
	js, err := testClient.Client.JetStream()
	require.NoError(t, err)

	for _, entry := range consumeEntryPoints() {
		t.Run(entry.name, func(t *testing.T) {
			// An hour, not the test's context alone: a JetStream call on a context
			// with no deadline gets nats.go's 5 s default. The visibility budget
			// still ends the wait.
			ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
			defer cancel()
			streamName := "NEVER_VISIBLE_" + strings.ToUpper(entry.name)

			handle, err := entry.consume(ctx, testClient.Client, StreamConsumerConfig{
				StreamName:    streamName,
				ConsumerName:  "never-visible",
				FilterSubject: "never.visible." + entry.name + ".>",
				AckPolicy:     "explicit",
				DeliverPolicy: "all",
			}, func(context.Context, jetstream.Msg) {})

			require.Nil(t, handle)
			require.ErrorIs(t, err, jetstream.ErrStreamNotFound,
				"an exhausted visibility budget must still report the stream as absent")
			require.ErrorIs(t, err, ErrStreamNotVisible,
				"a spent budget is the durable evidence of absence callers branch on")
			require.True(t, errs.IsTransient(err),
				"the failure keeps its existing transient classification")

			_, lookupErr := js.Stream(ctx, streamName)
			require.ErrorIs(t, lookupErr, jetstream.ErrStreamNotFound,
				"the wait must not have created the stream it was waiting for")
		})
	}
}
