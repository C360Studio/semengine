//go:build integration

package graphindex

import (
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
)

// TestProbePlateau765 samples the indexed revision during a warm restart, with and without
// coalesce_ms, and with the whole seed written again while the restart replays.
func TestProbePlateau765(t *testing.T) {
	total := envInt(t, "PROBE_108_SIZE", 200)
	// Own server: a store of its own size.
	f := natsfixture.New(t)
	if err := f.Start(t.Context()); err != nil {
		t.Fatalf("start server: %v", err)
	}
	client := natsfixture.Open(t, f.URL(), openClient)
	states := ensureEntityStates(t, client)
	putAll108(t, states, total)
	last := uint64(total)

	run := func(phase string, workers, coalesce int, resend bool) {
		t.Helper()
		c, _ := newIndex(t, client, fmt.Sprintf(`{"workers": %d, "coalesce_ms": %d}`, workers, coalesce))
		base := last - uint64(total) // the lowest stored revision is base+1
		target := last
		if resend {
			target += uint64(total)
		}
		start := time.Now()
		startComponent(t, c)
		var wg sync.WaitGroup
		var resent time.Duration
		if resend {
			wg.Go(func() { resent = putAll108(t, states, total) })
		}
		flw := c.follower.Load()
		type sample struct {
			at      time.Duration
			indexed uint64
		}
		var samples []sample
		var ready time.Duration
		for {
			indexed := flw.Indexed()
			samples = append(samples, sample{time.Since(start), indexed})
			if ready == 0 && flw.QueryReady(t.Context()) == nil {
				ready = time.Since(start)
			}
			if indexed >= target && ready > 0 {
				break
			}
			if t.Context().Err() != nil {
				t.Fatal(t.Context().Err())
			}
			time.Sleep(time.Millisecond)
		}
		wg.Wait()
		done := samples[len(samples)-1].at
		line := ""
		for _, pct := range []int{5, 10, 25, 50, 75, 90, 95, 99, 100} {
			at := done * time.Duration(pct) / 100
			i := sort.Search(len(samples), func(i int) bool { return samples[i].at >= at })
			got := int64(samples[i].indexed) - int64(base)
			line += fmt.Sprintf(" %d%%:%.1f%%", pct, 100*float64(max(got, 0))/float64(target-base))
		}
		ops := kvOperations(t, c)
		var lists float64
		for _, label := range indexRowLabels {
			lists += ops["list"][label]
		}
		t.Logf("RESULT %-20s n=%d workers=%d coalesce_ms=%d query_ready=%.2fs reached_target=%.2fs resent_in=%.2fs "+
			"listings=%.0f record_gets=%.0f failed=%d | indexed share of the revisions, by share of the time:%s",
			phase, total, workers, coalesce, ready.Seconds(), done.Seconds(), resent.Seconds(), lists,
			ops["get"]["record"], c.failedTotal(), line)
		last = target
		stopComponent(t, c)
	}
	run("cold-build", 16, 0, false)
	for range 3 {
		run("warm", 1, 0, false)
		run("warm", 1, 200, false)
	}
	for range 3 {
		run("resent-during", 1, 0, true)
		run("resent-during", 1, 200, true)
	}
}
