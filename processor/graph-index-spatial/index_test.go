package graphindexspatial

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/vocabulary"
)

// failer is what the helpers need of a *testing.T or a *rapid.T.
type failer interface {
	Helper()
	Fatalf(format string, args ...any)
}

// stamp is the statement time every test triple carries.
var stamp = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// triple is one statement about key, as graph-ingest would store it.
func triple(key, predicate string, object any) message.Triple {
	return message.Triple{Subject: key, Predicate: predicate, Object: object, Source: "test", Timestamp: stamp}
}

// at is the two location triples of key at lat, lon.
func at(key string, lat, lon float64) []message.Triple {
	return []message.Triple{
		triple(key, vocabulary.GeoLocationLatitude, lat),
		triple(key, vocabulary.GeoLocationLongitude, lon),
	}
}

// stateEntry is the follower entry for a write of key at revision holding triples, its value the
// stored JSON graph-ingest writes.
func stateEntry(f failer, key string, revision uint64, triples []message.Triple) follower.Entry {
	f.Helper()
	value, err := json.Marshal(graph.EntityState{ID: key, Triples: triples, UpdatedAt: stamp})
	if err != nil {
		f.Fatalf("marshal %s: %v", key, err)
	}
	return follower.Entry{Key: key, Revision: revision, Value: value, Bytes: len(value)}
}

// deleteEntry is the follower entry for a delete of key at revision.
func deleteEntry(key string, revision uint64) follower.Entry {
	return follower.Entry{Key: key, Revision: revision, Deleted: true}
}

// newTestIndex is an empty index whose gauges are registered nowhere.
func newTestIndex(f failer) *index {
	f.Helper()
	metrics, err := newSpatialMetrics(nil)
	if err != nil {
		f.Fatalf("metrics: %v", err)
	}
	return newIndex(metrics)
}

// mustApply applies e and fails on a refusal.
func mustApply(f failer, x *index, e follower.Entry) {
	f.Helper()
	if err := x.apply(e); err != nil {
		f.Fatalf("apply %s@%d: %v", e.Key, e.Revision, err)
	}
}

// inBox is the IDs and hits the index answers for the box, at most 1,000, through the bounds
// check the handler runs.
func inBox(f failer, x *index, south, north, west, east float64) []graph.SpatialHit {
	f.Helper()
	match, err := boundsMatch(graph.SpatialBoundsRequest{South: south, North: north, West: west, East: east})
	if err != nil {
		f.Fatalf("box %v,%v,%v,%v refused: %v", south, north, west, east, err)
	}
	found, err := x.search(context.Background(), match, maxLimit)
	if err != nil {
		f.Fatalf("search: %v", err)
	}
	return found.hits
}

func hitIDs(hits []graph.SpatialHit) []string {
	ids := make([]string, 0, len(hits))
	for _, hit := range hits {
		ids = append(ids, hit.EntityID)
	}
	return ids
}

const (
	droneA = "c360.geo.test.fleet.drone.a"
	droneB = "c360.geo.test.fleet.drone.b"
)

