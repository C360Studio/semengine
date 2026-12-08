package graphindextemporal

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/c360studio/semengine/graph"
)

// propBase is the hour every generated time is measured from.
var propBase = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)

// eastOfUTC is a zone some entities' observations are written in, so the rule is shown to compare
// instants, not wall clocks.
var eastOfUTC = time.FixedZone("UTC+02", 2*60*60)

// stamped is one generated entity's time, and whether its observation is written in eastOfUTC.
type stamped struct {
	at   time.Time
	east bool
}

// checkRange applies entities to a new index and requires the range to be refused exactly when
// its start is after its end, and otherwise to answer exactly the entities start <= t <= end
// accepts, read off a plain list, earliest first, ties by ID, each at its time.
func checkRange(f failer, start, end time.Time, entities []stamped) {
	f.Helper()
	x := newTestIndex(f)
	for i, e := range entities {
		at := e.at
		if e.east {
			at = at.In(eastOfUTC)
		}
		mustApply(f, x, observedEntry(f, propID(i), uint64(i+1), at))
	}
	body, err := json.Marshal(graph.TemporalRangeRequest{StartTime: start, EndTime: end, Limit: maxLimit})
	if err != nil {
		f.Fatalf("marshal the request: %v", err)
	}
	q, err := parseRange(body)
	if start.After(end) {
		if err == nil {
			f.Fatalf("range %s to %s: accepted; want refused, its start is after its end", start, end)
		}
		return
	}
	if err != nil {
		f.Fatalf("range %s to %s: refused: %v", start, end, err)
	}
	got, err := x.search(context.Background(), q.match, q.limit)
	if err != nil {
		f.Fatalf("search: %v", err)
	}
	var want []graph.TemporalHit
	for i, e := range entities {
		if start.UnixNano() <= e.at.UnixNano() && e.at.UnixNano() <= end.UnixNano() {
			want = append(want, graph.TemporalHit{EntityID: propID(i), Time: e.at.UTC()})
		}
	}
	slices.SortFunc(want, func(a, b graph.TemporalHit) int {
		return cmp.Or(cmp.Compare(a.Time.UnixNano(), b.Time.UnixNano()), cmp.Compare(a.EntityID, b.EntityID))
	})
	if !slices.EqualFunc(got.hits, want, func(a, b graph.TemporalHit) bool {
		return a.EntityID == b.EntityID && a.Time.UnixNano() == b.Time.UnixNano()
	}) || got.truncated {
		f.Fatalf("range %s to %s over %+v: answered %+v (truncated %t); the oracle matches %+v",
			start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano), entities, got.hits, got.truncated, want)
	}
}

func propID(i int) string { return fmt.Sprintf("c360.time.prop.plant.sensor.%03d", i) }

// TestRangeMatchesOracle: generated ranges and entity times, against start <= t <= end over a
// plain list. Bounds are drawn anywhere in an eight-hour window, on an hour edge or off it, so a
// start after the end, which is refused, and a start equal to the end are both drawn. Each entity
// time is drawn on a bound, on an hour edge, or anywhere in the window, and then moved by -1, 0 or
// +1 nanosecond, so a time at and one nanosecond either side of each bound and each hour edge is
// reached by construction, not by chance. The named witnesses run first through the same check.
func TestRangeMatchesOracle(t *testing.T) {
	hour := func(h int) time.Time { return propBase.Add(time.Duration(h) * time.Hour) }
	ns := time.Nanosecond
	witnesses := []struct {
		name       string
		start, end time.Time
		entities   []stamped
	}{
		{"each bound and one nanosecond either side", hour(1), hour(2), []stamped{
			{hour(1).Add(-ns), false}, {hour(1), false}, {hour(1).Add(ns), false},
			{hour(2).Add(-ns), false}, {hour(2), false}, {hour(2).Add(ns), false}}},
		{"an hour edge inside the range", hour(1).Add(30 * time.Minute), hour(3).Add(30 * time.Minute), []stamped{
			{hour(2).Add(-ns), false}, {hour(2), false}, {hour(2).Add(ns), true}}},
		{"a range of one instant", hour(4), hour(4), []stamped{{hour(4), true}, {hour(4).Add(ns), false}, {hour(4).Add(-ns), false}}},
		{"bounds off an hour edge, times written east of UTC", hour(1).Add(7 * ns), hour(1).Add(9 * ns), []stamped{
			{hour(1).Add(6 * ns), true}, {hour(1).Add(7 * ns), true}, {hour(1).Add(9 * ns), true}, {hour(1).Add(10 * ns), true}}},
		{"start one nanosecond after end", hour(2).Add(ns), hour(2), []stamped{{hour(2), false}}},
		{"ties at one time", hour(5), hour(6), []stamped{{hour(5), false}, {hour(5), true}, {hour(5), false}}},
	}
	for _, w := range witnesses {
		t.Run(w.name, func(t *testing.T) { checkRange(t, w.start, w.end, w.entities) })
	}

	t.Run("generated", func(t *testing.T) {
		rapid.Check(t, func(t *rapid.T) {
			window := int64(8 * time.Hour)
			bound := func(label string) time.Time {
				if rapid.Bool().Draw(t, label+" on an hour edge") {
					return hour(rapid.IntRange(0, 8).Draw(t, label+" hour"))
				}
				return propBase.Add(time.Duration(rapid.Int64Range(0, window).Draw(t, label)))
			}
			start, end := bound("start"), bound("end")
			n := rapid.IntRange(1, 30).Draw(t, "entities")
			entities := make([]stamped, 0, n)
			for i := range n {
				var at time.Time
				switch rapid.IntRange(0, 3).Draw(t, fmt.Sprintf("kind %d", i)) {
				case 0:
					at = start
				case 1:
					at = end
				case 2:
					at = hour(rapid.IntRange(0, 8).Draw(t, fmt.Sprintf("hour %d", i)))
				default:
					at = propBase.Add(time.Duration(rapid.Int64Range(0, window).Draw(t, fmt.Sprintf("at %d", i))))
				}
				at = at.Add(time.Duration(rapid.IntRange(-1, 1).Draw(t, fmt.Sprintf("nudge %d", i))))
				entities = append(entities, stamped{at: at, east: rapid.Bool().Draw(t, fmt.Sprintf("east %d", i))})
			}
			checkRange(t, start, end, entities)
		})
	})
}
