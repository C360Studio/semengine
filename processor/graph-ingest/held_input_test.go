package graphingest

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// heldEntity is the entity whose inputs the held-input tests send back and hold.
const heldEntity = "acme.ops.test.system.widget.held"

// heldAckWait is the acknowledgement wait of the held-input tests' consumer, and so the delay a
// held input asks for.
const heldAckWait = 2 * time.Second

// heldInput is input seq for id carrying one statement of predicate, delivered as msg, from a
// consumer that allows three deliveries.
func heldInput(id string, seq uint64, predicate string, msg *keyedIngestTestMsg) ingestWork {
	return ingestWork{
		entity: &graph.EntityState{ID: id, MessageType: testEntityType(), Triples: withTestMetadata(message.Triple{
			Subject: id, Predicate: predicate, Object: "applied", Timestamp: fixtureTime, Confidence: 1.0,
		})},
		msg:       msg,
		consumer:  natsclient.StreamConsumerConfig{StreamName: "ENTITY", AckWait: heldAckWait, MaxDeliver: 3},
		heartbeat: heldAckWait / 4,
		entityID:  id,
		stream:    "ENTITY",
		seq:       seq,
	}
}

// storedPredicates returns the sorted test.state predicates of the entity bucket holds for id, or
// none; the indexing-profile statement a write stamps is left out.
func storedPredicates(t *testing.T, bucket *mockKVBucket, id string) []string {
	t.Helper()
	bucket.mu.Lock()
	data, ok := bucket.data[id]
	bucket.mu.Unlock()
	if !ok {
		return nil
	}
	var stored graph.EntityState
	if err := json.Unmarshal(data.value, &stored); err != nil {
		t.Fatalf("decode the stored entity: %v", err)
	}
	var predicates []string
	for _, triple := range stored.Triples {
		if strings.HasPrefix(triple.Predicate, "test.state.") {
			predicates = append(predicates, triple.Predicate)
		}
	}
	slices.Sort(predicates)
	return predicates
}

// failGuardReadsOf makes the applied-sequence bucket fail the first n reads of id's record, and
// answer the rest from what it stores.
func failGuardReadsOf(guard *mockKVBucket, id string, n int32) {
	var reads atomic.Int32
	guard.getFunc = func(_ context.Context, key string) (jetstream.KeyValueEntry, error) {
		if key == guardKey(id, "ENTITY") && reads.Add(1) <= n {
			return nil, errors.New("test: the applied-sequence bucket is unavailable")
		}
		guard.mu.Lock()
		defer guard.mu.Unlock()
		if data, ok := guard.data[key]; ok {
			return &mockKVEntry{data: data.value, revision: data.revision, key: key}, nil
		}
		return nil, jetstream.ErrKeyNotFound
	}
}

// submitAndSettle hands work to the component's one lane and waits until the lane is idle again,
// so the input has been settled, or left unsettled, when it returns.
func submitAndSettle(t *testing.T, c *Component, work ingestWork) {
	t.Helper()
	if err := c.ingestPool.SubmitBlocking(t.Context(), work.entityID, work); err != nil {
		t.Fatalf("submit input %d of %s: %v", work.seq, work.entityID, err)
	}
	synctest.Wait()
}

// requireHeld fails unless msg was negatively acknowledged with a requested delay of the
// consumer's acknowledgement wait.
func requireHeld(t *testing.T, name string, msg *keyedIngestTestMsg) {
	t.Helper()
	if got := settledAs(msg); got != "nak" {
		t.Errorf("%s was settled %s, want held (nak)", name, got)
		return
	}
	if got := time.Duration(msg.nakDelay.Load()); got != heldAckWait {
		t.Errorf("%s was sent back with a requested delay of %v, want the consumer's AckWait %v", name, got, heldAckWait)
	}
}

