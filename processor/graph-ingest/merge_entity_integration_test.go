//go:build integration

// Integration tests for the stream lane's merge (mergeEntityOnLane) — the
// merge-not-replace semantics the JetStream consumer path uses
// (decodeEntity, then processIngest) to ingest Graphable arrivals without
// clobbering pre-existing triples written via the atomic create, reconcile,
// and append mutation handlers.
//
// The failure mode they guard is "Manager.Create stamps phase triple;
// subsequent mission-command Graphable arrives via jetstream; phase triple
// vanishes." TestIntegration_StreamIngest_DoesNotClobber pins that exact
// case.
//
// The tests that bound their operations take an hour from the test's
// context, not the test's context alone: nats.go gives a JetStream call on a
// context with no deadline 5 s of its own, and Start acquires its buckets
// through such calls. An hour cannot end before go test -timeout. KV reads and
// writes keep natsclient's own 5 s per operation, the component's limit, so a
// broker slower than that fails these tests as it would fail ingest.

package graphingest

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newSeedEntity(id string, triples ...message.Triple) *graph.EntityState {
	now := time.Now()
	return &graph.EntityState{
		ID:          id,
		Triples:     withTestMetadata(triples...),
		MessageType: message.Type{Domain: "test", Category: "seed", Version: "v1"},
		UpdatedAt:   now,
	}
}

// TestIntegration_MergeEntity_FirstWriteCreatesAtomically pins the
// fresh-entity case: mergeEntityOnLane on an absent ID writes the entity
// verbatim, like CreateEntity but without the upsert footgun.
func TestIntegration_MergeEntity_FirstWriteCreatesAtomically(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), time.Hour)
	defer cancelOperation()
	c, owner := startBatchTestComponent(ctx, t)
	defer owner.finish(ctx, t)

	const entityID = "c360.test.merge.firstwrite.entity.001"
	now := time.Now()
	entity := newSeedEntity(entityID,
		message.Triple{Subject: entityID, Predicate: "test.merge.kind", Object: "alpha", Timestamp: now, Confidence: 1.0},
	)

	require.NoError(t, c.mergeEntityOnLane(ctx, entity, false))

	stored, _, err := c.readEntity(ctx, entityID)
	require.NoError(t, err)
	assert.Equal(t, 1, nonProfileTripleCount(&stored), "SemStreams ADR-054 profile stamp excluded from the seed-triple count")
	assert.Equal(t, "test.merge.kind", stored.Triples[0].Predicate)
	assert.Equal(t, "alpha", stored.Triples[0].Object)
}

// TestIntegration_MergeEntity_SecondWriteMergesTriples pins merge over replace:
// when an entity already exists, mergeEntityOnLane MERGES the new triples per (predicate,
// source) set (each set the arrival carries replaces the stored set of the same
// key, preserving non-conflicting existing triples). A full-replace Put would wipe
// the first set of triples. This test uses DISTINCT predicates across the two
// arrivals, so both survive under the merge; see
// TestIntegration_MergeEntity_SamePredicateReplaces for the same-predicate
// de-duplication.
func TestIntegration_MergeEntity_SecondWriteMergesTriples(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), time.Hour)
	defer cancelOperation()
	c, owner := startBatchTestComponent(ctx, t)
	defer owner.finish(ctx, t)

	const entityID = "c360.test.merge.secondwrite.entity.001"
	now := time.Now()

	// First write: phase triple (simulates Manager.Create's stamp).
	first := newSeedEntity(entityID,
		message.Triple{Subject: entityID, Predicate: "mission.state.phase", Object: "planning", Timestamp: now, Confidence: 1.0},
	)
	require.NoError(t, c.mergeEntityOnLane(ctx, first, false))
	_, firstRevision, err := c.readEntity(ctx, entityID)
	require.NoError(t, err)

	// Second write: command triple (simulates a mission-command Graphable arrival).
	second := newSeedEntity(entityID,
		message.Triple{Subject: entityID, Predicate: "mission.command.requested", Object: "launch", Timestamp: now, Confidence: 1.0},
	)
	second.MessageType = message.Type{Domain: "mission", Category: "command", Version: "v1"}
	require.NoError(t, c.mergeEntityOnLane(ctx, second, false))

	stored, storedRevision, err := c.readEntity(ctx, entityID)
	require.NoError(t, err)

	// Both triples must be present: a second write that replaced the entity
	// (a full Put) would wipe mission.state.phase.
	predicates := make(map[string]any, len(stored.Triples)) // predicate-audit:unrelated {"column":16,"surface":"go-assignment:predicates","value":"","basis":"reviewed output map populated from persisted triples"}
	for _, tr := range stored.Triples {
		predicates[tr.Predicate] = tr.Object
	}
	assert.Equal(t, "planning", predicates["mission.state.phase"], "phase triple must survive the second arrival (SemStreams gh#177)")
	assert.Equal(t, "launch", predicates["mission.command.requested"], "command triple must be present after the second arrival")

	// Metadata: latest-wins on MessageType. The entity carries no Version; the KV
	// revision is the fence, so the second arrival's commit shows as a stored
	// revision greater than the first write's.
	assert.Equal(t, "mission", stored.MessageType.Domain)
	assert.Equal(t, "command", stored.MessageType.Category)
	assert.Greater(t, storedRevision, firstRevision, "the second arrival must commit a new KV revision")
}

