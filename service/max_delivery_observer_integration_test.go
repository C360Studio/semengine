//go:build integration

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/internal/harness/lifecycletest"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/types"
)

// The stream and durable the observer reads, spelled here rather than read from the observer, so
// a drift in either fails these tests.
const (
	maxDeliveryStream  = "MAX_DELIVERY_EVENTS"
	maxDeliveryDurable = "semengine-max-delivery-observer"
)

// maxDeliveryObserverOwner adapts the observer service to the lifecycle suite. Observe lists
// "base-status=<status>" while the base service is not stopped, and "consumer subscription" while
// the client's connection holds more subscriptions than it did before the service was built: the
// observer's durable is consumed through one subscription on that connection, and it is private to
// the observer, so the adapter reads it from the connection. conn is nil for a client that never
// connected.
type maxDeliveryObserverOwner struct {
	s        *MaxDeliveryObserverService
	conn     *nats.Conn
	baseline int
}

func (o *maxDeliveryObserverOwner) Start(ctx context.Context) error { return o.s.Start(ctx) }
func (o *maxDeliveryObserverOwner) Stop(ctx context.Context) error  { return o.s.Stop(ctx) }

func (o *maxDeliveryObserverOwner) Observe() lifecycletest.Observation {
	var held []string
	if status := o.s.Status(); status != StatusStopped {
		held = append(held, "base-status="+status.String())
	}
	if o.conn != nil && o.conn.NumSubscriptions() > o.baseline {
		held = append(held, "consumer subscription")
	}
	return lifecycletest.Observation{Unresolved: held}
}

// newMaxDeliveryObserverOwner builds the service on client through its registered constructor.
func newMaxDeliveryObserverOwner(t *testing.T, client *natsclient.Client) *maxDeliveryObserverOwner {
	t.Helper()
	deps := createTestServiceDependencies()
	deps.NATSClient = client
	built, err := NewMaxDeliveryObserverService(nil, deps)
	require.NoError(t, err)
	owner := &maxDeliveryObserverOwner{s: built.(*MaxDeliveryObserverService), conn: client.GetConnection()}
	if owner.conn != nil {
		owner.baseline = owner.conn.NumSubscriptions()
	}
	return owner
}