// TestFailedInputIsNotOvertaken holds graph-ingest-recovery, "A failed input is not overtaken" and
// "A held input keeps its place". Input N of an entity fails once with a retryable error while N+1
// and N+2, each carrying another predicate, are queued on the same lane. Neither is applied while N
// is unsettled; once N comes back and applies, N+2 coming back before N+1 is held again. In the end
// the entity holds all three predicates, and no input was dropped as a redelivery.
func TestFailedInputIsNotOvertaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, entities, guard, _ := interruptedWorkComponent(t)
		failGuardReadsOf(guard, heldEntity, 1)
		droppedBefore := testutil.ToFloat64(c.redeliveriesDropped)
		heldBefore := testutil.ToFloat64(c.inputsHeld)

		n1, a1, b1 := &keyedIngestTestMsg{}, &keyedIngestTestMsg{}, &keyedIngestTestMsg{}
		submitAndSettle(t, c, heldInput(heldEntity, 1, "test.state.alpha", n1))
		submitAndSettle(t, c, heldInput(heldEntity, 2, "test.state.beta", a1))
		submitAndSettle(t, c, heldInput(heldEntity, 3, "test.state.gamma", b1))
		if got := settledAs(n1); got != "nak" {
			t.Errorf("the failed input N was settled %s, want nak", got)
		}
		requireHeld(t, "N+1", a1)
		requireHeld(t, "N+2", b1)
		if got := storedPredicates(t, entities, heldEntity); len(got) != 0 {
			t.Errorf("stored predicates while N is unsettled = %v, want none", got)
		}

		n2 := &keyedIngestTestMsg{delivered: 2}
		submitAndSettle(t, c, heldInput(heldEntity, 1, "test.state.alpha", n2))
		if got := settledAs(n2); got != "ack" {
			t.Errorf("N delivered again was settled %s, want ack", got)
		}

		b2 := &keyedIngestTestMsg{delivered: 2}
		submitAndSettle(t, c, heldInput(heldEntity, 3, "test.state.gamma", b2))
		requireHeld(t, "N+2 delivered before N+1", b2)

		a2 := &keyedIngestTestMsg{delivered: 2}
		submitAndSettle(t, c, heldInput(heldEntity, 2, "test.state.beta", a2))
		if got := settledAs(a2); got != "ack" {
			t.Errorf("N+1 delivered again was settled %s, want ack", got)
		}
		b3 := &keyedIngestTestMsg{delivered: 3}
		submitAndSettle(t, c, heldInput(heldEntity, 3, "test.state.gamma", b3))
		if got := settledAs(b3); got != "ack" {
			t.Errorf("N+2 delivered a third time was settled %s, want ack", got)
		}

		want := []string{"test.state.alpha", "test.state.beta", "test.state.gamma"}
		if got := storedPredicates(t, entities, heldEntity); !slices.Equal(got, want) {
			t.Errorf("stored predicates = %v, want %v", got, want)
		}
		if got := testutil.ToFloat64(c.redeliveriesDropped) - droppedBefore; got != 0 {
			t.Errorf("inputs dropped as redeliveries = %v, want 0", got)
		}
		if got := testutil.ToFloat64(c.inputsHeld) - heldBefore; got != 3 {
			t.Errorf("inputs held = %v, want 3", got)
		}
	})
}

// failEntityReadsOf makes the entity bucket fail the first n reads of id with a transient error,
// and answer the rest from what it stores. The component's entity store retries nothing, so one
// failed read fails the input's application with a retryable error.
func failEntityReadsOf(c *Component, entities *mockKVBucket, id string, n int32) {
	var reads atomic.Int32
	entities.getFunc = func(_ context.Context, key string) (jetstream.KeyValueEntry, error) {
		if key == id && reads.Add(1) <= n {
			return nil, errs.WrapTransient(errors.New("test: the entity bucket is unavailable"), "test", "entityGet", "bucket unavailable")
		}
		entities.mu.Lock()
		defer entities.mu.Unlock()
		if data, ok := entities.data[key]; ok {
			return &mockKVEntry{data: data.value, revision: data.revision, key: key}, nil
		}
		return nil, jetstream.ErrKeyNotFound
	}
	c.entityBucket = c.natsClient.NewKVStore(entities, func(options *natsclient.KVOptions) {
		options.MaxRetries = 0
	})
}

