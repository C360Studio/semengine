package graphingest

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
)

// Requirement: graph-ingest-recovery/An input older than the newest applied is applied late, and
// graph-entity-writes/A late stream input fills only what newer inputs left
//
// A stream's inputs for two entities are delivered in any order, some more than once, through
// processIngest and the stored applied-sequence record. Whatever the order, each entity's
// (predicate, source) sets must equal what applying its inputs once each in stream order leaves.
// Every set carries a statement time no other set of its key carries, so in-order application keeps,
// for each key, the set with the latest time: the oracle below, written from the requirement, not
// from graph-ingest's code. The record must end at each entity's newest sequence, and the counters
// must match a model of the record: a delivery above it moves it, one equal to it is dropped, one
// below it is applied late. Message type and the stamps graph-ingest adds at birth (profile,
// hierarchy) are outside the oracle.

// propEntities are the two entities a history's inputs are for.
var propEntities = []string{"acme.ops.robotics.gcs.drone.001", "acme.ops.robotics.gcs.drone.002"}

// propKey is one (predicate, source) set of an entity.
type propKey struct{ predicate, source string }

var propKeys = []propKey{
	{"test.state.alpha", "source-a"}, {"test.state.alpha", "source-b"},
	{"test.state.beta", "source-a"}, {"test.state.gamma", "source-b"},
}

// propSet is one set an input carries: its statements' objects, the latest at time at, in seconds
// after fixtureTime; a second statement, when there is one, is a millisecond earlier.
type propSet struct {
	key     propKey
	objects []string
	at      int
}

// propInput is one stream input: the entity it is for, by index into propEntities, and its sets.
// Its sequence is its index in the history plus one.
type propInput struct {
	entity int
	sets   []propSet
}

// propHistory is a stream's inputs, the order they are delivered in (indexes into inputs, every
// input at least once, some more than once), the lane cache's capacity, and whether hierarchy
// inference is on.
type propHistory struct {
	inputs    []propInput
	delivered []int
	capacity  int
	hierarchy bool
}

// work is input i of h as the lane receives it.
func (h propHistory) work(i int) ingestWork {
	in := h.inputs[i]
	id := propEntities[in.entity]
	var statements []message.Triple
	for _, set := range in.sets {
		at := fixtureTime.Add(time.Duration(set.at) * time.Second)
		for n, object := range set.objects {
			statements = append(statements, message.Triple{
				Subject: id, Predicate: set.key.predicate, Source: set.key.source, Object: object,
				Timestamp: at.Add(-time.Duration(n) * time.Millisecond), Confidence: 1.0,
			})
		}
	}
	return ingestWork{
		entity: &graph.EntityState{
			ID:          id,
			MessageType: message.Type{Domain: "test", Category: []string{"entity", "widget"}[i%2], Version: "v1"},
			Triples:     statements,
		},
		msg: &keyedIngestTestMsg{}, consumer: testConsumer, heartbeat: testHeartbeat,
		entityID: id, stream: "ENTITY", generation: generationFirst, seq: uint64(i + 1),
	}
}

// failer is what the check reports a failure through: a *testing.T for a named witness, a *rapid.T
// in the generated run.
type failer interface {
	Helper()
	Fatalf(format string, args ...any)
}

// checkLateHistory delivers h to a fresh graph-ingest and compares what it stored with the oracle.
// t builds the component; ft reports a failure.
func checkLateHistory(t *testing.T, ft failer, h propHistory) {
	ft.Helper()
	f := newLateFixture(t, h.hierarchy)
	f.c.ingestGuardMem = []*laneGuard{newLaneGuard(h.capacity)}

	// The record model: the newest sequence applied per entity, and what each delivery is.
	record := map[int]uint64{}
	var wantLate, wantDropped float64
	for _, i := range h.delivered {
		work := h.work(i)
		switch entity := h.inputs[i].entity; {
		case work.seq > record[entity]:
			record[entity] = work.seq
		case work.seq == record[entity]:
			wantDropped++
		default:
			wantLate++
		}
		if got := f.settle(t, work); got != "ack" {
			ft.Fatalf("delivery of seq %d settled %s, want ack", work.seq, got)
		}
	}

	// The oracle: per entity and key, the set with the latest time among the inputs that carry it.
	want := map[int]map[propKey]propSet{}
	for _, in := range h.inputs {
		if want[in.entity] == nil {
			want[in.entity] = map[propKey]propSet{}
		}
		for _, set := range in.sets {
			if cur, ok := want[in.entity][set.key]; !ok || set.at > cur.at {
				want[in.entity][set.key] = set
			}
		}
	}
	for entity, sets := range want {
		id := propEntities[entity]
		state, _, err := f.c.readEntity(t.Context(), id)
		if err != nil {
			ft.Fatalf("read %s: %v", id, err)
		}
		got := map[propKey][]string{}
		for _, s := range state.Triples {
			key := propKey{s.Predicate, s.Source}
			if slices.Contains(propKeys, key) {
				got[key] = append(got[key], fmt.Sprint(s.Object))
			}
		}
		for _, key := range propKeys {
			set, carried := sets[key]
			wantObjects := slices.Sorted(slices.Values(set.objects))
			gotObjects := slices.Sorted(slices.Values(got[key]))
			if !carried {
				wantObjects = nil
			}
			if !slices.Equal(gotObjects, wantObjects) {
				ft.Fatalf("%s %v = %v, want %v (in-order application)", id, key, gotObjects, wantObjects)
			}
		}
		entry, err := f.guard.Get(t.Context(), guardKey(id, "ENTITY"))
		if err != nil {
			ft.Fatalf("read %s's record: %v", id, err)
		}
		if stored, ok := decodeGuardRecord(entry.Value()); !ok || stored.seq != record[entity] {
			ft.Fatalf("%s's record at seq %d, want %d, its newest input", id, stored.seq, record[entity])
		}
	}
	if got := f.counter(t, lateInputsTotal); got != wantLate {
		ft.Fatalf("late inputs = %v, want %v", got, wantLate)
	}
	if got := f.counter(t, redeliveriesTotal); got != wantDropped {
		ft.Fatalf("redeliveries dropped = %v, want %v", got, wantDropped)
	}
}

