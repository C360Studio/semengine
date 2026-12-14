//go:build integration

// Integration tests for the SemStreams ADR-072 keyed-ingest redelivery guard's
// DURABLE tier against a real NATS KV bucket. The in-memory tier is unit-tested
// in keyed_ingest_test.go; here we pin the property that makes the guard
// correct across a process restart and cache eviction: the durable stamp
// still judges an input even when the in-memory tier has lost the entry.

package graphingest

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestIntegration_IngestGuardBucket_ReconcilesTTLBucketAtAcquisition pins the
// SemStreams ADR-072 durability guarantee at boot, in its catalog-seam form: the
// durable guard bucket is no-eviction correctness state, so if a stale/foreign deploy
// pre-created GRAPH_INGEST_APPLIED_SEQ with a TTL, graph-ingest's seam acquisition
// STRIPS the retention in place (self-heal, no stored stamp lost) and Start proceeds
// on a clean bucket, rather than failing boot and leaving the dirt. (An UNSTRIPPABLE
// retention still fails Start closed; that arm is pinned at the seam's unit level in
// natsclient.)
func TestIntegration_IngestGuardBucket_ReconcilesTTLBucketAtAcquisition(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancelOperation()
	natsClient := newFixtureClient(t, entityStream)

	// Pre-create the guard bucket WITH a TTL (a stale/foreign deploy) and a
	// stored sequence stamp that must survive the reconcile.
	dirty, err := natsClient.CreateKeyValueBucket(ctx, jetstream.KeyValueConfig{
		Bucket: graph.BucketGraphIngestAppliedSeq,
		TTL:    24 * time.Hour,
	})
	require.NoError(t, err)
	_, err = dirty.Put(ctx, "some.entity.id/ENTITY", []byte("41"))
	require.NoError(t, err)

	cfg := DefaultConfig()
	cfgJSON, err := json.Marshal(cfg)
	require.NoError(t, err)
	comp, err := CreateGraphIngest(cfgJSON, testDependencies(t, natsClient, withAuthority("c360", "test")))
	require.NoError(t, err)
	c := comp.(*Component)
	owner := newGraphIngestTestOwner(c)
	defer owner.finish(ctx, t)
	require.NoError(t, c.Initialize())

	// Start succeeds — and the acquisition reconciled the bucket to its
	// declared no-lifecycle policy.
	require.NoError(t, c.Start(owner.startContext(ctx)),
		"Start must self-heal a strippable TTL at the seam, not fail on it")

	fresh, err := natsClient.GetKeyValueBucket(ctx, graph.BucketGraphIngestAppliedSeq)
	require.NoError(t, err)
	maxAge, maxBytes, err := natsclient.BucketRetention(ctx, fresh)
	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), maxAge, "the seam must strip the foreign TTL")
	assert.LessOrEqual(t, maxBytes, int64(0))

	entry, err := fresh.Get(ctx, "some.entity.id/ENTITY")
	require.NoError(t, err, "the stored sequence stamp must survive the strip")
	assert.Equal(t, []byte("41"), entry.Value())
}

// TestIntegration_KeyedIngest_PublishedEntityIngestsThroughPool drives the
// ASSEMBLED wire end-to-end: a message published to the ENTITY stream is picked
// up by the real graph-ingest consumer, decoded once, submitted to the keyed
// pool, applied by processIngest, and acked — landing in ENTITY_STATES. None of
// the other tests exercise the consume→pool→ingest composition; this pins that
// the pool wiring actually processes published messages (the happy path).
func TestIntegration_KeyedIngest_PublishedEntityIngestsThroughPool(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancelOperation()
	c, natsClient, owner := startKeyedWireComponent(ctx, t)
	defer owner.finish(ctx, t)

	const entityID = "c360.test.wire.keyed.entity.001"
	now := time.Now()
	payload := &mergeTestGraphable{
		entityID: entityID,
		triples: []message.Triple{
			{Subject: entityID, Predicate: "wire.state.status", Object: "ok", Timestamp: now, Confidence: 1.0},
		},
	}
	baseMsg := message.NewBaseMessage(payload.Schema(), payload, "test-source")
	data, err := json.Marshal(baseMsg)
	require.NoError(t, err)

	// Publish to the ENTITY stream — the real consumer decodes, submits to the
	// keyed pool, and processIngest applies it.
	require.NoError(t, natsClient.PublishToStream(ctx, "entity."+entityID, data))

	// The entity must land in ENTITY_STATES via the consume→pool→ingest wire.
	stored, err := probe.Await(t.Context(), func(ctx context.Context) (graph.EntityState, error) {
		stored, _, err := c.readEntity(ctx, entityID)
		return stored, err
	}, func(graph.EntityState) bool { return true })
	require.NoError(t, err, "published entity must ingest through the keyed pool")
	found := false
	for _, tr := range stored.Triples {
		if tr.Predicate == "wire.state.status" && tr.Object == "ok" {
			found = true
		}
	}
	assert.True(t, found, "the published triple must be present after pool ingestion")
}

