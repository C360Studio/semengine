package graphindexspatial

import (
	"cmp"
	"context"
	"math"
	"slices"
	"sync"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/vocabulary"
)

// position is where a located entity is, in degrees, and its altitude, 0 when it has none.
type position struct {
	lat, lon, alt float64
}

// locationState is what an entity's triples say of its location.
type locationState int

const (
	notLocated       locationState = iota // none of the three location predicates
	located                               // exactly one usable latitude and longitude, at most one usable altitude
	unusableLocation                      // any other use of the location predicates
)

func (s locationState) String() string {
	switch s {
	case notLocated:
		return "not located"
	case located:
		return "located"
	default:
		return "unusable location"
	}
}

// locate reads an entity's location from its triples: the vocabulary's latitude, longitude and
// altitude predicates, as numbers. An entity is located with exactly one finite latitude in
// [-90, 90], exactly one finite longitude in [-180, 180] and at most one finite altitude. One
// holding none of the three predicates is not located. Every other entity has an unusable
// location: a missing partner, a value that is not a number, not finite or out of range, or more
// than one value of a predicate, which two sources writing one entity can leave. None of these
// can be placed, so none is guessed.
func locate(triples []message.Triple) (position, locationState) {
	var lats, lons, alts []any
	for _, t := range triples {
		switch t.Predicate {
		case vocabulary.GeoLocationLatitude:
			lats = append(lats, t.Object)
		case vocabulary.GeoLocationLongitude:
			lons = append(lons, t.Object)
		case vocabulary.GeoLocationAltitude:
			alts = append(alts, t.Object)
		}
	}
	if len(lats)+len(lons)+len(alts) == 0 {
		return position{}, notLocated
	}
	if len(lats) != 1 || len(lons) != 1 || len(alts) > 1 {
		return position{}, unusableLocation
	}
	lat, ok := finite(lats[0])
	if !ok || lat < -90 || lat > 90 {
		return position{}, unusableLocation
	}
	lon, ok := finite(lons[0])
	if !ok || lon < -180 || lon > 180 {
		return position{}, unusableLocation
	}
	var alt float64
	if len(alts) == 1 {
		if alt, ok = finite(alts[0]); !ok {
			return position{}, unusableLocation
		}
	}
	return position{lat: lat, lon: lon, alt: alt}, located
}

// finite returns object as a float64 when it is one and finite. A stored entity's numbers decode
// as float64, so no other numeric type reaches here.
func finite(object any) (float64, bool) {
	v, ok := object.(float64)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// index is the spatial index: every located entity at its position, and the entities whose
// location cannot be used. It is filled from the follower's deliveries, in delivery order, and
// held in memory only, so every start rebuilds it from ENTITY_STATES and nothing it holds can
// drift from the store or fail to be written.
//
// shortcut: memory holds one revision per ENTITY_STATES key delivered since start, deleted and
// never-located keys included, and grows until restart; a start replays every stored value. Move
// to a stored index built keys-only, as graph-index's is, when a measured time to ready delays
// readiness on a deployment's store.
type index struct {
	metrics *spatialMetrics

	// mu orders the follower's writes against the queries' reads: a revision check and the write
	// it allows happen as one step, and a query reads one moment of the index.
	mu       sync.RWMutex
	held     map[string]uint64 // the revision applied for every key delivered since start
	located  map[string]position
	unusable map[string]struct{}
}

// newIndex returns an empty index that reports its size on metrics.
func newIndex(metrics *spatialMetrics) *index {
	x := &index{
		metrics:  metrics,
		held:     make(map[string]uint64),
		located:  make(map[string]position),
		unusable: make(map[string]struct{}),
	}
	x.report()
	return x
}

// apply applies one delivered entry. A delivery at or below the revision held for its key
// changes nothing: the watch's order across keys is not promised. A delete takes the entity out.
// A write places, counts or drops the entity by locate's rule. A value that is not a canonical
// entity state is refused with the *graph.StateContractError the decoder returned and nothing is
// changed: the caller reports the damage and then calls removeDamaged, so the entity leaves the
// index only once a reply can count it as damaged.
func (x *index) apply(e follower.Entry) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if revision, ok := x.held[e.Key]; ok && e.Revision <= revision {
		return nil
	}
	if e.Deleted {
		x.set(e.Key, e.Revision, position{}, notLocated)
		return nil
	}
	var state graph.EntityState
	if err := graph.UnmarshalEntityState(e.Key, e.Value, &state); err != nil {
		return err
	}
	at, where := locate(state.Triples)
	x.set(e.Key, e.Revision, at, where)
	return nil
}

// removeDamaged takes a damaged entity out at revision, the revision of its damaged value, as a
// delete does. The caller is the one writer, so nothing applied the key between the refusal and
// this call.
func (x *index) removeDamaged(key string, revision uint64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.set(key, revision, position{}, notLocated)
}

// set records key at revision in state where, at at when located, and reports the gauges. The
// caller holds mu.
func (x *index) set(key string, revision uint64, at position, where locationState) {
	x.held[key] = revision
	delete(x.located, key)
	delete(x.unusable, key)
	switch where {
	case located:
		x.located[key] = at
	case unusableLocation:
		x.unusable[key] = struct{}{}
	}
	x.report()
}

// report sets the gauges to what the index holds. The caller holds mu, or owns x alone.
func (x *index) report() {
	x.metrics.located.Set(float64(len(x.located)))
	x.metrics.unusable.Set(float64(len(x.unusable)))
}

// found is what one search answers: the hits, smallest entity IDs first, whether more matched,
// and the count of entities with an unusable location at that moment.
type found struct {
	hits      []graph.SpatialHit
	truncated bool
	unusable  int
}

// scanCheckEvery is how many located entities a search tests between checks of its context.
const scanCheckEvery = 4096

// search answers every located entity match accepts, read at one moment of the index: the limit
// with the smallest entity IDs, in ascending order, and whether more matched. It refuses with
// ctx's error once ctx has ended: checked before the scan, every scanCheckEvery entities, and once
// more after the sort, so a context that ends at any point before search returns is never
// answered. Taking the read lock and sorting do not watch ctx; a refused search can run past the
// end of ctx by up to one stride of the scan and the sort.
//
// shortcut: a search tests every located entity, with no spatial grid, and holds deliveries back
// for as long as it scans. Add a grid when a measured delivery wait during the worst polygon query
// delays readiness.
func (x *index) search(ctx context.Context, match func(lat, lon float64) bool, limit int) (found, error) {
	type hit struct {
		id string
		at position
	}
	var matched []hit
	var unusable int
	err := func() error {
		x.mu.RLock()
		defer x.mu.RUnlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		unusable = len(x.unusable)
		tested := 0
		for id, at := range x.located {
			if tested++; tested%scanCheckEvery == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			if match(at.lat, at.lon) {
				matched = append(matched, hit{id: id, at: at})
			}
		}
		return nil
	}()
	if err != nil {
		return found{}, err
	}
	// Sorted, outside the lock, before the cut, so the kept matches never depend on map order.
	slices.SortFunc(matched, func(a, b hit) int { return cmp.Compare(a.id, b.id) })
	result := found{truncated: len(matched) > limit, unusable: unusable}
	matched = matched[:min(len(matched), limit)]
	result.hits = make([]graph.SpatialHit, 0, len(matched))
	for _, m := range matched {
		result.hits = append(result.hits, graph.SpatialHit{EntityID: m.id, Lat: m.at.lat, Lon: m.at.lon, Alt: m.at.alt})
	}
	if err := ctx.Err(); err != nil {
		return found{}, err
	}
	return result, nil
}
