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
	for _, hierarchy := range []bool{false, true} {
		t.Run(map[bool]string{false: "hierarchy off", true: "hierarchy on"}[hierarchy], func(t *testing.T) {
			f := newLateFixture(t, hierarchy)
			refuseCreateOnce(f.entities, lateEntity)
			older := lateInput(1, "entity", statement(latePredP, "carried by N", fixtureTime))
			newer := lateInput(2, "widget", statement(latePredQ, "carried by N+1", fixtureTime.Add(time.Second)))

			if got := f.settle(t, older); got != "nak" {
				t.Fatalf("N, whose write failed, settled %s, want nak", got)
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
