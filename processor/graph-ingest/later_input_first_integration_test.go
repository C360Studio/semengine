//go:build integration

package graphingest

import (
	"context"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
)

// TestIntegration_Settlement_LaterInputFinishesFirst holds graph-ingest-recovery, "A graph-ingest
// input acknowledges each message explicitly", scenario "A later input finishes first": two inputs
// of two entities in different lanes, the first held after its entity write and before its
// applied-sequence record, while the second is applied and acknowledged. The server must still
// hold the first as pending, and have it acknowledged only once it is released.
//
// The two entity IDs differ only in the last bit of their last character, so the lane hash
// (fnv-1a modulo 8 lanes) puts them in different lanes. In one lane the second would never be
// acknowledged while the first is held, and the wait below would not end.
func TestIntegration_Settlement_LaterInputFinishesFirst(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	const (
		first  = "c360.test.wire.settlement.entity.004"
		second = "c360.test.wire.settlement.entity.005"
	)

	client := newFixtureClient(t, entityStream)
	js, err := client.JetStream()
	require.NoError(t, err)
	pause := newPauseOnRecord("Entity ingested")
	pause.entityID = first
	owner := startSettlementIngest(ctx, t, client, DefaultConfig(), pause)
	defer owner.finish(ctx, t)
	defer pause.Release() // before owner.finish: Stop must not wait on a held application
	entities, err := js.KeyValue(ctx, graph.BucketEntityStates)
	require.NoError(t, err)
	guardRecords, err := js.KeyValue(ctx, graph.BucketGraphIngestAppliedSeq)
	require.NoError(t, err)
	publish := func(entityID string) uint64 {
		return publishTriples(ctx, t, client, entityID, message.Triple{
			Subject: entityID, Predicate: settlementPredicate, Object: settlementObject, Timestamp: fixtureTime, Confidence: 1.0,
		})
	}

	firstSeq := publish(first)
	pause.awaitEntered(ctx, t)
	secondSeq := publish(second)

	// Both inputs are delivered, so fewer than two pending means the server counts one as finished.
	// Only the second can be: the first is held.
	delivery := awaitSettlement(ctx, t, nil, "the second input's acknowledgement",
		func(ctx context.Context) (ingestDelivery, error) { return ingestConsumer(ctx, js) },
		func(d ingestDelivery) bool { return d.DeliveredStream >= secondSeq && d.AckPending < 2 })
	require.Equal(t, 1, delivery.AckPending, "the held first input must still be pending: %+v", delivery)
	require.Less(t, delivery.AckFloor, firstSeq, "the second acknowledgement must not cover the first input")
	_, err = guardRecords.Get(ctx, second+"/"+entityStream.name)
	require.NoError(t, err, "the second input's applied-sequence record must precede its acknowledgement")
	_, err = guardRecords.Get(ctx, first+"/"+entityStream.name)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound, "the held input must not have its applied-sequence record")

	pause.Release()
	awaitSettlement(ctx, t, nil, "the first input's acknowledgement",
		func(ctx context.Context) (ingestDelivery, error) { return ingestConsumer(ctx, js) },
		func(d ingestDelivery) bool { return d.AckFloor >= secondSeq && d.AckPending == 0 })
	_, err = guardRecords.Get(ctx, first+"/"+entityStream.name)
	require.NoError(t, err, "the first acknowledgement must follow its applied-sequence record")
	state := graphState(ctx, t, entities)
	requirePublishedStatementOnce(t, state[first])
	requirePublishedStatementOnce(t, state[second])
}
