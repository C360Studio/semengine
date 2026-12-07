//go:build integration

package graphindexspatial

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/errs"
)

// TestServesExactlyTheDeclaredVerbs: graph-index-spatial holds one request subscription per row
// the verb table declares for it, bounds and polygon, and each row's subject reaches its own
// handler: bounds refuses a polygon key it does not define, and polygon a north key, each by name.
func TestServesExactlyTheDeclaredVerbs(t *testing.T) {
	client := fixtureClient(t)
	ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)

	foreign := map[string]string{"bounds": "polygon", "polygon": "north"}
	var rows []string
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder != graph.ResponderGraphIndexSpatial {
			continue
		}
		rows = append(rows, verb.Name)
		other, ok := foreign[verb.Name]
		if !ok || !verb.Enveloped {
			t.Errorf("the table declares %+v for graph-index-spatial; want only the enveloped bounds and polygon", verb)
			continue
		}
		raw, err := client.RequestClassified(t.Context(), verb.Subject, []byte(`{"`+other+`":1}`), requestBound)
		refused := refusal(t, verb.Subject, raw, err, errs.ErrorInvalid, graph.ErrorCodeInvalidRequest)
		if !strings.Contains(refused.Error(), `"`+other+`"`) {
			t.Errorf("%s: refusal %q does not name %s", verb.Subject, refused, other)
		}
	}
	// Start subscribed on this goroutine before it returned.
	if !slices.Equal(rows, []string{"bounds", "polygon"}) || len(c.subscriptions) != len(rows) {
		t.Errorf("table rows %v, subscriptions %d; want bounds and polygon, one subscription each", rows, len(c.subscriptions))
	}
}

// TestChecksBeforePosition: while the initial build cannot complete, a malformed request on
// either verb is refused invalid_request, not index_not_ready: the request is checked before the
// follower's position is asked. Each kind of check is one row: the strict decode, the limit, and
// the verb's own rule.
func TestChecksBeforePosition(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	startGated(t, client, states, "c360.geo.test.fleet.drone.a", "c360.geo.test.fleet.drone.damaged")

	square := `{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,1],[0,0]]]}`
	for _, q := range []struct{ verb, body string }{
		{"bounds", `{"north":1,"south":0,"east":1,"west":0,"nrth":2}`},
		{"bounds", `{"north":1,"south":0,"east":1,"west":0,"limit":1001}`},
		{"bounds", `{"north":0,"south":1,"east":1,"west":0}`},
		{"polygon", `{"polygon":` + square + `,"north":1}`},
		{"polygon", `{"polygon":` + square + `,"limit":-1}`},
		{"polygon", `{"polygon":{"type":"LineString","coordinates":[[0,0],[1,1]]}}`},
	} {
		raw, err := ask(t, client, q.verb, q.body)
		refusal(t, "while not ready: "+q.verb+" "+q.body, raw, err, errs.ErrorInvalid, graph.ErrorCodeInvalidRequest)
	}
}

// TestQueryWithheldUntilBuilt: while the initial build cannot complete, a well-formed request on
// either verb is refused transient index_not_ready, also when its min_revision is above every
// revision; readiness is asked before min_revision. Once the build completes the same requests
// are answered, producer graph-index-spatial, the located entity in the answer and the damaged one
// counted.
func TestQueryWithheldUntilBuilt(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	const a = "c360.geo.test.fleet.drone.a"
	c, g := startGated(t, client, states, a, "c360.geo.test.fleet.drone.damaged")

	for _, q := range []struct{ verb, body string }{
		{"bounds", world},
		{"polygon", worldPolygon},
		{"bounds", `{"north":90,"south":-90,"east":180,"west":-180,"min_revision":1000000}`},
		{"polygon", strings.TrimSuffix(worldPolygon, "}") + `,"min_revision":1000000}`},
	} {
		raw, err := ask(t, client, q.verb, q.body)
		refusal(t, "during the build: "+q.verb+" "+q.body, raw, err, errs.ErrorTransient, graph.ErrorCodeIndexNotReady)
	}
	g.open()

	await(t, "the follower ready once the build completes",
		func(ctx context.Context) (error, error) { return c.follower.Load().QueryReady(ctx), nil },
		func(err error) bool { return err == nil })
	for _, q := range []struct{ verb, body string }{{"bounds", world}, {"polygon", worldPolygon}} {
		reply := answer(t, client, q.verb, q.body)
		if ids := hitIDsOf(reply.Data); !slices.Equal(ids, []string{a}) || reply.Producer != graph.ResponderGraphIndexSpatial ||
			reply.DamagedEntities != 1 {
			t.Errorf("%s after the build = %+v (producer %q, damaged %d); want [%s], graph-index-spatial, 1",
				q.verb, reply.Data, reply.Producer, reply.DamagedEntities, a)
		}
	}
}

