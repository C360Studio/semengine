package graphingest

// An input whose sequence is below its entity's applied-sequence record is applied late
// (graph-ingest-recovery, "An input older than the newest applied is applied late";
// graph-entity-writes, "A late stream input fills only what newer inputs left"). These tests drive
// processIngest over mock entity and applied-sequence buckets, so the record each input is judged
// against is the one the lane stored. The restart that produces a late input on a broker is
// TestIntegration_Settlement_NewerInputAppliedFirstAfterRestart.

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/inference"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
)

const (
	lateEntity = "acme.ops.robotics.gcs.drone.001"
	// lateEntity's three hierarchy containers, written out from the README's container rule.
	lateTypeContainer     = "acme.ops.robotics.gcs.drone.group"
	lateTaxonomyContainer = "acme.ops.robotics.gcs.group.container"
	lateSourceContainer   = "acme.ops.robotics.group.container.level"
	latePredP             = "test.state.older"
	latePredQ             = "test.state.newer"
	lateInputsTotal       = "semengine_graph_ingest_late_inputs_total"
	redeliveriesTotal     = "semengine_graph_ingest_redeliveries_dropped_total"
	staleSetsName         = "semengine_graph_ingest_stale_sets_total"
)

var lateContainers = []string{lateTypeContainer, lateTaxonomyContainer, lateSourceContainer}

// lateFixture is graph-ingest over mock entity and applied-sequence buckets, with its counters on
// registry, and hierarchy inference on when hierarchy is set, built by the production constructor
// over the production adapter.
type lateFixture struct {
	c        *Component
	entities *mockKVBucket
	guard    *mockKVBucket
	registry *metric.MetricsRegistry
}

func newLateFixture(t *testing.T, hierarchy bool) *lateFixture {
	t.Helper()
	registry := metric.NewMetricsRegistry()
	c, entities := createTestComponentWithMockKVBucket(t, withAuthority("acme", "ops"), withMetricsRegistry(registry))
	guard := newMockKVBucket()
	c.ingestGuardBucket = c.natsClient.NewKVStore(guard)
	c.ingestGuardMem = []*laneGuard{newLaneGuard(16)}
	if hierarchy {
		c.config.EnableHierarchy = true
		hi, err := inference.NewHierarchyInference(&hierarchyStore{component: c}, c.platform, c.logger)
		if err != nil {
			t.Fatalf("NewHierarchyInference: %v", err)
		}
		c.hierarchyInference = hi
	}
	return &lateFixture{c: c, entities: entities, guard: guard, registry: registry}
}

func (f *lateFixture) counter(t *testing.T, name string) float64 {
	t.Helper()
	return gatheredCounter(t, f.registry, name)
}

// lateInput is the ENTITY stream's input at seq of the first generation for lateEntity, of message
// type category, carrying statements, each stamped with the fixture source where it names none.
func lateInput(seq uint64, category string, statements ...message.Triple) ingestWork {
	entity := &graph.EntityState{
		ID:          lateEntity,
		MessageType: message.Type{Domain: "test", Category: category, Version: "v1"},
		Triples:     withTestMetadata(statements...),
	}
	return ingestWork{
		entity: entity, msg: &keyedIngestTestMsg{}, consumer: testConsumer, heartbeat: testHeartbeat,
		entityID: lateEntity, stream: "ENTITY", generation: generationFirst, seq: seq,
	}
}

// statement is lateEntity's statement of predicate with object at.
func statement(predicate string, object any, at time.Time) message.Triple {
	return message.Triple{Subject: lateEntity, Predicate: predicate, Object: object, Timestamp: at, Confidence: 1.0}
}

// stored reads lateEntity as stored, with the revision of its entry.
func (f *lateFixture) stored(t *testing.T) (graph.EntityState, uint64) {
	t.Helper()
	state, revision, err := f.c.readEntity(t.Context(), lateEntity)
	if err != nil {
		t.Fatalf("read %s: %v", lateEntity, err)
	}
	return state, revision
}

// settle runs one input through processIngest and names how it was settled. An application that
// fails returns its error, which the lane only logs, so it is not a test failure here: the settlement
// is what the test reads.
func (f *lateFixture) settle(t *testing.T, work ingestWork) string {
	t.Helper()
	_ = f.c.processIngest(t.Context(), 0, work)
	return settledAs(work.msg.(*keyedIngestTestMsg))
}