// TestIntegration_MergeEntity_SamePredicateReplaces: republishing the same (subject,
// predicate) must REPLACE, not accumulate. A boid publishing position snapshots would
// otherwise grow flock.position.x without bound.
func TestIntegration_MergeEntity_SamePredicateReplaces(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), time.Hour)
	defer cancelOperation()
	c, owner := startBatchTestComponent(ctx, t)
	defer owner.finish(ctx, t)

	const entityID = "c360.test.merge.samepred.entity.001"
	now := time.Now()

	for _, v := range []string{"1", "2", "3"} {
		require.NoError(t, c.mergeEntityOnLane(ctx, newSeedEntity(entityID,
			message.Triple{Subject: entityID, Predicate: "flock.position.x", Object: v, Timestamp: now, Confidence: 1.0}), false))
	}

	stored, _, err := c.readEntity(ctx, entityID)
	require.NoError(t, err)

	count := 0
	for _, tr := range stored.Triples {
		if tr.Predicate == "flock.position.x" {
			count++
		}
	}
	assert.Equal(t, 1, count, "SemStreams gh#466: same-predicate re-arrivals must not accumulate duplicate triples")

	// Reader sees the newest value: the one statement left is the last arrival's
	// (an append would serve the STALE first-written value).
	v, ok := stored.GetPropertyValue("flock.position.x")
	require.True(t, ok)
	assert.Equal(t, "3", v, "newest value wins after merge")
}

// TestIntegration_MergeEntity_MultiValuedPredicateFullSetReplace pins the
// full-set-replace contract for a multi-valued relationship predicate: a new
// flock.relation.neighbor set replaces the prior set (not a union). Producers own
// publishing the complete set per arrival.
func TestIntegration_MergeEntity_MultiValuedPredicateFullSetReplace(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), time.Hour)
	defer cancelOperation()
	c, owner := startBatchTestComponent(ctx, t)
	defer owner.finish(ctx, t)

	const entityID = "c360.test.merge.multivalue.entity.001"
	now := time.Now()

	// First arrival: neighbor set {b, c}.
	require.NoError(t, c.mergeEntityOnLane(ctx, newSeedEntity(entityID,
		message.Triple{Subject: entityID, Predicate: "flock.relation.neighbor", Object: "b", Timestamp: now, Confidence: 1.0},
		message.Triple{Subject: entityID, Predicate: "flock.relation.neighbor", Object: "c", Timestamp: now, Confidence: 1.0}), false))
	// Second arrival: neighbor set {c, d} — must fully replace the prior set.
	require.NoError(t, c.mergeEntityOnLane(ctx, newSeedEntity(entityID,
		message.Triple{Subject: entityID, Predicate: "flock.relation.neighbor", Object: "c", Timestamp: now, Confidence: 1.0},
		message.Triple{Subject: entityID, Predicate: "flock.relation.neighbor", Object: "d", Timestamp: now, Confidence: 1.0}), false))

	stored, _, err := c.readEntity(ctx, entityID)
	require.NoError(t, err)

	neighbors := map[any]bool{}
	for _, tr := range stored.Triples {
		if tr.Predicate == "flock.relation.neighbor" {
			neighbors[tr.Object] = true
		}
	}
	assert.Equal(t, map[any]bool{"c": true, "d": true}, neighbors,
		"full-set replace: the new {c,d} set replaces prior {b,c}; the prior-only member b is gone")
}