// TestMinRevisionBoundary: with the follower at revision R, a min_revision of R is answered with
// indexed_revision at or above R on either verb, and R+1 is refused transient
// revision_not_reached with detail indexed_revision R, never waited for.
func TestMinRevisionBoundary(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)
	putAt(t, states, "c360.geo.test.fleet.drone.a", 1, 1)
	r := putAt(t, states, "c360.geo.test.fleet.drone.b", 2, 2)
	awaitApplied(t, c, r)

	with := func(body string, rev uint64) string {
		return strings.TrimSuffix(body, "}") + fmt.Sprintf(`,"min_revision":%d}`, rev)
	}
	for _, q := range []struct{ verb, body string }{{"bounds", world}, {"polygon", worldPolygon}} {
		reply := answer(t, client, q.verb, with(q.body, r))
		if reply.IndexedRevision < r || len(reply.Data.Results) != 2 {
			t.Errorf("%s min_revision %d: indexed_revision %d, %d hits; want at or above %d, 2 hits",
				q.verb, r, reply.IndexedRevision, len(reply.Data.Results), r)
		}
		raw, err := ask(t, client, q.verb, with(q.body, r+1))
		refused := refusal(t, q.verb+" min_revision R+1", raw, err, errs.ErrorTransient, graph.ErrorCodeRevisionNotReached)
		if reached := refused.Detail["indexed_revision"]; reached != float64(r) {
			t.Errorf("%s detail indexed_revision = %v; want %d", q.verb, reached, r)
		}
	}
}

// TestReplyProducerIsResponder: the producer of both verbs' replies, the responder the verb table
// names for them and the one GRAPH_STATUS key graph-index-spatial publishes are one name.
func TestReplyProducerIsResponder(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)
	awaitApplied(t, c, putAt(t, states, "c360.geo.test.fleet.drone.a", 1, 1))

	for _, q := range []struct{ verb, body string }{{"bounds", world}, {"polygon", worldPolygon}} {
		if producer := answer(t, client, q.verb, q.body).Producer; producer != graph.ResponderGraphIndexSpatial {
			t.Errorf("%s producer = %q; want %q", q.verb, producer, graph.ResponderGraphIndexSpatial)
		}
	}
	status, err := kvcatalog.EnsureCatalogBucket(t.Context(), client, graph.BucketGraphStatus)
	if err != nil {
		t.Fatalf("open %s: %v", graph.BucketGraphStatus, err)
	}
	// The follower publishes once when its Run starts, which Start began.
	keys := await(t, "graph-index-spatial's readiness published", func(ctx context.Context) ([]string, error) {
		lister, err := status.ListKeys(ctx)
		if err != nil {
			return nil, nil
		}
		var keys []string
		for k := range lister.Keys() {
			keys = append(keys, k)
		}
		return keys, nil
	}, func(keys []string) bool { return len(keys) > 0 })
	if !slices.Equal(keys, []string{graph.ResponderGraphIndexSpatial}) || readiness.KeyGraphIndexSpatial != graph.ResponderGraphIndexSpatial {
		t.Fatalf("GRAPH_STATUS keys = %v; want only %q", keys, graph.ResponderGraphIndexSpatial)
	}
	entry, err := status.Get(t.Context(), graph.ResponderGraphIndexSpatial)
	if err != nil {
		t.Fatalf("get %s: %v", graph.ResponderGraphIndexSpatial, err)
	}
	var envelope graph.IndexStatusResponse
	if err := json.Unmarshal(entry.Value(), &envelope); err != nil {
		t.Fatalf("decode the envelope %s: %v", entry.Value(), err)
	}
}