// refuseCreateOnce makes bucket refuse the first create of key with an ordinary error, which ends the
// entity's compare-and-set at once and is answered by a negative acknowledgement. Every other create
// is the bucket's own.
func refuseCreateOnce(bucket *mockKVBucket, key string) {
	var refused atomic.Bool
	bucket.createFunc = func(_ context.Context, k string, value []byte, _ ...jetstream.KVCreateOpt) (uint64, error) {
		if k == key && refused.CompareAndSwap(false, true) {
			return 0, errors.New("test: the entity bucket refuses the create once")
		}
		bucket.mu.Lock()
		defer bucket.mu.Unlock()
		if _, exists := bucket.data[k]; exists {
			return 0, jetstream.ErrKeyExists
		}
		bucket.data[k] = mockKVData{value: value, revision: 1}
		return 1, nil
	}
}

// TestFailedInputReturningAfterANewerOneIsAppliedLate holds graph-ingest-recovery's scenario "A
// failed input returns after a newer one": input N fails with an error a redelivery can outlive and is
// sent back, input N+1 of the same entity is applied before N returns, and N is then applied late. The
// entity holds both inputs' statements, its message type is N+1's, and N counts once as a late input,
// not as a dropped redelivery. With hierarchy inference on, N's failure is its own entity write, after
// its containers were born.
func TestFailedInputReturningAfterANewerOneIsAppliedLate(t *testing.T) {
	hierarchyCases(t, func(t *testing.T, hierarchy bool) {
		f := newLateFixture(t, hierarchy)
		refuseCreateOnce(f.entities, lateEntity)
		older := lateInput(1, "entity", statement(latePredP, "carried by N", fixtureTime))
		newer := lateInput(2, "widget", statement(latePredQ, "carried by N+1", fixtureTime.Add(time.Second)))

		if got := f.settle(t, older); got != "nak after 5s" {
			t.Fatalf("N, whose write failed, settled %s, want nak after 5s", got)
		}
		if got := f.settle(t, newer); got != "ack" {
			t.Fatalf("N+1 settled %s, want ack", got)
		}
		returned := lateInput(1, "entity", statement(latePredP, "carried by N", fixtureTime))
		if got := f.settle(t, returned); got != "ack" {
			t.Fatalf("N, returned after N+1, settled %s, want ack", got)
		}

		state, _ := f.stored(t)
		if got := objectsOf(state, latePredP); len(got) != 1 || got[0] != "carried by N" {
			t.Errorf("%s = %v, want [carried by N]: N must be applied late", latePredP, got)
		}
		if got := objectsOf(state, latePredQ); len(got) != 1 || got[0] != "carried by N+1" {
			t.Errorf("%s = %v, want [carried by N+1]", latePredQ, got)
		}
		if state.MessageType != newer.entity.MessageType {
			t.Errorf("message type = %v, want N+1's %v", state.MessageType, newer.entity.MessageType)
		}
		if got := f.counter(t, lateInputsTotal); got != 1 {
			t.Errorf("late inputs = %v, want 1", got)
		}
		if got := f.counter(t, redeliveriesTotal); got != 0 {
			t.Errorf("redeliveries dropped = %v, want 0", got)
		}
	})
}

// objectsOf returns the objects of entity's statements of predicate, in stored order.
func objectsOf(entity graph.EntityState, predicate string) []any {
	var objects []any
	for _, triple := range entity.Triples {
		if triple.Predicate == predicate {
			objects = append(objects, triple.Object)
		}
	}
	return objects
}

// hierarchyCases runs body with hierarchy inference off and on.
func hierarchyCases(t *testing.T, body func(t *testing.T, hierarchy bool)) {
	for _, hierarchy := range []bool{false, true} {
		t.Run(map[bool]string{false: "hierarchy off", true: "hierarchy on"}[hierarchy], func(t *testing.T) {
			body(t, hierarchy)
		})
	}
}

// storedRecord reads lateEntity's applied-sequence record from the guard bucket.
func (f *lateFixture) storedRecord(t *testing.T) guardRecord {
	t.Helper()
	entry, err := f.guard.Get(t.Context(), guardKey(lateEntity, "ENTITY"))
	if err != nil {
		t.Fatalf("read the applied-sequence record: %v", err)
	}
	record, ok := decodeGuardRecord(entry.Value())
	if !ok {
		t.Fatalf("the applied-sequence record holds %d bytes", len(entry.Value()))
	}
	return record
}

// applyInOrder delivers each input and fails the test unless it is acknowledged.
func (f *lateFixture) applyInOrder(t *testing.T, inputs ...ingestWork) {
	t.Helper()
	for _, work := range inputs {
		if got := f.settle(t, work); got != "ack" {
			t.Fatalf("seq %d settled %s, want ack", work.seq, got)
		}
	}
}