// TestIntegration_StreamIngest_DoesNotClobber drives through the stream
// lane's own steps. Seeds the entity via the atomic mutation handler shape
// (analogous to Manager.Create), then decodes a Graphable with decodeEntity
// and applies it with processIngest, the two steps the consume closure runs,
// and asserts the seeded triple survives.
//
// Why this test: TestIntegration_MergeEntity_SecondWriteMergesTriples proves
// the helper merges; this test proves the production wire actually calls the
// helper. A wire that called a replacing write would pass the helper's test
// and still clobber the seeded triple.
func TestIntegration_StreamIngest_DoesNotClobber(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), time.Hour)
	defer cancelOperation()
	c, owner := startBatchTestComponent(ctx, t)
	defer owner.finish(ctx, t)

	const entityID = "c360.test.handlemsg.gh177.entity.001"
	now := time.Now()

	// Step 1: seed the entity through the atomic mutation handler
	// path — same shape Manager.Create produces.
	seed := newSeedEntity(entityID,
		message.Triple{Subject: entityID, Predicate: "mission.state.phase", Object: "planning", Timestamp: now, Confidence: 1.0},
	)
	require.NoError(t, c.CreateEntity(ctx, seed))

	// Step 2: build a BaseMessage carrying a Graphable that stamps
	// one extra triple (mission.command.requested=launch). This is the shape
	// the mission-command processor publishes to mission.processed.entity.
	graphablePayload := &mergeTestGraphable{
		entityID: entityID,
		triples: []message.Triple{
			{Subject: entityID, Predicate: "mission.command.requested", Object: "launch", Timestamp: now, Confidence: 1.0},
		},
	}
	registerMergeTestPayload(t, c)
	baseMsg := message.NewBaseMessage(graphablePayload.Schema(), graphablePayload, "test-source")
	data, err := json.Marshal(baseMsg)
	require.NoError(t, err)

	// Step 3: decode the message and apply it as the consume closure does:
	// decodeEntity, then processIngest on a test message it settles.
	entity, err := c.decodeEntity("test.subject", data)
	require.NoError(t, err)
	msg := &keyedIngestTestMsg{}
	require.NoError(t, c.processIngest(ctx, 0, ingestWork{
		entity: entity, msg: msg, consumer: testConsumer, heartbeat: testHeartbeat,
		entityID: entityID, stream: "ENTITY", seq: 1,
	}))
	require.True(t, msg.ack.Load(), "the applied input is acknowledged")

	// Step 4: assert both triples are present. A wire that replaced the
	// entity would keep only the second arrival's triple, and the seeded
	// mission.state.phase would vanish; the merge preserves both.
	stored, _, err := c.readEntity(ctx, entityID)
	require.NoError(t, err)
	predicates := make(map[string]any, len(stored.Triples)) // predicate-audit:unrelated {"column":16,"surface":"go-assignment:predicates","value":"","basis":"reviewed output map populated from persisted triples"}
	for _, tr := range stored.Triples {
		predicates[tr.Predicate] = tr.Object
	}
	assert.Equal(t, "planning", predicates["mission.state.phase"],
		"seeded phase triple must survive a subsequent jetstream-consumer arrival (SemStreams gh#177)")
	assert.Equal(t, "launch", predicates["mission.command.requested"],
		"new Graphable's triple must also be present")
}