// ensureFrameworkStreams creates the framework streams, MAX_DELIVERY_EVENTS among them, as a boot
// does before it starts its services.
func ensureFrameworkStreams(t *testing.T, client *natsclient.Client) {
	t.Helper()
	manager := config.NewStreamsManager(client, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.NoError(t, manager.EnsureStreams(t.Context(), &config.Config{}))
}

// TestMaxDeliveryObserverPassesTheLifecycleSuite runs the lifecycle suite on the observer service
// over one fixture client, shared because each fixtureClient call resets the shared server; the
// durable is shared by design, and every check stops its owner before the next builds one. The
// failing factory builds the service on a client that was closed before it ever connected, whose
// consume is refused at once. The service is one-shot: no restart is promised.
//
// spec: service-lifecycle / The max-delivery observer's Start bounds Start
func TestMaxDeliveryObserverPassesTheLifecycleSuite(t *testing.T) {
	client := fixtureClient(t)
	ensureFrameworkStreams(t, client)
	newOwner := func() *maxDeliveryObserverOwner { return newMaxDeliveryObserverOwner(t, client) }
	factory := func() lifecycletest.Owner { return newOwner() }
	mustFail := func() lifecycletest.Owner {
		closed := newUnconnectedClient(t)
		require.NoError(t, closed.Close(stopContext(t)))
		return newMaxDeliveryObserverOwner(t, closed)
	}
	lifecycletest.Run(t, factory, mustFail, lifecycletest.Promise{})

	// lifecycle-suite, "Started owner reports its handles": the suite judges only what is left
	// after a Stop, so an adapter that never reported the consumer would pass it.
	t.Run("StartedOwnerReportsItsHandles", func(t *testing.T) {
		owner := newOwner()
		require.NoError(t, owner.Start(t.Context()))
		require.Equal(t, []string{"base-status=running", "consumer subscription"}, owner.Observe().Unresolved)
		require.NoError(t, owner.Stop(stopContext(t)))
		require.Empty(t, owner.Observe().Unresolved, "a Stop that returned nil left a handle")
	})

	t.Run("StartAfterStopIsRefused", func(t *testing.T) {
		owner := newOwner()
		require.NoError(t, owner.Stop(stopContext(t)))
		require.ErrorIs(t, owner.Start(t.Context()), errs.ErrAlreadyStarted)
		require.Empty(t, owner.Observe().Unresolved)
	})
}

// TestDefaultCompositionCountsAParkedMessage boots as a consumer does: EnsureStreams, RegisterAll,
// ConfigureFromServices on a configuration that does not name the observer, StartAll. A consumer
// with a delivery limit of 3 then refuses each delivery of one message, which the server parks;
// the observer the defaults composed counts it on the metrics registry given in the
// dependencies. StopAll keeps the durable. The configuration turns metrics off, because its
// default port is fixed, and the main listener takes a kernel-picked port for the same reason.
//
// spec: service-lifecycle / A default composition counts a parked message
func TestDefaultCompositionCountsAParkedMessage(t *testing.T) {
	client := fixtureClient(t)
	ensureFrameworkStreams(t, client)

	deps := createTestServiceDependencies()
	deps.NATSClient = client
	deps.Manager = bootFindingsConfigManager(t, client, "max-delivery-default", nil, nil)
	deps.ComponentRegistry = component.NewRegistry()
	registry := NewServiceRegistry()
	require.NoError(t, RegisterAll(registry))
	manager := NewServiceManager(registry)
	require.NoError(t, manager.ConfigureFromServices(types.ServiceConfigs{
		"metrics": {Enabled: false, Config: json.RawMessage(`{}`)},
	}, deps))
	manager.config.HTTPPort = 0
	stopManagerAtEnd(t, manager)
	require.NoError(t, manager.StartAll(t.Context()))
	// The observer's Start returns once its durable is bound, so a composition without the
	// observer fails here rather than waiting on a count that never comes.
	_, composed := manager.GetService(maxDeliveryObserverServiceName)
	require.True(t, composed, "the defaults did not compose the observer")
	requireObserverDurable(t, client)

	parkOneMessage(t, client, "PARKED_DEFAULT", "parked-default")
	awaitObserverHandledAll(t, client)
	// The observer counts a notice before it acknowledges it, and the wait above returned once
	// every stored notice was acknowledged.
	count, ok := gaugeValue(t, deps.MetricsRegistry, "semengine_nats_max_delivery_exhaustions_total",
		map[string]string{"domain": "", "stream": "PARKED_DEFAULT", "consumer": "parked-default"})
	require.True(t, ok, "no exhaustion count for PARKED_DEFAULT/parked-default")
	assert.Equal(t, 1.0, count)

	require.NoError(t, manager.StopAll(stopContext(t)))
	requireObserverDurable(t, client)
}

// requireObserverDurable fails the test unless the server holds the observer's durable on
// MAX_DELIVERY_EVENTS.
func requireObserverDurable(t *testing.T, client *natsclient.Client) {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	stream, err := js.Stream(t.Context(), maxDeliveryStream)
	require.NoError(t, err)
	_, err = stream.Consumer(t.Context(), maxDeliveryDurable)
	require.NoError(t, err, "the server holds no durable %s", maxDeliveryDurable)
}

// parkOneMessage publishes one message to a new stream whose consumer, with the delivery limit a
// SemEngine JetStream input gets by default (3), refuses every delivery, so the server parks the
// message and publishes a max-deliver notice.
func parkOneMessage(t *testing.T, client *natsclient.Client, streamName, consumerName string) {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	subject := "parked." + consumerName
	stream, err := js.CreateStream(t.Context(), jetstream.StreamConfig{
		Name: streamName, Subjects: []string{subject}, Storage: jetstream.MemoryStorage,
		Retention: jetstream.LimitsPolicy, Discard: jetstream.DiscardOld,
		MaxAge: time.Hour, MaxBytes: 1024 * 1024,
	})
	require.NoError(t, err)
	consumer, err := stream.CreateOrUpdateConsumer(t.Context(), jetstream.ConsumerConfig{
		Durable: consumerName, FilterSubject: subject, AckPolicy: jetstream.AckExplicitPolicy,
		DeliverPolicy: jetstream.DeliverAllPolicy, MaxDeliver: 3,
	})
	require.NoError(t, err)
	refusing, err := consumer.Consume(func(msg jetstream.Msg) { _ = msg.Nak() })
	require.NoError(t, err)
	t.Cleanup(refusing.Stop)
	_, err = js.Publish(t.Context(), subject, []byte("park-me"))
	require.NoError(t, err)
}

// awaitObserverHandledAll waits until MAX_DELIVERY_EVENTS holds a notice and the observer's
// durable has acknowledged every stored event, with nothing pending or awaiting acknowledgement.
func awaitObserverHandledAll(t *testing.T, client *natsclient.Client) {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	_, err = probe.Await(t.Context(), func(ctx context.Context) (*jetstream.ConsumerInfo, error) {
		stream, err := js.Stream(ctx, maxDeliveryStream)
		if err != nil {
			return nil, err
		}
		streamInfo, err := stream.Info(ctx)
		if err != nil {
			return nil, err
		}
		if streamInfo.State.LastSeq == 0 {
			return nil, errors.New("MAX_DELIVERY_EVENTS holds nothing yet")
		}
		consumer, err := stream.Consumer(ctx, maxDeliveryDurable)
		if err != nil {
			return nil, err
		}
		info, err := consumer.Info(ctx)
		if err != nil {
			return nil, err
		}
		if info.AckFloor.Stream < streamInfo.State.LastSeq {
			return info, fmt.Errorf("acknowledgement floor %d, last stored event %d",
				info.AckFloor.Stream, streamInfo.State.LastSeq)
		}
		return info, nil
	}, func(info *jetstream.ConsumerInfo) bool { return info.NumPending == 0 && info.NumAckPending == 0 })
	require.NoError(t, err, "the observer never acknowledged every stored notice")
}
