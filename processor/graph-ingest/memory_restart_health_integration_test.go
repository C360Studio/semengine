//go:build integration

package graphingest

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
)

// restartBehindRelay restarts f with relay cut, and restores relay once Restart has returned,
// so graph-ingest's client reconnects only to the restarted broker. While the container is
// stopped its host port is free, and another process on the machine can bind it on one
// loopback address; Docker's bind on the start sits beside that one, so a client redialling
// the port during the restart could connect to that process and stay there. Behind the relay
// the client dials only the relay's port, which this test holds throughout. The relay
// forwards to the broker's URL, so the URL must be unchanged.
func restartBehindRelay(ctx context.Context, t *testing.T, f *natsfixture.Fixture, relay *brokerRelay) {
	t.Helper()
	before := f.URL()
	relay.Cut()
	require.NoError(t, f.Restart(ctx))
	require.Equal(t, before, f.URL(), "the broker's URL changed across Restart, so the relay no longer forwards to it")
	relay.Restore()
}

// awaitStreamVisible waits until graph-ingest's own client can look up the ENTITY stream:
// the client has reconnected, so a later tick's lookup reaches the broker.
func awaitStreamVisible(ctx context.Context, t *testing.T, client *natsclient.Client) {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, err = probe.Await(waitCtx, func(ctx context.Context) (bool, error) {
		// The lookup's error is the observation's, so a wait that runs out names it.
		_, lookupErr := js.Stream(ctx, entityStream.name)
		return lookupErr == nil, lookupErr
	}, func(found bool) bool { return found })
	require.NoError(t, err, "graph-ingest's client must reach the ENTITY stream after the restart")
}

// TestIntegration_MemoryStreamLostAtBrokerRestartStaysUnhealthy is graph-ingest-recovery,
// "Memory transport lost at broker restart". The memory stream and graph-ingest's
// consumer on it do not survive the restart, and the consume loop does not end, so the
// tick's lookup is what reads the loss: once the producer creates the stream again,
// Health stays unhealthy and names the backlog observation, before and after a message is
// published to it.
func TestIntegration_MemoryStreamLostAtBrokerRestartStaysUnhealthy(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()

	// Own server: restarts the server mid-test.
	f := natsfixture.New(t)
	require.NoError(t, f.Start(ctx))
	_, err := natsfixture.CreateStream(ctx, f.JetStream(), jetstream.MemoryStorage, entityStream.name, entityStream.subjects...)
	require.NoError(t, err)
	// A client that reconnects keeps graph-ingest running across Restart, as a production
	// client does. It is built on the relay's URL, not the broker's, so nothing is built on
	// the broker's URL across Restart.
	relay := newBrokerRelay(t, f.URL())
	client := natsfixture.Open(t, relay.URL(), openReconnectingClient)
	owner := startIngestOn(ctx, t, client)
	defer owner.finish(ctx, t)

	restartBehindRelay(ctx, t, f, relay)
	_, err = natsfixture.CreateStream(ctx, f.JetStream(), jetstream.MemoryStorage, entityStream.name, entityStream.subjects...)
	require.NoError(t, err)
	awaitStreamVisible(ctx, t, client)

	health, err := awaitHealthAfterTick(ctx, t, owner.component, func(h component.HealthStatus) bool {
		return healthNamesBacklog(h, restartConsumer)
	})
	require.NoError(t, err, "Health must read the lost consumer as unhealthy and name the backlog observation: %+v", health)

	const entityID = "c360.test.health.restart.drone.001"
	publishTriples(ctx, t, client, entityID, message.Triple{
		Subject: entityID, Predicate: "test.content.body", Object: "after-restart", Timestamp: time.Now(), Confidence: 1.0,
	})
	health, err = awaitHealthAfterTick(ctx, t, owner.component, func(h component.HealthStatus) bool {
		return healthNamesBacklog(h, restartConsumer)
	})
	require.NoError(t, err, "Health must stay unhealthy after a message is published to the recreated stream: %+v", health)
}