// TestIntegration_MergeEntity_HierarchyDoesNotDuplicate: hierarchy
// inference is deterministic per entityID; running it on every merge
// would APPEND the same edges repeatedly. Hierarchy triples are applied
// only on the first write: the lane reads the key before the inference,
// and the compare-and-set callback applies them only when it finds the
// key absent (revision 0).
//
// Setup: spin up a component with EnableHierarchy=true; call
// mergeEntityOnLane twice with the same entity ID; assert hierarchy
// triples appear exactly once in the final merged state.
func TestIntegration_MergeEntity_HierarchyDoesNotDuplicate(t *testing.T) {
	ctx, cancelOperation := context.WithTimeout(t.Context(), time.Hour)
	defer cancelOperation()
	natsClient := newFixtureClient(t, entityStream)

	cfg := DefaultConfig()
	cfg.EnableHierarchy = true
	cfgJSON, err := json.Marshal(cfg)
	require.NoError(t, err)

	comp, err := CreateGraphIngest(cfgJSON, testDependencies(t, natsClient, withAuthority("c360", "test")))
	require.NoError(t, err)
	c := comp.(*Component)
	owner := newGraphIngestTestOwner(c)
	defer owner.finish(ctx, t)
	require.NoError(t, c.Initialize())
	// Start returns once it has provisioned the buckets, built the hierarchy
	// inference and bound the consumers and handlers, so the merges need no wait
	// (as in startBatchTestComponent).
	require.NoError(t, c.Start(owner.startContext(ctx)))

	const entityID = "c360.test.merge.hier.entity.001"
	now := time.Now()

	// First merge — entity is fresh; hierarchy inference runs and stamps edges.
	first := newSeedEntity(entityID,
		message.Triple{Subject: entityID, Predicate: "robotics.state.status", Object: "armed", Timestamp: now, Confidence: 1.0},
	)
	require.NoError(t, c.mergeEntityOnLane(ctx, first, false))

	stored, _, err := c.readEntity(ctx, entityID)
	require.NoError(t, err)
	tripleCountAfterFirst := len(stored.Triples)
	require.Greater(t, tripleCountAfterFirst, 1,
		"after first merge, expected hierarchy triples to land (got %d total)", tripleCountAfterFirst)

	// Snapshot hierarchy triples (anything not the caller-supplied robotics.state.status).
	hierarchyTripleCount := 0
	for _, tr := range stored.Triples {
		if tr.Predicate != "robotics.state.status" {
			hierarchyTripleCount++
		}
	}
	require.Greater(t, hierarchyTripleCount, 0, "hierarchy edges must be stamped on first merge")

	// Second merge — same entity ID, one new caller-supplied triple
	// (distinct predicate). Running the hierarchy block again would double
	// the hierarchy triple count; the merge skips re-applying hierarchy and
	// merges predicate-level, so the count holds.
	second := newSeedEntity(entityID,
		message.Triple{Subject: entityID, Predicate: "robotics.command.requested", Object: "land", Timestamp: now, Confidence: 1.0},
	)
	require.NoError(t, c.mergeEntityOnLane(ctx, second, false))

	stored2, _, err := c.readEntity(ctx, entityID)
	require.NoError(t, err)

	// Final state: first-call payload + hierarchy + second-call payload.
	// Hierarchy count must MATCH the snapshot, not double.
	hierarchyAfterSecond := 0
	for _, tr := range stored2.Triples {
		if tr.Predicate != "robotics.state.status" && tr.Predicate != "robotics.command.requested" {
			hierarchyAfterSecond++
		}
	}
	assert.Equal(t, hierarchyTripleCount, hierarchyAfterSecond,
		"hierarchy triples must NOT duplicate on subsequent merges (SemStreams gh#177 reviewer concern 5)")
}

// TestIntegration_StreamIngest_CreateStampsUpdatedAt: an entity the stream lane
// creates is stored with the time of that write as its UpdatedAt, which
// graph.EntityState documents as when the state was last modified. The
// statement carries a timestamp years in the past, so a stored time taken from
// the statement, or left zero, falls outside the bounds taken around the write.
func TestIntegration_StreamIngest_CreateStampsUpdatedAt(t *testing.T) {
	ctx := t.Context()
	c, owner := startBatchTestComponent(ctx, t)
	defer owner.finish(ctx, t)
	registerMergeTestPayload(t, c)

	const entityID = "c360.test.handlemsg.updatedat.entity.001"
	stated := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	payload := &mergeTestGraphable{entityID: entityID, triples: []message.Triple{{
		Subject: entityID, Predicate: "test.updatedat.kind", Object: "alpha", Timestamp: stated, Confidence: 1.0,
	}}}
	data, err := json.Marshal(message.NewBaseMessage(payload.Schema(), payload, "test-source"))
	require.NoError(t, err)

	_, _, err = c.readEntity(ctx, entityID)
	require.Error(t, err, "the key is absent before the arrival, so the write is a create")

	before := time.Now()
	entity, err := c.decodeEntity("entity."+entityID, data)
	require.NoError(t, err)
	msg := &keyedIngestTestMsg{}
	require.NoError(t, c.processIngest(ctx, 0, ingestWork{
		entity: entity, msg: msg, consumer: testConsumer, heartbeat: testHeartbeat,
		entityID: entityID, stream: "ENTITY", seq: 1,
	}))
	// processIngest returns after the write and the acknowledgement, so the read below
	// follows the stored create.
	require.True(t, msg.ack.Load(), "the applied input is acknowledged")
	after := time.Now()

	stored, _, err := c.readEntity(ctx, entityID)
	require.NoError(t, err)
	assert.False(t, stored.UpdatedAt.Before(before),
		"UpdatedAt %v is before the write began at %v", stored.UpdatedAt, before)
	assert.False(t, stored.UpdatedAt.After(after),
		"UpdatedAt %v is after the write ended at %v", stored.UpdatedAt, after)
}