// TestLocationRules: an entity is located only with exactly one finite latitude in [-90, 90] and
// one finite longitude in [-180, 180], read from the vocabulary's predicates, and at most one
// finite altitude; one with none of the three is not located; every other has an unusable
// location. Each cause the spec names is a row, the bounds themselves included.
func TestLocationRules(t *testing.T) {
	lat, lon, alt := vocabulary.GeoLocationLatitude, vocabulary.GeoLocationLongitude, vocabulary.GeoLocationAltitude
	tr := func(predicate string, object any) message.Triple { return triple(droneA, predicate, object) }
	other := tr("test.fleet.name", "drone a")
	cases := []struct {
		name    string
		triples []message.Triple
		want    locationState
		at      position
	}{
		{"none of the three", []message.Triple{other}, notLocated, position{}},
		{"nothing at all", nil, notLocated, position{}},
		{"a valid pair, no altitude", []message.Triple{tr(lat, 10.5), tr(lon, -20.25), other}, located, position{10.5, -20.25, 0}},
		{"a valid pair and an altitude", []message.Triple{tr(alt, 120.0), tr(lon, 1.0), tr(lat, 2.0)}, located, position{2, 1, 120}},
		{"the corners", []message.Triple{tr(lat, -90.0), tr(lon, 180.0)}, located, position{-90, 180, 0}},
		{"the other corners", []message.Triple{tr(lat, 90.0), tr(lon, -180.0)}, located, position{90, -180, 0}},
		{"only a latitude", []message.Triple{tr(lat, 10.0)}, unusableLocation, position{}},
		{"only a longitude", []message.Triple{tr(lon, 10.0)}, unusableLocation, position{}},
		{"only an altitude", []message.Triple{tr(alt, 10.0)}, unusableLocation, position{}},
		{"a latitude that is a string", []message.Triple{tr(lat, "10"), tr(lon, 10.0)}, unusableLocation, position{}},
		{"a longitude that is a bool", []message.Triple{tr(lat, 10.0), tr(lon, true)}, unusableLocation, position{}},
		{"a latitude of 95", []message.Triple{tr(lat, 95.0), tr(lon, 10.0)}, unusableLocation, position{}},
		{"a latitude just past -90", []message.Triple{tr(lat, math.Nextafter(-90, -91)), tr(lon, 10.0)}, unusableLocation, position{}},
		{"a longitude just past 180", []message.Triple{tr(lat, 10.0), tr(lon, math.Nextafter(180, 181))}, unusableLocation, position{}},
		{"a longitude of -181", []message.Triple{tr(lat, 10.0), tr(lon, -181.0)}, unusableLocation, position{}},
		{"a longitude that is NaN", []message.Triple{tr(lat, 10.0), tr(lon, math.NaN())}, unusableLocation, position{}},
		{"a latitude that is infinite", []message.Triple{tr(lat, math.Inf(1)), tr(lon, 10.0)}, unusableLocation, position{}},
		{"two latitudes", []message.Triple{tr(lat, 10.0), tr(lat, 11.0), tr(lon, 10.0)}, unusableLocation, position{}},
		{"two equal longitudes", []message.Triple{tr(lat, 10.0), tr(lon, 10.0), tr(lon, 10.0)}, unusableLocation, position{}},
		{"an altitude that is a string", []message.Triple{tr(lat, 10.0), tr(lon, 10.0), tr(alt, "high")}, unusableLocation, position{}},
		{"an altitude that is NaN", []message.Triple{tr(lat, 10.0), tr(lon, 10.0), tr(alt, math.NaN())}, unusableLocation, position{}},
		{"two altitudes", []message.Triple{tr(lat, 10.0), tr(lon, 10.0), tr(alt, 1.0), tr(alt, 2.0)}, unusableLocation, position{}},
		{"bare latitude and longitude are not the vocabulary's", []message.Triple{tr("latitude", 10.0), tr("longitude", 10.0)}, notLocated, position{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, state := locate(tc.triples)
			if state != tc.want {
				t.Fatalf("state = %v; want %v", state, tc.want)
			}
			if state == located && got != tc.at {
				t.Fatalf("position = %+v; want %+v", got, tc.at)
			}
		})
	}
}

// TestUnusableAndLocatedThroughTheIndex: a value applied through the index is placed, counted or
// left out by the same rule: a located entity is answered, one with a latitude of 95 is counted
// and never answered, and a valid write of it clears the count.
func TestUnusableAndLocatedThroughTheIndex(t *testing.T) {
	x := newTestIndex(t)
	mustApply(t, x, stateEntry(t, droneA, 1, at(droneA, 10, 10)))
	mustApply(t, x, stateEntry(t, droneB, 2, at(droneB, 95, 10)))
	found, err := x.search(context.Background(), func(float64, float64) bool { return true }, maxLimit)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if ids := hitIDs(found.hits); !slices.Equal(ids, []string{droneA}) || found.unusable != 1 {
		t.Fatalf("every entity: %v, %d unusable; want [%s], 1 unusable", ids, found.unusable, droneA)
	}
	mustApply(t, x, stateEntry(t, droneB, 3, at(droneB, 9, 10)))
	found, err = x.search(context.Background(), func(float64, float64) bool { return true }, maxLimit)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if ids := hitIDs(found.hits); !slices.Equal(ids, []string{droneA, droneB}) || found.unusable != 0 {
		t.Fatalf("after a valid write: %v, %d unusable; want both, 0 unusable", ids, found.unusable)
	}
}

// TestOlderDeliveryIgnored: a delivery at or below the revision the index holds for its key
// changes nothing, so a write the watch delivers late never moves an entity back.
func TestOlderDeliveryIgnored(t *testing.T) {
	x := newTestIndex(t)
	mustApply(t, x, stateEntry(t, droneA, 5, at(droneA, 10, 10)))
	mustApply(t, x, stateEntry(t, droneA, 3, at(droneA, 50, 50)))
	mustApply(t, x, stateEntry(t, droneA, 5, at(droneA, 50, 50)))
	mustApply(t, x, deleteEntry(droneA, 4))
	if hits := inBox(t, x, 9, 11, 9, 11); len(hits) != 1 || hits[0] != (graph.SpatialHit{EntityID: droneA, Lat: 10, Lon: 10}) {
		t.Fatalf("box around (10, 10) = %+v; want %s there", hits, droneA)
	}
	if hits := inBox(t, x, 49, 51, 49, 51); len(hits) != 0 {
		t.Fatalf("box around (50, 50) = %+v; want nothing: both writes there are older", hits)
	}
}