// TestQueryRefusedPastItsDeadline: after the initial build, a handler called with a context that
// has already ended is refused by its search, transient internal naming the bound, not by the
// follower's readiness, and sends no results.
func TestQueryRefusedPastItsDeadline(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)
	awaitApplied(t, c, putAt(t, states, "c360.geo.test.fleet.drone.a", 1, 1))

	ended, cancel := context.WithCancel(t.Context())
	cancel()
	for verb, handle := range map[string]func(context.Context, []byte) ([]byte, error){
		"bounds": c.handleBounds, "polygon": c.handlePolygon,
	} {
		body := map[string]string{"bounds": world, "polygon": worldPolygon}[verb]
		reply, err := handle(ended, []byte(body))
		refused := refusal(t, verb+" with an ended context", reply, err, errs.ErrorTransient, graph.ErrorCodeInternal)
		if !strings.Contains(refused.Error(), "5s bound") || reply != nil {
			t.Errorf("%s: %q, reply %s; want the bound named and no reply", verb, refused, reply)
		}
	}
}

// TestAnswerRefusedWhenContextEndsBeforeItReturns: after the initial build, a context that ends
// while the query is under way, here from the match function as the scan tests the only located
// entity, after the scan's last early check, is refused transient internal with no reply, on both
// verbs. The refusal can only come from the check answer makes after building the reply, which is
// the last thing it does before returning; the match function runs inside answer, so the cancel is
// ordered before it.
func TestAnswerRefusedWhenContextEndsBeforeItReturns(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)
	awaitApplied(t, c, putAt(t, states, "c360.geo.test.fleet.drone.a", 1, 1))

	for verb, parse := range map[string]func([]byte) (spatialQuery, error){
		"bounds": parseBounds, "polygon": parsePolygon,
	} {
		q, err := parse([]byte(map[string]string{"bounds": world, "polygon": worldPolygon}[verb]))
		if err != nil {
			t.Fatalf("%s: parse: %v", verb, err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		matches := q.match
		q.match = func(lat, lon float64) bool { cancel(); return matches(lat, lon) }
		reply, err := c.answer(ctx, q)
		refused := refusal(t, verb+" with a context ended during the query", reply, err, errs.ErrorTransient, graph.ErrorCodeInternal)
		if !strings.Contains(refused.Error(), "5s bound") || reply != nil {
			t.Errorf("%s: %q, reply %s; want the bound named and no reply", verb, refused, reply)
		}
	}
}

// TestReplyOrderLimitTruncated: eight entities at one place, written in no particular order. A
// limit of 2 answers the two smallest IDs, ascending, with truncated true, on every one of twenty
// asks of either verb; a limit of 7 is still truncated; a limit of 8 answers all eight, not
// truncated; no limit means 100.
func TestReplyOrderLimitTruncated(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)
	var last uint64
	var ids []string
	for _, suffix := range []string{"f", "c", "h", "a", "e", "g", "b", "d"} {
		id := "c360.geo.test.fleet.drone." + suffix
		ids = append(ids, id)
		last = putAt(t, states, id, 5, 5)
	}
	slices.Sort(ids)
	awaitApplied(t, c, last)

	box := func(limit int) string {
		return fmt.Sprintf(`{"north":6,"south":4,"east":6,"west":4,"limit":%d}`, limit)
	}
	poly := func(limit int) string {
		return fmt.Sprintf(`{"polygon":{"type":"Polygon","coordinates":[[[4,4],[6,4],[6,6],[4,6],[4,4]]]},"limit":%d}`, limit)
	}
	for _, q := range []struct {
		verb string
		body func(int) string
	}{{"bounds", box}, {"polygon", poly}} {
		for range 20 {
			got := answer(t, client, q.verb, q.body(2)).Data
			if !slices.Equal(hitIDsOf(got), ids[:2]) || !got.Truncated {
				t.Fatalf("%s limit 2 = %+v; want %v, truncated", q.verb, got, ids[:2])
			}
		}
		for limit, truncated := range map[int]bool{7: true, 8: false, 0: false} {
			got := answer(t, client, q.verb, q.body(limit)).Data
			want := ids[:min(limit, len(ids))]
			if limit == 0 {
				want = ids
			}
			if !slices.Equal(hitIDsOf(got), want) || got.Truncated != truncated {
				t.Errorf("%s limit %d = %+v; want %v, truncated %t", q.verb, limit, got, want, truncated)
			}
		}
	}
}

