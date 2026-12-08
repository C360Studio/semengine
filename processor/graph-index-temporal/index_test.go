package graphindextemporal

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
	"github.com/c360studio/semengine/metric"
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

// observedAt is key's one observation, at as RFC 3339 with nanoseconds.
func observedAt(key string, at time.Time) []message.Triple {
	return []message.Triple{triple(key, vocabulary.TimeObservationRecorded, at.Format(time.RFC3339Nano))}
}

// stateEntry is the follower entry for a write of key at revision holding triples and written at
// updatedAt, its value the stored JSON graph-ingest writes.
func stateEntry(f failer, key string, revision uint64, triples []message.Triple, updatedAt time.Time) follower.Entry {
	f.Helper()
	value, err := json.Marshal(graph.EntityState{ID: key, Triples: triples, UpdatedAt: updatedAt})
	if err != nil {
		f.Fatalf("marshal %s: %v", key, err)
	}
	return follower.Entry{Key: key, Revision: revision, Value: value, Bytes: len(value)}
}

// observedEntry is the follower entry for a write of key at revision observed at at.
func observedEntry(f failer, key string, revision uint64, at time.Time) follower.Entry {
	f.Helper()
	return stateEntry(f, key, revision, observedAt(key, at), stamp)
}

// deleteEntry is the follower entry for a delete of key at revision.
func deleteEntry(key string, revision uint64) follower.Entry {
	return follower.Entry{Key: key, Revision: revision, Deleted: true}
}