// TestMovedEntityLeavesOldPosition: an entity written at (10, 10) and then at (50, 50) is answered
// only at its new position.
func TestMovedEntityLeavesOldPosition(t *testing.T) {
	x := newTestIndex(t)
	mustApply(t, x, stateEntry(t, droneA, 1, at(droneA, 10, 10)))
	mustApply(t, x, stateEntry(t, droneA, 2, at(droneA, 50, 50)))
	if hits := inBox(t, x, 9, 11, 9, 11); len(hits) != 0 {
		t.Fatalf("box around the old position = %+v; want nothing", hits)
	}
	if ids := hitIDs(inBox(t, x, 49, 51, 49, 51)); !slices.Equal(ids, []string{droneA}) {
		t.Fatalf("box around the new position = %v; want [%s]", ids, droneA)
	}
}

// TestDeleteRemovesEntity: a deleted entity is answered nowhere, and an older write of the key
// delivered after the delete stays ignored: the deleted key keeps the delete's revision. A write
// above the delete places it again.
func TestDeleteRemovesEntity(t *testing.T) {
	x := newTestIndex(t)
	mustApply(t, x, stateEntry(t, droneA, 1, at(droneA, 10, 10)))
	mustApply(t, x, stateEntry(t, droneB, 2, at(droneB, 10, 10)))
	mustApply(t, x, deleteEntry(droneA, 3))
	if ids := hitIDs(inBox(t, x, -90, 90, -180, 180)); !slices.Equal(ids, []string{droneB}) {
		t.Fatalf("after the delete = %v; want [%s]", ids, droneB)
	}
	mustApply(t, x, stateEntry(t, droneA, 1, at(droneA, 10, 10)))
	if ids := hitIDs(inBox(t, x, -90, 90, -180, 180)); !slices.Equal(ids, []string{droneB}) {
		t.Fatalf("after an older write of the deleted key = %v; want [%s]", ids, droneB)
	}
	mustApply(t, x, stateEntry(t, droneA, 4, at(droneA, 20, 20)))
	if ids := hitIDs(inBox(t, x, 19, 21, 19, 21)); !slices.Equal(ids, []string{droneA}) {
		t.Fatalf("after a newer write = %v; want [%s]", ids, droneA)
	}
}

// TestDamagedValueRefusedAndRemoved: a value that does not decode is refused with the decoder's
// state contract error and changes nothing; removing it, as the component does once it has
// reported the damage, takes the entity's earlier position out and holds the damaged revision, so
// an older write stays ignored.
func TestDamagedValueRefusedAndRemoved(t *testing.T) {
	x := newTestIndex(t)
	mustApply(t, x, stateEntry(t, droneA, 1, at(droneA, 10, 10)))
	err := x.apply(follower.Entry{Key: droneA, Revision: 2, Value: []byte(`{not json`), Bytes: 9})
	var refused *graph.StateContractError
	if !errors.As(err, &refused) {
		t.Fatalf("apply of bytes that do not decode = %v; want a *graph.StateContractError", err)
	}
	if ids := hitIDs(inBox(t, x, 9, 11, 9, 11)); !slices.Equal(ids, []string{droneA}) {
		t.Fatalf("after the refusal, before removal = %v; want [%s] unchanged", ids, droneA)
	}
	x.removeDamaged(droneA, 2)
	if hits := inBox(t, x, 9, 11, 9, 11); len(hits) != 0 {
		t.Fatalf("after removal = %+v; want nothing", hits)
	}
	mustApply(t, x, stateEntry(t, droneA, 1, at(droneA, 10, 10)))
	if hits := inBox(t, x, 9, 11, 9, 11); len(hits) != 0 {
		t.Fatalf("an older write after removal = %+v; want it ignored", hits)
	}
}

// TestSearchRefusedWhenContextEndsDuringScan: a context that ends after the search's last check
// inside the scan, here from the match function itself while it tests the only located entity,
// still refuses the search with that context's error instead of answering. The match function
// runs inside the scan, so the cancel is ordered before search returns.
func TestSearchRefusedWhenContextEndsDuringScan(t *testing.T) {
	x := newTestIndex(t)
	mustApply(t, x, stateEntry(t, droneA, 1, at(droneA, 10, 10)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got, err := x.search(ctx, func(float64, float64) bool { cancel(); return true }, maxLimit)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("search answered %d hits, err %v, after its context ended; want context.Canceled", len(got.hits), err)
	}
}
