//go:build integration

package graphindextemporal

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
)

// scaleKeys is the size of the store BenchmarkTemporalAtScale measures the index's shortcuts on.
const scaleKeys = 1_000_000

// BenchmarkTemporalAtScale measures the costs the index's shortcuts trade for, on a store of
// scaleKeys ENTITY_STATES keys, every one with its own write time and no observation, so every
// entity is indexed: the heap the index adds, the time from Start until queries are answered, one
// query whose range holds every entity, and how long a write waits to be applied while such queries
// run back to back, beside the same write's wait with no query running. It is a measurement, not a
// test: run it once, by hand, and read its log.
//
//	go test -tags integration -run '^$' -bench '^BenchmarkTemporalAtScale$' -benchtime 1x -timeout 30m \
//	  ./processor/graph-index-temporal/
func BenchmarkTemporalAtScale(b *testing.B) {
	client := natsfixture.Open(b, shared.Reset(b), openClient)
	states, err := kvcatalog.EnsureCatalogBucket(b.Context(), client, graph.BucketEntityStates)
	if err != nil {
		b.Fatalf("ensure %s: %v", graph.BucketEntityStates, err)
	}
	js, err := client.JetStream()
	if err != nil {
		b.Fatalf("JetStream: %v", err)
	}

	// Each entity carries one name triple and a write time of its own, one second apart, so the
	// full-range query sorts a million distinct times. The write time is set in the stored state
	// directly, as graph-ingest stamps it on every write.
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	value := func(i int) []byte {
		id := fmt.Sprintf("c360.time.scale.fleet.drone.%07d", i)
		at := base.Add(time.Duration(i) * time.Second)
		triples := []message.Triple{{Subject: id, Predicate: "test.fleet.name", Object: id, Source: "test", Timestamp: at}}
		data, err := json.Marshal(graph.EntityState{ID: id, Triples: triples, UpdatedAt: at})
		if err != nil {
			b.Fatalf("marshal: %v", err)
		}
		return data
	}
	fill := time.Now()
	for i := range scaleKeys {
		if _, err := js.PublishAsync(fmt.Sprintf("$KV.%s.c360.time.scale.fleet.drone.%07d", graph.BucketEntityStates, i), value(i)); err != nil {
			b.Fatalf("publish %d: %v", i, err)
		}
		if i%10_000 == 9_999 {
			<-js.PublishAsyncComplete()
		}
	}
	<-js.PublishAsyncComplete()
	b.Logf("filled %d keys, each with a write time, in %v", scaleKeys, time.Since(fill).Round(time.Millisecond))

	heap := func() uint64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	built, err := CreateGraphIndexTemporal(json.RawMessage(`{}`), component.Dependencies{
		NATSClient: client, MetricsRegistry: metric.NewMetricsRegistry(), Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		b.Fatalf("CreateGraphIndexTemporal: %v", err)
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

	query := func() (time.Duration, graph.TemporalData) {
		begin := time.Now()
		raw, err := client.RequestClassified(b.Context(), subject(b), []byte(everything), requestBound)
		took := time.Since(begin)
		if err != nil {
			b.Fatalf("range: %v", err)
		}
		var reply graph.QueryResponse[graph.TemporalData]
		if err := json.Unmarshal(raw, &reply); err != nil {
			b.Fatalf("range: %v", err)
		}
		return took, reply.Data
	}
	rangeTook, rangeData := query()
	b.Logf("range query over every entity: %v (%d results, truncated %t, unusable_times %d)",
		rangeTook.Round(time.Microsecond), len(rangeData.Results), rangeData.Truncated, rangeData.UnusableTimes)

	// A write's wait to be applied: from its Put until the follower's floor reaches its revision.
	applied := func(i int) time.Duration {
		begin := time.Now()
		rev, err := states.Put(b.Context(), fmt.Sprintf("c360.time.scale.fleet.drone.%07d", i), value(i))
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

	// Two callers ask the full-range query back to back, so a scan holds the index nearly all the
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
				query()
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
	b.Logf("a write's wait to be applied while range queries run back to back: worst %v, mean %v over %d writes (%d queries)",
		worst.Round(time.Microsecond), (total / writes).Round(time.Microsecond), writes, queries.Load())
	b.ReportMetric(ready.Seconds(), "ready_s")
	b.ReportMetric(float64(after-before)/(1<<20), "heap_MiB")
	b.ReportMetric(float64(rangeTook.Microseconds())/1000, "range_ms")
	b.ReportMetric(float64(worst.Microseconds())/1000, "delivery_wait_ms")
}