// newTestIndex is an empty index whose gauges are registered nowhere.
func newTestIndex(f failer) *index {
	f.Helper()
	metrics, err := newTemporalMetrics(nil)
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

// inRange is what the index answers for start to end, at most 1,000, through the request check
// the handler runs.
func inRange(f failer, x *index, start, end time.Time) found {
	f.Helper()
	body, err := json.Marshal(graph.TemporalRangeRequest{StartTime: start, EndTime: end, Limit: maxLimit})
	if err != nil {
		f.Fatalf("marshal the request: %v", err)
	}
	q, err := parseRange(body)
	if err != nil {
		f.Fatalf("range %s to %s refused: %v", start, end, err)
	}
	result, err := x.search(context.Background(), q.match, q.limit)
	if err != nil {
		f.Fatalf("search: %v", err)
	}
	return result
}

func hitIDs(hits []graph.TemporalHit) []string {
	ids := make([]string, 0, len(hits))
	for _, hit := range hits {
		ids = append(ids, hit.EntityID)
	}
	return ids
}

const (
	sensorA = "c360.time.test.plant.sensor.a"
	sensorB = "c360.time.test.plant.sensor.b"
)

// TestTimeRules: an entity holding observations is at the latest usable one, and has an unusable
// time when none is usable; a usable observation is an RFC 3339 string or a finite number of Unix
// seconds, its fraction kept, in years 0 to 9999 in UTC. One holding none is at its write time,
// and has an unusable time when it has none. Each case the spec names is a row, and the edges of
// the year range, for strings and for numbers, are rows too. The expected times are written out
// here, not computed by the rule under test.
func TestTimeRules(t *testing.T) {
	obs := func(object any) message.Triple { return triple(sensorA, vocabulary.TimeObservationRecorded, object) }
	other := triple(sensorA, "test.plant.name", "sensor a")
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return v.UTC()
	}
	written := at("2026-12-07T09:30:00Z")
	cases := []struct {
		name      string
		triples   []message.Triple
		updatedAt time.Time
		source    timeSource
		want      time.Time
		ignored   bool
	}{
		{"RFC 3339 with an offset and a fraction", []message.Triple{obs("2026-12-08T10:00:00.123456789+02:00"), other}, written,
			observed, at("2026-12-08T08:00:00.123456789Z"), false},
		{"Unix seconds with a fraction", []message.Triple{obs(1700000000.5)}, written,
			observed, at("2023-11-14T22:13:20.5Z"), false},
		{"negative Unix seconds", []message.Triple{obs(-1.25)}, written, observed, at("1969-12-31T23:59:58.75Z"), false},
		{"NaN", []message.Triple{obs(math.NaN())}, written, unusableTime, time.Time{}, false},
		{"positive infinity", []message.Triple{obs(math.Inf(1))}, written, unusableTime, time.Time{}, false},
		{"negative infinity", []message.Triple{obs(math.Inf(-1))}, written, unusableTime, time.Time{}, false},
		{"1e19 seconds", []message.Triple{obs(1e19)}, written, unusableTime, time.Time{}, false},
		{"-1e19 seconds", []message.Triple{obs(-1e19)}, written, unusableTime, time.Time{}, false},
		{"a five-digit year", []message.Triple{obs("10000-01-01T00:00:00Z")}, written, unusableTime, time.Time{}, false},
		{"year 10000 by its offset", []message.Triple{obs("9999-12-31T23:00:00-02:00")}, written, unusableTime, time.Time{}, false},
		{"year -1 by its offset", []message.Triple{obs("0000-01-01T00:30:00+01:00")}, written, unusableTime, time.Time{}, false},
		{"the first second of year 0", []message.Triple{obs("0000-01-01T00:00:00Z")}, written, observed, at("0000-01-01T00:00:00Z"), false},
		{"the last nanosecond of year 9999", []message.Triple{obs("9999-12-31T23:59:59.999999999Z")}, written,
			observed, at("9999-12-31T23:59:59.999999999Z"), false},
		{"the first second of year 0 in Unix seconds", []message.Triple{obs(-62167219200.0)}, written,
			observed, at("0000-01-01T00:00:00Z"), false},
		{"one second before year 0 in Unix seconds", []message.Triple{obs(-62167219201.0)}, written, unusableTime, time.Time{}, false},
		{"year 10000 in Unix seconds", []message.Triple{obs(253402300800.0)}, written, unusableTime, time.Time{}, false},
		{"the last second of year 9999 in Unix seconds", []message.Triple{obs(253402300799.0)}, written,
			observed, at("9999-12-31T23:59:59Z"), false},
		{"true", []message.Triple{obs(true)}, written, unusableTime, time.Time{}, false},
		{"null", []message.Triple{obs(nil)}, written, unusableTime, time.Time{}, false},
		{"an object", []message.Triple{obs(map[string]any{"t": 1.0})}, written, unusableTime, time.Time{}, false},
		{"a date with no time", []message.Triple{obs("2026-12-08")}, written, unusableTime, time.Time{}, false},
		{"a space for the T", []message.Triple{obs("2026-12-08 10:00:00Z")}, written, unusableTime, time.Time{}, false},
		{"words", []message.Triple{obs("yesterday")}, written, unusableTime, time.Time{}, false},
		{"two usable observations, the later wins", []message.Triple{obs("2026-12-08T12:00:00Z"), obs("2026-12-08T10:00:00Z")}, written,
			observed, at("2026-12-08T12:00:00Z"), false},
		{"a string and a later number", []message.Triple{obs("2026-12-08T10:00:00Z"), obs(1796731200.0)}, written,
			observed, at("2026-12-08T12:00:00Z"), false},
		{"one usable and one not, the usable wins", []message.Triple{obs("yesterday"), obs("2026-12-08T10:00:00Z")}, written,
			observed, at("2026-12-08T10:00:00Z"), true},
		{"no observation, a write time", []message.Triple{other}, written, writeFallback, written, false},
		{"no observation, a write time in another zone", nil, at("2026-12-07T09:30:00Z").In(time.FixedZone("x", 3600)),
			writeFallback, written, false},
		{"no observation, no write time", []message.Triple{other}, time.Time{}, unusableTime, time.Time{}, false},
		{"a write time a reply cannot write", nil, time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), unusableTime, time.Time{}, false},
		{"an unusable observation does not fall back to the write time", []message.Triple{obs("yesterday")}, written,
			unusableTime, time.Time{}, false},
		{"a bare predicate is not the vocabulary's", []message.Triple{triple(sensorA, "recorded", "2026-12-08T10:00:00Z")}, written,
			writeFallback, written, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := timeOf(tc.triples, tc.updatedAt)
			if got.source != tc.source || got.ignored != tc.ignored {
				t.Fatalf("source %v, ignored %t; want %v, ignored %t", got.source, got.ignored, tc.source, tc.ignored)
			}
			if tc.source == unusableTime {
				return
			}
			if !got.at.Equal(tc.want) || got.at.Location() != time.UTC {
				t.Fatalf("time = %s (%s); want %s in UTC", got.at.Format(time.RFC3339Nano), got.at.Location(), tc.want.Format(time.RFC3339Nano))
			}
		})
	}
}