// set is a propSet of key with one object per name, at at.
func set(key propKey, at int, objects ...string) propSet {
	return propSet{key: key, objects: objects, at: at}
}

// TestPropLateInputsMatchInOrderApplication runs the named witnesses first, so the cases that must
// be covered are reached every run whatever the draw, then the generated histories.
func TestPropLateInputsMatchInOrderApplication(t *testing.T) {
	alphaA, alphaB, beta, gamma := propKeys[0], propKeys[1], propKeys[2], propKeys[3]
	witnesses := map[string]propHistory{
		// Seq 2 overtakes seq 1: seq 1's key no newer input carried is filled in late.
		"overtake fills a missing set": {
			inputs: []propInput{
				{0, []propSet{set(alphaA, 1, "a1")}},
				{0, []propSet{set(beta, 2, "b2")}},
			},
			delivered: []int{1, 0}, capacity: 16,
		},
		// The late input's set is older than the stored one: left out. Its other set is newer than
		// the stored one by time though older by sequence: applied.
		"late sets older and newer by time": {
			inputs: []propInput{
				{0, []propSet{set(alphaA, 1, "a1"), set(gamma, 5, "g1", "g1b")}},
				{0, []propSet{set(alphaA, 3, "a2"), set(gamma, 4, "g2")}},
			},
			delivered: []int{1, 0}, capacity: 16, hierarchy: true,
		},
		// The newest input delivered again is dropped; an older one delivered twice is late twice.
		"repeated deliveries": {
			inputs: []propInput{
				{0, []propSet{set(alphaA, 1, "a1")}},
				{0, []propSet{set(alphaB, 2, "b1")}},
				{0, []propSet{set(alphaA, 3, "a3")}},
			},
			delivered: []int{2, 0, 2, 1, 0, 2}, capacity: 16,
		},
		// Two entities on a one-entry cache: each judgement after the other entity's reads the
		// stored record.
		"two entities, stored record": {
			inputs: []propInput{
				{0, []propSet{set(alphaA, 1, "a1")}},
				{1, []propSet{set(beta, 2, "x1")}},
				{0, []propSet{set(beta, 3, "a2")}},
				{1, []propSet{set(beta, 1, "x2")}},
			},
			delivered: []int{2, 3, 0, 1, 2, 1}, capacity: 1, hierarchy: true,
		},
	}
	for name, h := range witnesses {
		t.Run(name, func(t *testing.T) { checkLateHistory(t, t, h) })
	}

	t.Run("generated", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			checkLateHistory(t, rt, propHistoryGen().Draw(rt, "history"))
		})
	})
}

// propHistoryGen draws one to six inputs over the two entities, each carrying one to three distinct
// keys with one or two statements, every set's time distinct from every other set's (a drawn
// permutation), and a delivery order that is a drawn permutation of every input plus up to six
// repeats.
func propHistoryGen() *rapid.Generator[propHistory] {
	return rapid.Custom(func(rt *rapid.T) propHistory {
		n := rapid.IntRange(1, 6).Draw(rt, "inputs")
		var h propHistory
		total := 0
		for i := range n {
			keys := rapid.SliceOfNDistinct(rapid.SampledFrom(propKeys), 1, 3, func(k propKey) propKey { return k }).
				Draw(rt, fmt.Sprintf("keys %d", i))
			in := propInput{entity: rapid.IntRange(0, len(propEntities)-1).Draw(rt, fmt.Sprintf("entity %d", i))}
			for k, key := range keys {
				objects := []string{fmt.Sprintf("in%d-%d", i, k)}
				if rapid.Bool().Draw(rt, fmt.Sprintf("second statement %d.%d", i, k)) {
					objects = append(objects, fmt.Sprintf("in%d-%d-second", i, k))
				}
				in.sets = append(in.sets, propSet{key: key, objects: objects})
				total++
			}
			h.inputs = append(h.inputs, in)
		}
		times := rapid.Permutation(sequence(total)).Draw(rt, "times")
		next := 0
		for i := range h.inputs {
			for k := range h.inputs[i].sets {
				h.inputs[i].sets[k].at = times[next] + 1
				next++
			}
		}
		deliveries := append(sequence(n), rapid.SliceOfN(rapid.IntRange(0, n-1), 0, 6).Draw(rt, "repeats")...)
		h.delivered = rapid.Permutation(deliveries).Draw(rt, "order")
		h.capacity = rapid.SampledFrom([]int{1, 16}).Draw(rt, "cache capacity")
		h.hierarchy = rapid.Bool().Draw(rt, "hierarchy")
		return h
	})
}

// sequence is 0 to n-1.
func sequence(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}