// TestIntegration_IngestGuard_DurableSurvivesRestart pins the durable tier:
// after the in-memory tier is wiped (a restart, or a high-cardinality LRU
// eviction), the redelivery of the applied input and an older input are still
// judged by the durable tier: the first is dropped, the second applied late.
func TestIntegration_IngestGuard_DurableSurvivesRestart(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancelOperation()
	c, owner := startBatchTestComponent(ctx, t)
	defer owner.finish(ctx, t)
	require.NotNil(t, c.ingestGuardBucket, "Start must provision the durable guard bucket")

	work := ingestWork{entityID: "c360.test.guard.entity.state.001", stream: "ENTITY", seq: 5}

	// Apply-time stamp: durable first, then in-memory (as processIngest does).
	require.NoError(t, c.ingestGuardStampDurable(ctx, work))
	c.ingestGuardMem[0].set(guardKey(work.entityID, work.stream), guardRecord{generation: work.generation, seq: work.seq})

	// Simulate a restart / full eviction: the in-memory tier for this lane is
	// empty. Only the durable stamp remains.
	c.ingestGuardMem[0] = newLaneGuard(ingestGuardMemMaxPerLane)

	// A post-restart OLDER sequence is applied late, not as new.
	older := ingestWork{entityID: work.entityID, stream: work.stream, seq: 3}
	verdict, err := c.ingestGuardJudge(ctx, 0, older)
	require.NoError(t, err)
	assert.Equal(t, inputLate, verdict, "durable tier judges a post-restart older input late")

	// The durable miss-read warmed the in-memory tier back up.
	v, ok := c.ingestGuardMem[0].get(guardKey(work.entityID, work.stream))
	assert.True(t, ok, "a durable read warms the in-memory cache")
	assert.Equal(t, uint64(5), v.seq)

	// The applied input delivered again is dropped.
	verdict, err = c.ingestGuardJudge(ctx, 0, work)
	require.NoError(t, err)
	assert.Equal(t, inputApplied, verdict, "the applied input delivered again is dropped")

	// A genuinely newer sequence is applied in order.
	newer := ingestWork{entityID: work.entityID, stream: work.stream, seq: 6}
	verdict, err = c.ingestGuardJudge(ctx, 0, newer)
	require.NoError(t, err)
	assert.Equal(t, inputNew, verdict, "a newer sequence after restart is a fresh update")
}

// TestIntegration_IngestGuard_DurablePerStreamIndependence pins per-stream
// independence at the durable level: the guard compares sequences only WITHIN a
// stream, so a valid low-sequence message from a second stream is not silenced
// by a high sequence already applied from another stream.
func TestIntegration_IngestGuard_DurablePerStreamIndependence(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancelOperation()
	c, owner := startBatchTestComponent(ctx, t)
	defer owner.finish(ctx, t)
	entity := "c360.test.guard.entity.002"

	// Stream A durably applied a high sequence.
	require.NoError(t, c.ingestGuardStampDurable(ctx, ingestWork{entityID: entity, stream: "STREAM_A", seq: 1000}))

	// Wipe the in-memory tier so the check must consult the durable tier.
	for i := range c.ingestGuardMem {
		c.ingestGuardMem[i] = newLaneGuard(ingestGuardMemMaxPerLane)
	}

	// A low-sequence message from stream B is a DIFFERENT durable key → new.
	fromB := ingestWork{entityID: entity, stream: "STREAM_B", seq: 5}
	verdict, err := c.ingestGuardJudge(ctx, 0, fromB)
	require.NoError(t, err)
	assert.Equal(t, inputNew, verdict, "stream B's low seq is not judged by stream A's durable high seq")
}