// TestEverySendBackPathHoldsTheInputsBehindIt holds graph-ingest-recovery, "Every send-back path
// holds the inputs behind it": whichever way input N of an entity is sent back unapplied, input N+1
// of the same entity, stream and generation is held, not applied, until N comes back and applies.
// The stamp failure comes after N's entity write, so N's statement is stored, and still N+1 waits.
func TestEverySendBackPathHoldsTheInputsBehindIt(t *testing.T) {
	cases := []struct {
		name string
		// arrange makes N's first delivery fail, through the buckets or n's message.
		arrange func(c *Component, entities, guard *mockKVBucket, n *keyedIngestTestMsg)
		// settled is how N's first delivery is settled: "nak", or "none" when it is left unsettled.
		settled string
		// written is whether N's statement is stored after its first delivery.
		written bool
	}{
		{
			name: "guard read fails",
			arrange: func(_ *Component, _, guard *mockKVBucket, _ *keyedIngestTestMsg) {
				failGuardReadsOf(guard, heldEntity, 1)
			},
			settled: "nak",
		},
		{
			name: "entity write fails with a retryable error",
			arrange: func(c *Component, entities, _ *mockKVBucket, _ *keyedIngestTestMsg) {
				failEntityReadsOf(c, entities, heldEntity, 1)
			},
			settled: "nak",
		},
		{
			name: "stamp fails after the write",
			arrange: func(_ *Component, _, guard *mockKVBucket, _ *keyedIngestTestMsg) {
				var puts atomic.Int32
				guard.putFunc = func(_ context.Context, key string, value []byte) (uint64, error) {
					if puts.Add(1) == 1 {
						return 0, errors.New("test: the applied-sequence bucket refuses the stamp")
					}
					guard.mu.Lock()
					defer guard.mu.Unlock()
					revision := guard.data[key].revision + 1
					guard.data[key] = mockKVData{value: value, revision: revision}
					return revision, nil
				}
			},
			settled: "nak",
			written: true,
		},
		{
			name: "application interrupted",
			arrange: func(_ *Component, _, guard *mockKVBucket, _ *keyedIngestTestMsg) {
				var reads atomic.Int32
				guard.getFunc = func(_ context.Context, key string) (jetstream.KeyValueEntry, error) {
					if key == guardKey(heldEntity, "ENTITY") && reads.Add(1) == 1 {
						panic("test: the application panics")
					}
					return nil, jetstream.ErrKeyNotFound
				}
			},
			settled: "none",
		},
		{
			name: "pool recovers a panic",
			arrange: func(_ *Component, _, _ *mockKVBucket, n *keyedIngestTestMsg) {
				n.metadataPanics = true
			},
			settled: "nak",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, entities, guard, _ := interruptedWorkComponent(t)
				n1, a1 := &keyedIngestTestMsg{}, &keyedIngestTestMsg{}
				tc.arrange(c, entities, guard, n1)

				submitAndSettle(t, c, heldInput(heldEntity, 1, "test.state.alpha", n1))
				if got := settledAs(n1); got != tc.settled {
					t.Errorf("N was settled %s, want %s", got, tc.settled)
				}
				var wantStored []string
				if tc.written {
					wantStored = []string{"test.state.alpha"}
				}
				if got := storedPredicates(t, entities, heldEntity); !slices.Equal(got, wantStored) {
					t.Errorf("stored predicates after N's first delivery = %v, want %v", got, wantStored)
				}

				submitAndSettle(t, c, heldInput(heldEntity, 2, "test.state.beta", a1))
				requireHeld(t, "N+1", a1)
				if got := storedPredicates(t, entities, heldEntity); !slices.Equal(got, wantStored) {
					t.Errorf("stored predicates after N+1 was held = %v, want %v", got, wantStored)
				}

				n2 := &keyedIngestTestMsg{delivered: 2}
				submitAndSettle(t, c, heldInput(heldEntity, 1, "test.state.alpha", n2))
				if got := settledAs(n2); got != "ack" {
					t.Errorf("N delivered again was settled %s, want ack", got)
				}
				a2 := &keyedIngestTestMsg{delivered: 2}
				submitAndSettle(t, c, heldInput(heldEntity, 2, "test.state.beta", a2))
				if got := settledAs(a2); got != "ack" {
					t.Errorf("N+1 delivered again was settled %s, want ack", got)
				}
				want := []string{"test.state.alpha", "test.state.beta"}
				if got := storedPredicates(t, entities, heldEntity); !slices.Equal(got, want) {
					t.Errorf("stored predicates = %v, want %v", got, want)
				}
			})
		})
	}
}

