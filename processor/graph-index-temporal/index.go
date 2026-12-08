package graphindextemporal

import (
	"cmp"
	"context"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/vocabulary"
)

// The usable times are those in years 0 to 9999 in UTC, the years a reply can write: time.Time
// refuses to marshal any other. firstUnix and endUnix are their bounds in Unix seconds, firstUnix
// included and endUnix not; both are whole numbers far below 2^53, so a float64 holds them exactly.
var (
	firstUnix = time.Date(0, time.January, 1, 0, 0, 0, 0, time.UTC).Unix()
	endUnix   = time.Date(10000, time.January, 1, 0, 0, 0, 0, time.UTC).Unix()
)

// timeSource is where an entity's time came from, or why it has none.
type timeSource int

const (
	untimed       timeSource = iota // deleted, damaged or never delivered: not in the index
	observed                        // the latest usable time.observation.recorded value
	writeFallback                   // UpdatedAt, the entity holding no observation
	unusableTime                    // observations none of which is usable, or no observation and no UpdatedAt
)

func (s timeSource) String() string {
	switch s {
	case untimed:
		return "untimed"
	case observed:
		return sourceObserved
	case writeFallback:
		return sourceWriteFallback
	default:
		return "unusable time"
	}
}

// timing is what an entity's state says of its time: the time, in UTC, when it has one, where it
// came from, and whether an observation was ignored because it cannot be used.
type timing struct {
	at      time.Time
	source  timeSource
	ignored bool
}

// timeOf reads an entity's time from its triples and its write time. An entity holding one or more
// time.observation.recorded values is at the latest usable one, and has an unusable time when none
// is usable; a value that cannot be used beside a usable one is ignored, and reported as such. An
// entity holding none is at updatedAt, and has an unusable time when updatedAt is zero or cannot be
// written in a reply. Nothing is guessed: an entity whose observations all fail is not moved to its
// write time.
func timeOf(triples []message.Triple, updatedAt time.Time) timing {
	var latest time.Time
	usable, unusable := 0, 0
	for _, t := range triples {
		if t.Predicate != vocabulary.TimeObservationRecorded {
			continue
		}
		at, ok := observationTime(t.Object)
		if !ok {
			unusable++
			continue
		}
		if usable == 0 || at.After(latest) {
			latest = at
		}
		usable++
	}
	switch {
	case usable > 0:
		return timing{at: latest, source: observed, ignored: unusable > 0}
	case unusable > 0:
		return timing{source: unusableTime}
	case updatedAt.IsZero() || !writable(updatedAt):
		return timing{source: unusableTime}
	default:
		return timing{at: updatedAt.UTC(), source: writeFallback}
	}
}

// observationTime returns an observation's value as a time in UTC, and whether it is usable: an
// RFC 3339 string as time.Time decodes one from JSON, or a finite number of Unix seconds with its
// fraction kept, in years 0 to 9999 in UTC either way. A stored entity's numbers decode as float64,
// so no other numeric type reaches here; a bool, null, an object or a list is not a time.
func observationTime(object any) (time.Time, bool) {
	switch v := object.(type) {
	case string:
		var at time.Time
		if err := at.UnmarshalText([]byte(v)); err != nil {
			return time.Time{}, false
		}
		at = at.UTC()
		return at, writable(at)
	case float64:
		// The range is checked on the number itself: converting a float64 outside int64's range to
		// an integer gives an implementation-dependent value, so it must never be converted.
		if math.IsNaN(v) || v < float64(firstUnix) || v >= float64(endUnix) {
			return time.Time{}, false
		}
		seconds := math.Floor(v)
		// v - seconds is exact, and v's precision at these magnitudes keeps the rounded fraction
		// below one second, so the time stays in the checked range.
		nanos := math.Round((v - seconds) * 1e9)
		return time.Unix(int64(seconds), int64(nanos)).UTC(), true
	default:
		return time.Time{}, false
	}
}

// writable reports whether at lies in years 0 to 9999 in UTC, the only years a reply can write.
func writable(at time.Time) bool {
	year := at.UTC().Year()
	return year >= 0 && year <= 9999
}

// index is the temporal index: every timed entity at its time, and the entities whose time cannot
// be used. It is filled from the follower's deliveries, in delivery order, and held in memory only,
// so every start rebuilds it from ENTITY_STATES and nothing it holds can drift from the store or
// fail to be written.
//
// shortcut: memory holds one revision per ENTITY_STATES key delivered since start, deleted keys
// included, and a time for nearly every live entity, since every write has an UpdatedAt; a start
// replays every stored value. Move to a stored index built keys-only, as graph-index's is, when a
// measured time to ready delays readiness on a deployment's store.
type index struct {
	metrics *temporalMetrics

	// mu orders the follower's writes against the queries' reads: a revision check and the write
	// it allows happen as one step, and a query reads one moment of the index.
	mu       sync.RWMutex
	held     map[string]uint64 // the revision applied for every key delivered since start
	timed    map[string]timing // every entity with a time, observed or by write time
	unusable map[string]struct{}

	// The gauges' counts, kept in step with timed so reporting never walks the index.
	observedCount, fallbackCount, ignoredCount int
}