// TestNewestInputRedeliveryReadsNothing holds the scenario "Redelivery of the newest applied
// input": the input that last moved the record, delivered again, is acknowledged without reading
// the entity, changes nothing, and counts once as a dropped redelivery, judged from the lane's
// cache and from the stored record. Its statement here is newer than the stored one, so a read
// and a replace would change the entity.
func TestNewestInputRedeliveryReadsNothing(t *testing.T) {
	hierarchyCases(t, func(t *testing.T, hierarchy bool) {
		f := newLateFixture(t, hierarchy)
		f.applyInOrder(t,
			lateInput(1, "entity", statement(latePredP, "p", fixtureTime)),
			lateInput(2, "entity", statement(latePredQ, "q", fixtureTime.Add(time.Second))))
		_, revision := f.stored(t)

		var reads atomic.Int32
		f.entities.getFunc = func(context.Context, string) (jetstream.KeyValueEntry, error) {
			reads.Add(1)
			return nil, errors.New("test: the entity must not be read")
		}
		redelivery := func() ingestWork {
			return lateInput(2, "widget", statement(latePredQ, "changed", fixtureTime.Add(time.Hour)))
		}
		if got := f.settle(t, redelivery()); got != "ack" {
			t.Errorf("the redelivery judged from the cache settled %s, want ack", got)
		}
		f.c.ingestGuardMem = []*laneGuard{newLaneGuard(16)} // the next judgement reads the stored record
		if got := f.settle(t, redelivery()); got != "ack" {
			t.Errorf("the redelivery judged from the stored record settled %s, want ack", got)
		}
		f.entities.getFunc = nil

		if got := reads.Load(); got != 0 {
			t.Errorf("the entity bucket was read %d times, want 0", got)
		}
		state, after := f.stored(t)
		if after != revision || state.MessageType.Category != "entity" {
			t.Errorf("entity at revision %d of type %v, want revision %d unchanged", after, state.MessageType, revision)
		}
		if got := objectsOf(state, latePredQ); len(got) != 1 || got[0] != "q" {
			t.Errorf("%s = %v, want [q]", latePredQ, got)
		}
		if got := f.counter(t, redeliveriesTotal); got != 2 {
			t.Errorf("redeliveries dropped = %v, want 2", got)
		}
		if got := f.counter(t, lateInputsTotal); got != 0 {
			t.Errorf("late inputs = %v, want 0", got)
		}
	})
}

// TestLateInputForDeletedEntityIsDropped holds the scenario "A late input for a deleted entity":
// an input below the record whose entity was deleted after a newer input applied is acknowledged,
// does not create the entity, writes no hierarchy container, adds no error to Health's count, and
// counts once as a dropped redelivery, not as a late input. The record stays at the newer input.
func TestLateInputForDeletedEntityIsDropped(t *testing.T) {
	hierarchyCases(t, func(t *testing.T, hierarchy bool) {
		f := newLateFixture(t, hierarchy)
		f.applyInOrder(t,
			lateInput(1, "entity", statement(latePredP, "p", fixtureTime)),
			lateInput(2, "entity", statement(latePredQ, "q", fixtureTime.Add(time.Second))))
		for _, key := range append([]string{lateEntity}, lateContainers...) {
			if err := f.entities.Delete(t.Context(), key); err != nil {
				t.Fatalf("delete %s: %v", key, err)
			}
		}
		errorsBefore := f.c.Health().ErrorCount

		if got := f.settle(t, lateInput(1, "entity", statement(latePredP, "p", fixtureTime))); got != "ack" {
			t.Errorf("the late input settled %s, want ack", got)
		}
		if got := keyCount(f.entities); got != 0 {
			t.Errorf("the entity bucket holds %d keys after the late input, want 0", got)
		}
		if got := f.counter(t, redeliveriesTotal); got != 1 {
			t.Errorf("redeliveries dropped = %v, want 1", got)
		}
		if got := f.counter(t, lateInputsTotal); got != 0 {
			t.Errorf("late inputs = %v, want 0", got)
		}
		if got := f.c.Health().ErrorCount - errorsBefore; got != 0 {
			t.Errorf("Health's error count rose by %d, want 0", got)
		}
		if got := f.storedRecord(t); got.seq != 2 {
			t.Errorf("record at seq %d, want 2", got.seq)
		}
	})
}

