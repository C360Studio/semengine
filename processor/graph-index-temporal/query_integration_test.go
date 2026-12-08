//go:build integration

package graphindextemporal

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/errs"
)

// TestChecksBeforePosition: while the initial build cannot complete, a malformed range request
// is refused invalid_request, not index_not_ready: the request is checked before the follower's
// position is asked. Each kind of check is one row: the strict decode, an absent and a null time,
// the order of the times, and the limit at either side of its range.
func TestChecksBeforePosition(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	startGated(t, client, states, "c360.time.test.plant.sensor.a", "c360.time.test.plant.sensor.damaged")

	const start, end = `"start_time":"2026-12-08T10:00:00Z"`, `"end_time":"2026-12-08T11:00:00Z"`
	for _, body := range []string{
		`{` + start + `,` + end + `,"nope":1}`,
		`{` + end + `}`,
		`{` + start + `,"end_time":null}`,
		`{"start_time":"2026-12-08T11:00:01Z",` + end + `}`,
		`{` + start + `,` + end + `,"limit":-1}`,
		`{` + start + `,` + end + `,"limit":1001}`,
	} {
		raw, err := ask(t, client, body)
		refusal(t, "while not ready: "+body, raw, err, errs.ErrorInvalid, graph.ErrorCodeInvalidRequest)
	}
}

// TestQueryWithheldUntilBuilt: while the initial build cannot complete, a well-formed range
// request is refused transient index_not_ready, also when its min_revision is above every
// revision; readiness is asked before min_revision. Once the build completes the same request is
// answered, producer graph-index-temporal, the timed entity in the answer and the damaged one
// counted.
func TestQueryWithheldUntilBuilt(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	const a = "c360.time.test.plant.sensor.a"
	c, g := startGated(t, client, states, a, "c360.time.test.plant.sensor.damaged")

	for _, body := range []string{everything, strings.TrimSuffix(everything, "}") + `,"min_revision":1000000}`} {
		raw, err := ask(t, client, body)
		refusal(t, "during the build: "+body, raw, err, errs.ErrorTransient, graph.ErrorCodeIndexNotReady)
	}
	g.open()

	await(t, "the follower ready once the build completes",
		func(ctx context.Context) (error, error) { return c.follower.Load().QueryReady(ctx), nil },
		func(err error) bool { return err == nil })
	reply := answer(t, client, everything)
	if want := []graph.TemporalHit{{EntityID: a, Time: hour1}}; !sameHits(reply.Data.Results, want) ||
		reply.Producer != graph.ResponderGraphIndexTemporal || reply.DamagedEntities != 1 {
		t.Errorf("after the build = %+v (producer %q, damaged %d); want %+v, graph-index-temporal, 1",
			reply.Data, reply.Producer, reply.DamagedEntities, want)
	}
}

// TestMinRevisionBoundary: with the follower at revision R, a min_revision of R is answered with
// indexed_revision at or above R, and R+1 is refused transient revision_not_reached with detail
// indexed_revision R, never waited for.
func TestMinRevisionBoundary(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startTemporal(t, client, metric.NewMetricsRegistry(), nil)
	putObserved(t, states, "c360.time.test.plant.sensor.a", hour1)
	r := putObserved(t, states, "c360.time.test.plant.sensor.b", hour2)
	awaitApplied(t, c, r)

	with := func(rev uint64) string {
		return strings.TrimSuffix(everything, "}") + fmt.Sprintf(`,"min_revision":%d}`, rev)
	}
	reply := answer(t, client, with(r))
	if reply.IndexedRevision < r || len(reply.Data.Results) != 2 {
		t.Errorf("min_revision %d: indexed_revision %d, %d hits; want at or above %d, 2 hits",
			r, reply.IndexedRevision, len(reply.Data.Results), r)
	}
	raw, err := ask(t, client, with(r+1))
	refused := refusal(t, "min_revision R+1", raw, err, errs.ErrorTransient, graph.ErrorCodeRevisionNotReached)
	if reached := refused.Detail["indexed_revision"]; reached != float64(r) {
		t.Errorf("detail indexed_revision = %v; want %d", reached, r)
	}
}

// TestReplyProducerIsResponder: the producer of the range verb's replies, the responder the verb
// table names for it and the one GRAPH_STATUS key graph-index-temporal publishes are one name.
func TestReplyProducerIsResponder(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startTemporal(t, client, metric.NewMetricsRegistry(), nil)
	awaitApplied(t, c, putObserved(t, states, "c360.time.test.plant.sensor.a", hour1))

	if producer := answer(t, client, everything).Producer; producer != graph.ResponderGraphIndexTemporal {
		t.Errorf("producer = %q; want %q", producer, graph.ResponderGraphIndexTemporal)
	}
	status, err := kvcatalog.EnsureCatalogBucket(t.Context(), client, graph.BucketGraphStatus)
	if err != nil {
		t.Fatalf("open %s: %v", graph.BucketGraphStatus, err)
	}
	// The follower publishes once when its Run starts, which Start began.
	keys := await(t, "graph-index-temporal's readiness published", func(ctx context.Context) ([]string, error) {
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
	if !slices.Equal(keys, []string{graph.ResponderGraphIndexTemporal}) || readiness.KeyGraphIndexTemporal != graph.ResponderGraphIndexTemporal {
		t.Fatalf("GRAPH_STATUS keys = %v; want only %q", keys, graph.ResponderGraphIndexTemporal)
	}
	entry, err := status.Get(t.Context(), graph.ResponderGraphIndexTemporal)
	if err != nil {
		t.Fatalf("get %s: %v", graph.ResponderGraphIndexTemporal, err)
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
	c := startTemporal(t, client, metric.NewMetricsRegistry(), nil)
	awaitApplied(t, c, putObserved(t, states, "c360.time.test.plant.sensor.a", hour1))

	ended, cancel := context.WithCancel(t.Context())
	cancel()
	reply, err := c.handleRange(ended, []byte(everything))
	refused := refusal(t, "range with an ended context", reply, err, errs.ErrorTransient, graph.ErrorCodeInternal)
	if !strings.Contains(refused.Error(), "5s bound") || reply != nil {
		t.Errorf("%q, reply %s; want the bound named and no reply", refused, reply)
	}
}

// TestAnswerRefusedWhenContextEndsBeforeItReturns: after the initial build, a context that ends
// while the query is under way, here from the match function as the scan tests the only timed
// entity, after the scan's last early check, is refused transient internal with no reply. The
// refusal can only come from the check answer makes after building the reply, which is the last
// thing it does before returning; the match function runs inside answer, so the cancel is ordered
// before it.
func TestAnswerRefusedWhenContextEndsBeforeItReturns(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startTemporal(t, client, metric.NewMetricsRegistry(), nil)
	awaitApplied(t, c, putObserved(t, states, "c360.time.test.plant.sensor.a", hour1))

	q, err := parseRange([]byte(everything))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	matches := q.match
	q.match = func(at time.Time) bool { cancel(); return matches(at) }
	reply, err := c.answer(ctx, q)
	refused := refusal(t, "range with a context ended during the query", reply, err, errs.ErrorTransient, graph.ErrorCodeInternal)
	if !strings.Contains(refused.Error(), "5s bound") || reply != nil {
		t.Errorf("%q, reply %s; want the bound named and no reply", refused, reply)
	}
}