// newIndex returns an empty index that reports its size on metrics.
func newIndex(metrics *temporalMetrics) *index {
	x := &index{
		metrics:  metrics,
		held:     make(map[string]uint64),
		timed:    make(map[string]timing),
		unusable: make(map[string]struct{}),
	}
	x.report()
	return x
}

// apply applies one delivered entry. A delivery at or below the revision held for its key
// changes nothing: the watch's order across keys is not promised. A delete takes the entity out.
// A write times, counts or drops the entity by timeOf's rule. A value that is not a canonical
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
		x.set(e.Key, e.Revision, timing{})
		return nil
	}
	var state graph.EntityState
	if err := graph.UnmarshalEntityState(e.Key, e.Value, &state); err != nil {
		return err
	}
	x.set(e.Key, e.Revision, timeOf(state.Triples, state.UpdatedAt))
	return nil
}

// removeDamaged takes a damaged entity out at revision, the revision of its damaged value, as a
// delete does. The caller is the one writer, so nothing applied the key between the refusal and
// this call.
func (x *index) removeDamaged(key string, revision uint64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.set(key, revision, timing{})
}

// set records key at revision with when, replacing what the index held for it, and reports the
// gauges. The caller holds mu.
func (x *index) set(key string, revision uint64, when timing) {
	x.held[key] = revision
	if old, ok := x.timed[key]; ok {
		x.count(old, -1)
		delete(x.timed, key)
	}
	delete(x.unusable, key)
	switch when.source {
	case observed, writeFallback:
		x.timed[key] = when
		x.count(when, 1)
	case unusableTime:
		x.unusable[key] = struct{}{}
	}
	x.report()
}

// count adds by to the counts when's source and ignored observation fall in. The caller holds mu.
func (x *index) count(when timing, by int) {
	if when.source == observed {
		x.observedCount += by
	} else {
		x.fallbackCount += by
	}
	if when.ignored {
		x.ignoredCount += by
	}
}

// report sets the gauges to what the index holds. The caller holds mu, or owns x alone.
func (x *index) report() {
	x.metrics.indexed.WithLabelValues(sourceObserved).Set(float64(x.observedCount))
	x.metrics.indexed.WithLabelValues(sourceWriteFallback).Set(float64(x.fallbackCount))
	x.metrics.unusable.Set(float64(len(x.unusable)))
	x.metrics.ignored.Set(float64(x.ignoredCount))
}

// found is what one search answers: the hits, earliest first and ties by entity ID, whether more
// matched, and the count of entities with an unusable time at that moment.
type found struct {
	hits      []graph.TemporalHit
	truncated bool
	unusable  int
}

// scanCheckEvery is how many timed entities a search tests between checks of its context.
const scanCheckEvery = 4096

// search answers every timed entity match accepts, read at one moment of the index: the limit
// with the earliest times, ties by smallest entity ID, in that order, and whether more matched. It
// stops early with ctx's error when it sees ctx has ended, before the scan and every scanCheckEvery
// entities; a context that ends later is the caller's to check, after its own last step.
//
// It tests every timed entity against match, with no grouping by time, so the answer is the
// match rule's and nothing else's.
//
// shortcut: a search tests every timed entity and holds deliveries back for as long as it scans.
// Keep the times sorted, or scan without holding deliveries back, when a measured delivery wait
// during back-to-back full-range queries delays readiness.
func (x *index) search(ctx context.Context, match func(time.Time) bool, limit int) (found, error) {
	var matched []graph.TemporalHit
	var unusable int
	err := func() error {
		x.mu.RLock()
		defer x.mu.RUnlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		unusable = len(x.unusable)
		tested := 0
		for id, when := range x.timed {
			if tested++; tested%scanCheckEvery == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			if match(when.at) {
				matched = append(matched, graph.TemporalHit{EntityID: id, Time: when.at})
			}
		}
		return nil
	}()
	if err != nil {
		return found{}, err
	}
	// Sorted, outside the lock, before the cut, so the kept matches never depend on map order.
	slices.SortFunc(matched, func(a, b graph.TemporalHit) int {
		if c := a.Time.Compare(b.Time); c != 0 {
			return c
		}
		return cmp.Compare(a.EntityID, b.EntityID)
	})
	kept := min(len(matched), limit)
	return found{
		hits:      append(make([]graph.TemporalHit, 0, kept), matched[:kept]...),
		truncated: len(matched) > limit,
		unusable:  unusable,
	}, nil
}
