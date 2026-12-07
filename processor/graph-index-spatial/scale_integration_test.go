//go:build integration

package graphindexspatial

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/vocabulary"
)

// Scale of BenchmarkSpatialAtScale: the store the design's shortcuts are measured on.
const (
	scaleKeys    = 1_000_000
	scaleLocated = 100_000 // every tenth key
)

// BenchmarkSpatialAtScale measures the costs the index's two shortcuts trade for, on a store of
// scaleKeys ENTITY_STATES keys of which scaleLocated are located: the heap the index adds, the time
// from Start until queries are answered, one bounds query and one polygon query of 1,000 positions
// with every located entity in its box, and how long a write waits to be applied while that polygon
// query runs, beside the same write's wait with no query running. It is a measurement, not a test:
// run it once, by hand, and read its log.
//
//	go test -tags integration -run '^$' -bench '^BenchmarkSpatialAtScale$' -benchtime 1x -timeout 30m \
//	  ./processor/graph-index-spatial/
func BenchmarkSpatialAtScale(b *testing.B) {
	client := natsfixture.Open(b, shared.Reset(b), openClient)
	states, err := kvcatalog.EnsureCatalogBucket(b.Context(), client, graph.BucketEntityStates)
	if err != nil {
		b.Fatalf("ensure %s: %v", graph.BucketEntityStates, err)
	}
	js, err := client.JetStream()
	if err != nil {
		b.Fatalf("JetStream: %v", err)
	}

	// Located entities sit on a grid inside [-60, 60] by [-60, 60], inside the polygon below; the
	// rest carry one name triple, as most of a real store's entities have no location.
	stamp := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	value := func(i int) []byte {
		id := fmt.Sprintf("c360.geo.scale.fleet.drone.%07d", i)
		triples := []message.Triple{{Subject: id, Predicate: "test.fleet.name", Object: id, Source: "test", Timestamp: stamp}}
		if i%(scaleKeys/scaleLocated) == 0 {
			n := i / (scaleKeys / scaleLocated)
			lat, lon := -60+120*float64(n%316)/316, -60+120*float64(n/316)/316
			triples = append(triples,
				message.Triple{Subject: id, Predicate: vocabulary.GeoLocationLatitude, Object: lat, Source: "test", Timestamp: stamp},
				message.Triple{Subject: id, Predicate: vocabulary.GeoLocationLongitude, Object: lon, Source: "test", Timestamp: stamp})
		}
		data, err := json.Marshal(graph.EntityState{ID: id, Triples: triples, UpdatedAt: stamp})
		if err != nil {
			b.Fatalf("marshal: %v", err)
		}
		return data
	}
	fill := time.Now()
	for i := range scaleKeys {
		if _, err := js.PublishAsync(fmt.Sprintf("$KV.%s.c360.geo.scale.fleet.drone.%07d", graph.BucketEntityStates, i), value(i)); err != nil {
			b.Fatalf("publish %d: %v", i, err)
		}
		if i%10_000 == 9_999 {
			<-js.PublishAsyncComplete()
		}
	}
	<-js.PublishAsyncComplete()
	b.Logf("filled %d keys (%d located) in %v", scaleKeys, scaleLocated, time.Since(fill).Round(time.Millisecond))

	heap := func() uint64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	built, err := CreateGraphIndexSpatial(json.RawMessage(`{}`), component.Dependencies{
		NATSClient: client, MetricsRegistry: metric.NewMetricsRegistry(), Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		b.Fatalf("CreateGraphIndexSpatial: %v", err)
	}
	c := built.(*Component)
	if err := c.Initialize(); err != nil {
		b.Fatalf("Initialize: %v", err)
	}
	before := heap()
	start := time.Now()
	if err := c.Start(b.Context()); err != nil {
		b.Fatalf("Start: %v", err)
	}
	b.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), stopBound)
		defer cancel()
		if err := c.Stop(ctx); err != nil {
			b.Errorf("Stop: %v", err)
		}
	})
	if _, err := probe.Await(b.Context(), func(ctx context.Context) (error, error) {
		return c.follower.Load().QueryReady(ctx), nil
	}, func(err error) bool { return err == nil }); err != nil {
		b.Fatalf("await ready: %v", err)
	}
	ready := time.Since(start)
	after := heap()
	b.Logf("time to ready from Start: %v", ready.Round(time.Millisecond))
	b.Logf("heap: %.1f MiB before Start, %.1f MiB once ready, %.1f MiB added",
		float64(before)/(1<<20), float64(after)/(1<<20), (float64(after)-float64(before))/(1<<20))

	ask := func(verb, body string) (time.Duration, graph.SpatialData) {
		begin := time.Now()
		raw, err := client.RequestClassified(b.Context(), subjectOf(b, verb), []byte(body), requestBound)
		took := time.Since(begin)
		if err != nil {
			b.Fatalf("%s: %v", verb, err)
		}
		var reply graph.QueryResponse[graph.SpatialData]
		if err := json.Unmarshal(raw, &reply); err != nil {
			b.Fatalf("%s: %v", verb, err)
		}
		return took, reply.Data
	}
	boundsTook, boundsData := ask("bounds", `{"north":61,"south":-61,"east":61,"west":-61,"limit":1000}`)
	b.Logf("bounds query over every located entity: %v (%d results, truncated %t)",
		boundsTook.Round(time.Microsecond), len(boundsData.Results), boundsData.Truncated)

	// A ring of 1,000 positions on a circle of radius 89 around (0, 0): every located entity is in
	// its bounding box and inside it, so each meets all 1,000 edges.
	polygon := fmt.Sprintf(`{"polygon":{"type":"Polygon","coordinates":[%s]},"limit":1000}`, ring(1000, 0, 0, 89))
	polygonTook, polygonData := ask("polygon", polygon)
	b.Logf("polygon query, 1,000 positions, every located entity in its box: %v (%d results, truncated %t)",
		polygonTook.Round(time.Microsecond), len(polygonData.Results), polygonData.Truncated)

	// A write's wait to be applied: from its Put until the follower's floor reaches its revision.
	applied := func(i int) time.Duration {
		begin := time.Now()
		rev, err := states.Put(b.Context(), fmt.Sprintf("c360.geo.scale.fleet.drone.%07d", i), value(i))
		if err != nil {
			b.Fatalf("put: %v", err)
		}
		// Spun rather than polled at probe's 20 ms, which would hide a wait shorter than that.
		for c.follower.Load().Indexed() < rev {
			runtime.Gosched()
		}
		return time.Since(begin)
	}
	b.Logf("a write's wait to be applied, no query running: %v", applied(0).Round(time.Microsecond))

	// Two callers ask the polygon query back to back, so a scan holds the index nearly all the
	// time; each write is made once both have answered at least once, and its delivery waits for
	// the scan in progress.
	stop := make(chan struct{})
	running := make(chan struct{}, 2)
	var callers sync.WaitGroup
	var queries atomic.Int64
	for range 2 {
		callers.Go(func() {
			first := true
			for {
				select {
				case <-stop:
					return
				default:
				}
				ask("polygon", polygon)
				queries.Add(1)
				if first {
					first = false
					running <- struct{}{}
				}
			}
		})
	}
	<-running
	<-running
	var worst, total time.Duration
	const writes = 10
	for i := range writes {
		wait := applied(10 * (i + 1))
		worst, total = max(worst, wait), total+wait
	}
	close(stop)
	callers.Wait()
	b.Logf("a write's wait to be applied while polygon queries run back to back: worst %v, mean %v over %d writes (%d queries)",
		worst.Round(time.Microsecond), (total / writes).Round(time.Microsecond), writes, queries.Load())
	wait := worst
	b.ReportMetric(ready.Seconds(), "ready_s")
	b.ReportMetric(float64(after-before)/(1<<20), "heap_MiB")
	b.ReportMetric(float64(boundsTook.Microseconds())/1000, "bounds_ms")
	b.ReportMetric(float64(polygonTook.Microseconds())/1000, "polygon_ms")
	b.ReportMetric(float64(wait.Microseconds())/1000, "delivery_wait_ms")
}

// subjectOf is the subject the verb table declares for graph-index-spatial's verb.
func subjectOf(tb testing.TB, verb string) string {
	tb.Helper()
	for _, v := range graph.QueryVerbs() {
		if v.Responder == graph.ResponderGraphIndexSpatial && v.Name == verb {
			return v.Subject
		}
	}
	tb.Fatalf("graph.QueryVerbs declares no %s verb for graph-index-spatial", verb)
	return ""
}