// TestLastDeliveryNoLongerHolds holds graph-ingest-recovery, "An input sent back on its last
// delivery" and "A held input is parked after its last delivery". The server delivers an input
// sent back on its last delivery no more (TestIntegration_LastDeliveryIsParkedAndRecorded), so it
// holds nothing behind it: whether it failed itself, or was held.
func TestLastDeliveryNoLongerHolds(t *testing.T) {
	t.Run("a failed input", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c, entities, guard, _ := interruptedWorkComponent(t)
			failGuardReadsOf(guard, heldEntity, 1)
			heldBefore := testutil.ToFloat64(c.inputsHeld)

			last := &keyedIngestTestMsg{delivered: 3}
			submitAndSettle(t, c, heldInput(heldEntity, 1, "test.state.alpha", last))
			if got := settledAs(last); got != "nak" {
				t.Errorf("N on its last delivery was settled %s, want nak", got)
			}
			next := &keyedIngestTestMsg{}
			submitAndSettle(t, c, heldInput(heldEntity, 2, "test.state.beta", next))
			if got := settledAs(next); got != "ack" {
				t.Errorf("N+1 after N's last delivery was settled %s, want ack", got)
			}
			if got := storedPredicates(t, entities, heldEntity); !slices.Equal(got, []string{"test.state.beta"}) {
				t.Errorf("stored predicates = %v, want [test.state.beta]", got)
			}
			if got := testutil.ToFloat64(c.inputsHeld) - heldBefore; got != 0 {
				t.Errorf("inputs held = %v, want 0", got)
			}
		})
	})
	t.Run("a held input", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c, entities, guard, _ := interruptedWorkComponent(t)
			failGuardReadsOf(guard, heldEntity, 1)
			droppedBefore := testutil.ToFloat64(c.redeliveriesDropped)

			n1 := &keyedIngestTestMsg{}
			submitAndSettle(t, c, heldInput(heldEntity, 1, "test.state.alpha", n1))
			// N+1 reaches its last delivery while N is still unsettled: it is sent back, to be
			// parked by the server, although it never failed itself.
			aLast := &keyedIngestTestMsg{delivered: 3}
			submitAndSettle(t, c, heldInput(heldEntity, 2, "test.state.beta", aLast))
			requireHeld(t, "N+1 on its last delivery", aLast)
			b1 := &keyedIngestTestMsg{}
			submitAndSettle(t, c, heldInput(heldEntity, 3, "test.state.gamma", b1))
			requireHeld(t, "N+2", b1)

			n2 := &keyedIngestTestMsg{delivered: 2}
			submitAndSettle(t, c, heldInput(heldEntity, 1, "test.state.alpha", n2))
			if got := settledAs(n2); got != "ack" {
				t.Errorf("N delivered again was settled %s, want ack", got)
			}
			// N+1 is parked, so N+2 no longer waits behind it.
			b2 := &keyedIngestTestMsg{delivered: 2}
			submitAndSettle(t, c, heldInput(heldEntity, 3, "test.state.gamma", b2))
			if got := settledAs(b2); got != "ack" {
				t.Errorf("N+2 after N+1's last delivery was settled %s, want ack", got)
			}
			want := []string{"test.state.alpha", "test.state.gamma"}
			if got := storedPredicates(t, entities, heldEntity); !slices.Equal(got, want) {
				t.Errorf("stored predicates = %v, want %v: the parked N+1 is not applied", got, want)
			}
			if got := testutil.ToFloat64(c.redeliveriesDropped) - droppedBefore; got != 0 {
				t.Errorf("inputs dropped as redeliveries = %v, want 0", got)
			}
		})
	})
}

// TestHoldIsPerEntityStreamAndGeneration holds that only inputs of the unsettled input's own
// entity, stream and generation wait behind it: another entity on the same lane, and the same
// entity from another stream generation, are applied without waiting.
func TestHoldIsPerEntityStreamAndGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, entities, guard, _ := interruptedWorkComponent(t)
		failGuardReadsOf(guard, heldEntity, 1)

		n1 := &keyedIngestTestMsg{}
		submitAndSettle(t, c, heldInput(heldEntity, 1, "test.state.alpha", n1))
		if got := settledAs(n1); got != "nak" {
			t.Fatalf("N was settled %s, want nak", got)
		}

		other := &keyedIngestTestMsg{}
		submitAndSettle(t, c, heldInput(nextEntity, 2, "test.state.beta", other))
		if got := settledAs(other); got != "ack" {
			t.Errorf("another entity's input on the same lane was settled %s, want ack", got)
		}
		if got := storedPredicates(t, entities, nextEntity); !slices.Equal(got, []string{"test.state.beta"}) {
			t.Errorf("another entity's stored predicates = %v, want [test.state.beta]", got)
		}

		newGeneration := &keyedIngestTestMsg{}
		work := heldInput(heldEntity, 3, "test.state.gamma", newGeneration)
		work.generation = 7
		submitAndSettle(t, c, work)
		if got := settledAs(newGeneration); got != "ack" {
			t.Errorf("the entity's input from another stream generation was settled %s, want ack", got)
		}
	})
}