// TestTimesThroughTheIndex: values applied through the index are timed, counted or left out by
// the same rule: an observed entity is answered at its time, one observed at "yesterday" is counted
// and never answered, and a valid write of it clears the count.
func TestTimesThroughTheIndex(t *testing.T) {
	x := newTestIndex(t)
	noon := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	mustApply(t, x, observedEntry(t, sensorA, 1, noon))
	mustApply(t, x, stateEntry(t, sensorB, 2, []message.Triple{triple(sensorB, vocabulary.TimeObservationRecorded, "yesterday")}, stamp))
	all := inRange(t, x, time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC))
	if ids := hitIDs(all.hits); !slices.Equal(ids, []string{sensorA}) || all.unusable != 1 || !all.hits[0].Time.Equal(noon) {
		t.Fatalf("every time: %+v, %d unusable; want [%s] at %s, 1 unusable", all.hits, all.unusable, sensorA, noon)
	}
	mustApply(t, x, observedEntry(t, sensorB, 3, noon))
	all = inRange(t, x, noon, noon)
	if ids := hitIDs(all.hits); !slices.Equal(ids, []string{sensorA, sensorB}) || all.unusable != 0 {
		t.Fatalf("after a valid write: %v, %d unusable; want both, 0 unusable", ids, all.unusable)
	}
}

// TestOlderDeliveryIgnored: a delivery at or below the revision the index holds for its key
// changes nothing, so a write the watch delivers late never moves an entity back.
func TestOlderDeliveryIgnored(t *testing.T) {
	x := newTestIndex(t)
	ten := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	five := time.Date(2026, 12, 8, 5, 0, 0, 0, time.UTC)
	mustApply(t, x, observedEntry(t, sensorA, 5, ten))
	mustApply(t, x, observedEntry(t, sensorA, 3, five))
	mustApply(t, x, observedEntry(t, sensorA, 5, five))
	mustApply(t, x, deleteEntry(sensorA, 4))
	if got := inRange(t, x, ten, ten).hits; len(got) != 1 || got[0] != (graph.TemporalHit{EntityID: sensorA, Time: ten}) {
		t.Fatalf("range at 10:00 = %+v; want %s there", got, sensorA)
	}
	if got := inRange(t, x, five, five).hits; len(got) != 0 {
		t.Fatalf("range at 05:00 = %+v; want nothing: both writes there are older", got)
	}
}

// TestMovedEntityLeavesOldTime: an entity written at one time and then three hours later is
// answered only around its new time.
func TestMovedEntityLeavesOldTime(t *testing.T) {
	x := newTestIndex(t)
	first := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	later := first.Add(3 * time.Hour)
	mustApply(t, x, observedEntry(t, sensorA, 1, first))
	mustApply(t, x, observedEntry(t, sensorA, 2, later))
	if got := inRange(t, x, first.Add(-time.Hour), first.Add(time.Hour)).hits; len(got) != 0 {
		t.Fatalf("range around the first time = %+v; want nothing", got)
	}
	if ids := hitIDs(inRange(t, x, later.Add(-time.Hour), later.Add(time.Hour)).hits); !slices.Equal(ids, []string{sensorA}) {
		t.Fatalf("range around the later time = %v; want [%s]", ids, sensorA)
	}
}

