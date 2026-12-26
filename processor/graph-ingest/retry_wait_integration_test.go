//go:build integration

package graphingest

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
)

// TestIntegration_InputOutlivesABriefStorageOutage holds graph-ingest-recovery, "A failed application waits before its
// next delivery", scenario "Storage is briefly unavailable". The stream behind the applied-sequence bucket is gone when
// the input is first delivered, so its application fails. Once the server reports the input sent back, the test creates
// the stream again; the input is delivered again no sooner than 5 seconds later and is applied.
func TestIntegration_InputOutlivesABriefStorageOutage(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	const (
		entityID = "c360.test.wire.outage.entity.001"
		wait     = 5 * time.Second
	)
	client := newFixtureClient(t, entityStream)
	js, err := client.JetStream()
	require.NoError(t, err)
	// The server publishes this advisory when it takes a negative acknowledgement from the consumer.
	sentBack, err := client.GetConnection().SubscribeSync(
		"$JS.EVENT.ADVISORY.CONSUMER.MSG_NAKED." + entityStream.name + "." + restartConsumer)
	require.NoError(t, err)
	owner := startIngestOn(ctx, t, client)
	defer owner.finish(ctx, t)

	storage, err := js.Stream(ctx, "KV_"+graph.BucketGraphIngestAppliedSeq)
	require.NoError(t, err)
	storageConfig := storage.CachedInfo().Config
	require.NoError(t, js.DeleteStream(ctx, storageConfig.Name))

	published := time.Now()
	seq := publishTriples(ctx, t, client, entityID, message.Triple{
		Subject: entityID, Predicate: settlementPredicate, Object: settlementObject, Timestamp: fixtureTime, Confidence: 1,
	})
	_, err = sentBack.NextMsgWithContext(ctx)
	require.NoError(t, err, "the input must be sent back while the storage is gone")
	require.NoError(t, sentBack.Unsubscribe())
	_, err = js.CreateStream(ctx, storageConfig)
	require.NoError(t, err)

	// An input leaves the consumer's unfinished messages when it is acknowledged and also when the server gives it up,
	// so this wait ends either way. While the input waits for its next delivery it is unfinished.
	delivery := awaitSettlement(ctx, t, nil, "the input's settlement",
		func(ctx context.Context) (ingestDelivery, error) { return ingestConsumer(ctx, js) },
		func(d ingestDelivery) bool { return d.DeliveredStream >= seq && d.AckPending == 0 })
	settledAfter := time.Since(published)
	// The entity below cannot show that the input was acknowledged: an input can be given up after its entity was
	// written. The acknowledgement floor can, because this is the consumer's only input and giving it up leaves the
	// floor behind it.
	require.GreaterOrEqual(t, delivery.AckFloor, seq, "the input was parked, not acknowledged: %+v", delivery)

	entities, err := js.KeyValue(ctx, graph.BucketEntityStates)
	require.NoError(t, err)
	_, err = entities.Get(ctx, entityID)
	require.NotErrorIs(t, err, jetstream.ErrKeyNotFound, "the input was acknowledged, but not applied")
	require.NoError(t, err)
	requirePublishedStatementOnce(t, graphState(ctx, t, entities)[entityID])
	require.GreaterOrEqual(t, settledAfter, wait, "the input came back sooner than the wait it must ask for")
}