// TestBoundsAcrossAntimeridian: a box across the antimeridian is answered whichever way the
// caller writes it, west above east or east past 180, and holds the entities either side of the
// 180th meridian and none beyond its edges.
func TestBoundsAcrossAntimeridian(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)
	const (
		east = "c360.geo.test.fleet.drone.east"
		west = "c360.geo.test.fleet.drone.west"
		far  = "c360.geo.test.fleet.drone.far"
	)
	putAt(t, states, east, 0, 179.5)
	putAt(t, states, west, 0, -179.5)
	awaitApplied(t, c, putAt(t, states, far, 0, 178.5))

	for _, body := range []string{
		`{"north":1,"south":-1,"east":-179,"west":179}`,
		`{"north":1,"south":-1,"east":181,"west":179}`,
	} {
		if ids := hitIDsOf(answer(t, client, "bounds", body).Data); !slices.Equal(ids, []string{east, west}) {
			t.Errorf("bounds %s = %v; want [%s %s]", body, ids, east, west)
		}
	}
}

// TestPolygonQuery: a polygon with a hole answers the entities inside its outer ring and not in
// the hole, each at its indexed position with its altitude; a polygon of 1,000 positions, the
// ceiling, is answered.
func TestPolygonQuery(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)
	const (
		inside  = "c360.geo.test.fleet.drone.inside"
		hole    = "c360.geo.test.fleet.drone.hole"
		outside = "c360.geo.test.fleet.drone.outside"
		high    = "c360.geo.test.fleet.drone.high"
	)
	putAt(t, states, inside, 2, 2)
	putAt(t, states, hole, 5, 5)
	putAt(t, states, outside, 5, 11)
	awaitApplied(t, c, putTriples(t, states, high, append(at(high, 8, 8), triple(high, "geo.location.altitude", 120.5))))

	reply := answer(t, client, "polygon",
		`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[10,0],[10,10],[0,10],[0,0]],[[4,4],[6,4],[6,6],[4,6],[4,4]]]}}`)
	want := []graph.SpatialHit{{EntityID: high, Lat: 8, Lon: 8, Alt: 120.5}, {EntityID: inside, Lat: 2, Lon: 2}}
	if !slices.Equal(reply.Data.Results, want) || reply.Data.Truncated {
		t.Errorf("polygon with a hole = %+v; want %+v", reply.Data, want)
	}

	ceiling := answer(t, client, "polygon", `{"polygon":{"type":"Polygon","coordinates":[`+ring(1000, 11, 5, 0.5)+`]}}`)
	if ids := hitIDsOf(ceiling.Data); !slices.Equal(ids, []string{outside}) {
		t.Errorf("a polygon of 1,000 positions around (5, 11) = %v; want [%s]", ids, outside)
	}
}