// TestDeleteRemovesEntity: a deleted entity is answered nowhere, and an older write of the key
// delivered after the delete stays ignored: the deleted key keeps the delete's revision. A write
// above the delete times it again.
func TestDeleteRemovesEntity(t *testing.T) {
	x := newTestIndex(t)
	noon := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	start, end := noon.Add(-24*time.Hour), noon.Add(24*time.Hour)
	mustApply(t, x, observedEntry(t, sensorA, 1, noon))
	mustApply(t, x, observedEntry(t, sensorB, 2, noon))
	mustApply(t, x, deleteEntry(sensorA, 3))
	if ids := hitIDs(inRange(t, x, start, end).hits); !slices.Equal(ids, []string{sensorB}) {
		t.Fatalf("after the delete = %v; want [%s]", ids, sensorB)
	}
	mustApply(t, x, observedEntry(t, sensorA, 1, noon))
	if ids := hitIDs(inRange(t, x, start, end).hits); !slices.Equal(ids, []string{sensorB}) {
		t.Fatalf("after an older write of the deleted key = %v; want [%s]", ids, sensorB)
	}
	mustApply(t, x, observedEntry(t, sensorA, 4, noon.Add(time.Hour)))
	if ids := hitIDs(inRange(t, x, noon.Add(time.Hour), end).hits); !slices.Equal(ids, []string{sensorA}) {
		t.Fatalf("after a newer write = %v; want [%s]", ids, sensorA)
	}
}

// TestDamagedValueRefusedAndRemoved: a value that does not decode is refused with the decoder's
// state contract error and changes nothing; removing it, as the component does once it has
// reported the damage, takes the entity's earlier time out and holds the damaged revision, so an
// older write stays ignored.
func TestDamagedValueRefusedAndRemoved(t *testing.T) {
	x := newTestIndex(t)
	noon := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	mustApply(t, x, observedEntry(t, sensorA, 1, noon))
	err := x.apply(follower.Entry{Key: sensorA, Revision: 2, Value: []byte(`{not json`), Bytes: 9})
	var refused *graph.StateContractError
	if !errors.As(err, &refused) {
		t.Fatalf("apply of bytes that do not decode = %v; want a *graph.StateContractError", err)
	}
	if ids := hitIDs(inRange(t, x, noon, noon).hits); !slices.Equal(ids, []string{sensorA}) {
		t.Fatalf("after the refusal, before removal = %v; want [%s] unchanged", ids, sensorA)
	}
	x.removeDamaged(sensorA, 2)
	if got := inRange(t, x, noon, noon).hits; len(got) != 0 {
		t.Fatalf("after removal = %+v; want nothing", got)
	}
	mustApply(t, x, observedEntry(t, sensorA, 1, noon))
	if got := inRange(t, x, noon, noon).hits; len(got) != 0 {
		t.Fatalf("an older write after removal = %+v; want it ignored", got)
	}
}