// startKeyedWireComponent stands up a graph-ingest component with a running
// consumer on entity.> and the merge-test decoder registered BEFORE Start (so
// the consumer goroutine never races c.decoder). Returns the component + the
// client for publishing to the wire.
func startKeyedWireComponent(ctx context.Context, t *testing.T) (*Component, *natsclient.Client, *graphIngestTestOwner) {
	t.Helper()
	natsClient := newFixtureClient(t, entityStream)

	cfg := DefaultConfig() // IngestLanes = 8 (concurrent by default)
	cfgJSON, err := json.Marshal(cfg)
	require.NoError(t, err)

	comp, err := CreateGraphIngest(cfgJSON, testDependencies(t, natsClient, withAuthority("c360", "test")))
	require.NoError(t, err)
	c := comp.(*Component)
	owner := newGraphIngestTestOwner(c)
	defer owner.provisionalFinish(ctx, t)
	require.NoError(t, c.Initialize())
	registerMergeTestPayload(t, c) // decoder BEFORE Start (no consumer race)
	require.NoError(t, c.Start(owner.startContext(ctx)))
	owner.transfer()
	return c, natsClient, owner
}

// TestIntegration_KeyedIngest_SameEntityUpdatesStayOrdered drives many rapid
// updates for ONE entity through the assembled wire and asserts the final state
// reflects the LAST update — i.e. same-entity messages serialize (one lane, in
// arrival order) rather than reorder. Each publish gets a strictly higher stream
// sequence, so none is a stale redelivery; the guard never drops one, and keyed
// ordering guarantees the last-submitted write wins the single-valued predicate.
// Without keying, concurrent out-of-order application of the arrival-order merge
// could leave an older value as the winner.
func TestIntegration_KeyedIngest_SameEntityUpdatesStayOrdered(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancelOperation()
	c, natsClient, owner := startKeyedWireComponent(ctx, t)
	defer owner.finish(ctx, t)

	const entityID = "c360.test.wire.order.entity.001"
	const updates = 25
	now := time.Now()
	for i := 1; i <= updates; i++ {
		payload := &mergeTestGraphable{
			entityID: entityID,
			triples: []message.Triple{
				{Subject: entityID, Predicate: "order.sequence.value", Object: i, Timestamp: now, Confidence: 1.0},
			},
		}
		baseMsg := message.NewBaseMessage(payload.Schema(), payload, "test-source")
		data, err := json.Marshal(baseMsg)
		require.NoError(t, err)
		require.NoError(t, natsClient.PublishToStream(ctx, "entity."+entityID, data))
	}

	// The single-valued order.sequence.value predicate must converge to the LAST update.
	orderSeq := func(ctx context.Context) (float64, error) {
		stored, _, err := c.readEntity(ctx, entityID)
		if err != nil {
			return 0, err
		}
		for _, tr := range stored.Triples {
			if tr.Predicate == "order.sequence.value" {
				if f, ok := tr.Object.(float64); ok { // JSON round-trips numbers as float64
					return f, nil
				}
			}
		}
		return 0, errors.New("no order.sequence.value triple yet")
	}
	_, err := probe.Await(t.Context(), orderSeq, func(v float64) bool { return v == float64(updates) })
	require.NoError(t, err, "same-entity updates must apply in order; final must be the last write")

	// Belt-and-suspenders: it settled on exactly the last value, not an earlier one.
	v, err := orderSeq(ctx)
	require.NoError(t, err)
	assert.Equal(t, float64(updates), v, "final order.sequence.value must be the last-submitted update (no reorder)")
}