// TestLateInputFillsOnlyWhatNewerInputsLeft holds graph-entity-writes, "A late stream input fills
// only what newer inputs left", and graph-ingest-recovery's "An older input after a newer one":
// input 2 applies first, then input 1 is applied late. Of input 1's sets, one the stored entity
// lacks is stored; one at the same time as the stored set keeps the stored set and is not counted;
// one older than the stored set is left out and counted on stale_sets_total. The entity keeps input
// 2's message type and storage reference (none), the record stays at 2, and the readiness view
// keeps input 2's delivery time.
func TestLateInputFillsOnlyWhatNewerInputsLeft(t *testing.T) {
	const (
		predEqual   = "test.state.equal"
		predOverlap = "test.state.overlap"
	)
	hierarchyCases(t, func(t *testing.T, hierarchy bool) {
		f := newLateFixture(t, hierarchy)
		newer := lateInput(2, "widget",
			statement(latePredQ, "q from 2", fixtureTime.Add(2*time.Second)),
			statement(predEqual, "equal from 2", fixtureTime),
			statement(predOverlap, "overlap from 2", fixtureTime.Add(3*time.Second)))
		newerDelivered := fixtureTime.Add(time.Minute)
		newer.deliveredAt = newerDelivered
		f.applyInOrder(t, newer)
		staleBefore := f.counter(t, staleSetsName)

		older := lateInput(1, "entity",
			statement(latePredP, "p from 1", fixtureTime),
			statement(predEqual, "equal from 1", fixtureTime),
			statement(predOverlap, "overlap from 1", fixtureTime.Add(time.Second)))
		older.entity.StorageRef = &message.StorageReference{StorageInstance: "store", Key: "ref-from-1"}
		older.deliveredAt = fixtureTime.Add(30 * time.Second)
		if got := f.settle(t, older); got != "ack" {
			t.Fatalf("the late input settled %s, want ack", got)
		}

		state, _ := f.stored(t)
		for predicate, want := range map[string]string{
			latePredP:   "p from 1",
			latePredQ:   "q from 2",
			predEqual:   "equal from 2",
			predOverlap: "overlap from 2",
		} {
			if got := objectsOf(state, predicate); len(got) != 1 || got[0] != want {
				t.Errorf("%s = %v, want [%s]", predicate, got, want)
			}
		}
		if state.MessageType != newer.entity.MessageType {
			t.Errorf("message type = %v, want input 2's %v", state.MessageType, newer.entity.MessageType)
		}
		if state.StorageRef != nil {
			t.Errorf("storage reference = %+v, want input 2's, none", state.StorageRef)
		}
		if got := f.counter(t, staleSetsName) - staleBefore; got != 1 {
			t.Errorf("stale sets rose by %v, want 1 (the older set; the equal-time set is not counted)", got)
		}
		if got := f.counter(t, lateInputsTotal); got != 1 {
			t.Errorf("late inputs = %v, want 1", got)
		}
		if got := f.counter(t, redeliveriesTotal); got != 0 {
			t.Errorf("redeliveries dropped = %v, want 0", got)
		}
		if got := f.storedRecord(t); got.seq != 2 {
			t.Errorf("record at seq %d, want 2", got.seq)
		}
		if got, _ := f.c.lastAppliedAt.Load().(time.Time); !got.Equal(newerDelivered) {
			t.Errorf("readiness view's newest applied time = %v, want input 2's %v", got, newerDelivered)
		}
	})
}

// TestLateExactRedeliveryWritesNothing holds the scenario "An exact redelivery": input 1, delivered
// again after input 2 applied, is equal to the input that last wrote its set, and the entity has an
// indexing profile, so nothing is written, the entity keeps its revision, and nothing is counted as
// a set not applied. It still counts as a late input.
func TestLateExactRedeliveryWritesNothing(t *testing.T) {
	hierarchyCases(t, func(t *testing.T, hierarchy bool) {
		f := newLateFixture(t, hierarchy)
		f.applyInOrder(t,
			lateInput(1, "entity", statement(latePredP, "p", fixtureTime)),
			lateInput(2, "widget", statement(latePredQ, "q", fixtureTime.Add(time.Second))))
		state, revision := f.stored(t)
		if !hasIndexingProfileTriple(&state) {
			t.Fatal("the entity has no indexing profile; this test needs one")
		}
		staleBefore := f.counter(t, staleSetsName)

		if got := f.settle(t, lateInput(1, "entity", statement(latePredP, "p", fixtureTime))); got != "ack" {
			t.Fatalf("the late input settled %s, want ack", got)
		}
		if _, after := f.stored(t); after != revision {
			t.Errorf("entity at revision %d, want %d unchanged", after, revision)
		}
		if got := f.counter(t, staleSetsName) - staleBefore; got != 0 {
			t.Errorf("stale sets rose by %v, want 0", got)
		}
		if got := f.counter(t, lateInputsTotal); got != 1 {
			t.Errorf("late inputs = %v, want 1", got)
		}
	})
}