// TestIndexGauges: two entities are observed, one of them also holding "yesterday", one has only a
// write time, one has an unusable time and the other observed entity is deleted; on the registry
// the collectors were registered on, indexed reads 1 for observed and 1 for write_fallback,
// unusable_times 1 and ignored_observations 1.
func TestIndexGauges(t *testing.T) {
	registry := metric.NewMetricsRegistry()
	metrics, err := newTemporalMetrics(registry)
	if err != nil {
		t.Fatalf("metrics: %v", err)
	}
	x := newIndex(metrics)
	const (
		withIgnored = "c360.time.test.plant.sensor.ignored"
		deleted     = "c360.time.test.plant.sensor.deleted"
		fallback    = "c360.time.test.plant.sensor.fallback"
		unusable    = "c360.time.test.plant.sensor.unusable"
	)
	obs := func(key string, object any) message.Triple {
		return triple(key, vocabulary.TimeObservationRecorded, object)
	}
	mustApply(t, x, stateEntry(t, withIgnored, 1, []message.Triple{obs(withIgnored, "2026-12-08T10:00:00Z"), obs(withIgnored, "yesterday")}, stamp))
	mustApply(t, x, stateEntry(t, deleted, 2, []message.Triple{obs(deleted, 1765188000.0)}, stamp))
	mustApply(t, x, stateEntry(t, fallback, 3, nil, stamp))
	mustApply(t, x, stateEntry(t, unusable, 4, []message.Triple{obs(unusable, true)}, stamp))
	mustApply(t, x, deleteEntry(deleted, 5))

	families, err := registry.PrometheusRegistry().Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	got := map[string]float64{}
	for _, family := range families {
		for _, m := range family.GetMetric() {
			name := family.GetName()
			for _, label := range m.GetLabel() {
				name += "{" + label.GetName() + "=" + label.GetValue() + "}"
			}
			got[name] = m.GetGauge().GetValue()
		}
	}
	want := map[string]float64{
		"semengine_graph_index_temporal_indexed{source=observed}":       1,
		"semengine_graph_index_temporal_indexed{source=write_fallback}": 1,
		"semengine_graph_index_temporal_unusable_times":                 1,
		"semengine_graph_index_temporal_ignored_observations":           1,
	}
	for name, value := range want {
		if v, ok := got[name]; !ok || v != value {
			t.Errorf("%s = %v (present %t); want %v", name, v, ok, value)
		}
	}
}

// TestReplyOrderLimitTruncated: eight entities match, applied in no particular order, two of them
// at one time. A limit of 2 answers the two earliest, the tie broken by the smaller ID, each with
// its time, with truncated true, on every one of twenty searches; a limit of 7 is still truncated;
// a limit of 8 answers all eight in order, not truncated; no limit means 100.
func TestReplyOrderLimitTruncated(t *testing.T) {
	x := newTestIndex(t)
	base := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	// The expected order, written out: minutes after base, then the ID suffix.
	want := []graph.TemporalHit{
		{EntityID: "c360.time.test.plant.sensor.g", Time: base.Add(1 * time.Minute)},
		{EntityID: "c360.time.test.plant.sensor.h", Time: base.Add(1 * time.Minute)},
		{EntityID: "c360.time.test.plant.sensor.a", Time: base.Add(2 * time.Minute)},
		{EntityID: "c360.time.test.plant.sensor.f", Time: base.Add(3 * time.Minute)},
		{EntityID: "c360.time.test.plant.sensor.b", Time: base.Add(4 * time.Minute)},
		{EntityID: "c360.time.test.plant.sensor.e", Time: base.Add(5 * time.Minute)},
		{EntityID: "c360.time.test.plant.sensor.c", Time: base.Add(6 * time.Minute)},
		{EntityID: "c360.time.test.plant.sensor.d", Time: base.Add(7 * time.Minute)},
	}
	for i, j := range []int{5, 1, 7, 3, 0, 6, 2, 4} {
		mustApply(t, x, observedEntry(t, want[j].EntityID, uint64(i+1), want[j].Time))
	}
	ask := func(limit int) found {
		t.Helper()
		q, err := parseRange([]byte(`{"start_time":"2026-12-08T00:00:00Z","end_time":"2026-12-08T01:00:00Z","limit":` + jsonInt(limit) + `}`))
		if err != nil {
			t.Fatalf("limit %d refused: %v", limit, err)
		}
		result, err := x.search(context.Background(), q.match, q.limit)
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		return result
	}
	for range 20 {
		if got := ask(2); !slices.Equal(got.hits, want[:2]) || !got.truncated {
			t.Fatalf("limit 2 = %+v, truncated %t; want %+v, truncated", got.hits, got.truncated, want[:2])
		}
	}
	for limit, truncated := range map[int]bool{7: true, 8: false, 0: false} {
		wantHits := want[:min(limit, len(want))]
		if limit == 0 {
			wantHits = want
		}
		if got := ask(limit); !slices.Equal(got.hits, wantHits) || got.truncated != truncated {
			t.Errorf("limit %d = %+v, truncated %t; want %+v, truncated %t", limit, got.hits, got.truncated, wantHits, truncated)
		}
	}
}

func jsonInt(v int) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
