//go:build integration

package graphindex

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/vocabulary"
)

// TestProbeRestart108 measures a warm restart of graph-index with its per-entity records in place:
// the time from Start until queries are answered, and the KV operations it made. PROBE_108_SIZE is the
// number of stored entities (default 200) and PROBE_108_REPEATS the repeats of each phase (default 1).
func TestProbeRestart108(t *testing.T) {
	total, repeats := envInt(t, "PROBE_108_SIZE", 200), envInt(t, "PROBE_108_REPEATS", 1)
	// Own server: restarts the server mid-test.
	f := natsfixture.New(t)
	if err := f.Start(t.Context()); err != nil {
		t.Fatalf("start server: %v", err)
	}
	client := natsfixture.Open(t, f.URL(), openClient)
	states := ensureEntityStates(t, client)
	nc, err := nats.Connect(f.URL())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Logf("nats-server %s, nats.go %s, %s", nc.ConnectedServerVersion(), nats.Version, runtime.Version())
	nc.Close()
	t.Logf("seeded %d entities in %s", total, putAll108(t, states, total).Round(time.Millisecond))

	// The records are built once, on 16 lanes, since the cold build is not what is measured.
	restart := func(phase string, workers int, revision uint64) {
		t.Helper()
		c, _ := newIndex(t, client, fmt.Sprintf(`{"workers": %d}`, workers))
		// The cold build creates the index buckets, so they have no sequences to read before it.
		var sequences map[string]uint64
		if phase != "cold-build" {
			sequences = indexSequences(t, client)
		}
		load := loadAverage(t)
		start := time.Now()
		startComponent(t, c)
		started := time.Since(start)
		flw := c.follower.Load()
		for flw.Indexed() < revision || flw.QueryReady(t.Context()) != nil {
			if t.Context().Err() != nil {
				t.Fatalf("%s: %v", phase, t.Context().Err())
			}
			time.Sleep(time.Millisecond)
		}
		elapsed := time.Since(start)
		ops := kvOperations(t, c)
		var lists, puts float64
		for _, label := range indexRowLabels {
			lists += ops["list"][label]
			puts += ops["put"][label] + ops["delete"][label]
		}
		var appended uint64
		for bucket, seq := range indexSequences(t, client) {
			appended += seq - sequences[bucket]
		}
		t.Logf("RESULT %-22s n=%d workers=%-2d ready=%.3fs start_returned=%.3fs per_entity=%.3fms listings=%.0f "+
			"row_writes=%.0f record_gets=%.0f record_puts=%.0f index_messages=%d failed=%d load=%s",
			phase, total, workers, elapsed.Seconds(), started.Seconds(), elapsed.Seconds()*1000/float64(total), lists,
			puts, ops["get"]["record"], ops["put"]["record"], appended, c.failedTotal(), load)
		stopComponent(t, c)
	}
	last := uint64(total)
	restart("cold-build", 16, last)
	for range repeats {
		rawReplay(t, states, total)
	}
	for _, workers := range []int{1, 4, 16} {
		for range repeats {
			restart("warm", workers, last)
		}
	}
	// Every entity is sent again with equal statements while graph-index is down, as a producer that
	// re-sends its seed on boot does: every stored revision is new, so none is at or below a position
	// stored before the stop.
	for range repeats {
		putAll108(t, states, total)
		last += uint64(total)
		restart("resent-while-down", 1, last)
	}
	for range repeats {
		if err := f.Restart(t.Context()); err != nil {
			t.Fatalf("restart server: %v", err)
		}
		client = natsfixture.Open(t, f.URL(), openClient)
		restart("server-restarted", 1, last)
	}
}

// rawReplay times the keys-only watch alone, to its end-of-replay marker: the delivery part of a restart.
func rawReplay(t *testing.T, states jetstream.KeyValue, total int) {
	t.Helper()
	start := time.Now()
	w, err := states.WatchAll(t.Context(), jetstream.MetaOnly())
	if err != nil {
		t.Fatalf("watch: %v", err)
	}
	n := 0
	for e := range w.Updates() {
		if e == nil {
			break
		}
		n++
	}
	t.Logf("RESULT raw-keys-only-replay   n=%d delivered=%d took=%.3fs", total, n, time.Since(start).Seconds())
	if err := w.Stop(); err != nil {
		t.Fatalf("stop watch: %v", err)
	}
}

func envInt(t *testing.T, name string, def int) int {
	raw := os.Getenv(name)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return n
}

func loadAverage(t *testing.T) string {
	out, err := exec.CommandContext(t.Context(), "sysctl", "-n", "vm.loadavg").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func probe108ID(n int) string { return fmt.Sprintf("acme.ops.probe.system.widget.%06d", n) }

// probe108Entity is the #765 probe's entity: a name, an alias, two relationships and three plain
// properties, which make 12 index rows.
func probe108Entity(t *testing.T, i, total int) []byte {
	return entityValue(t, probe108ID(i),
		stmt{vocabulary.DCTermsTitle, fmt.Sprintf("Widget %d", i)},
		stmt{vocabulary.CoreIdentityAlias, fmt.Sprintf("w-%06d", i)},
		stmt{"test.link.to", probe108ID((i + 1) % total)},
		stmt{"test.link.near", probe108ID((i * 7) % total)},
		stmt{"test.state.armed", i%2 == 0},
		stmt{"test.state.level", i % 10},
		stmt{"test.state.zone", fmt.Sprintf("zone-%d", i%25)},
	)
}

// putAll108 writes every entity with 16 writers and returns how long it took.
func putAll108(t *testing.T, states jetstream.KeyValue, total int) time.Duration {
	t.Helper()
	start := time.Now()
	var wg sync.WaitGroup
	var failed atomic.Value
	const writers = 16
	for w := range writers {
		wg.Go(func() {
			for i := w; i < total; i += writers {
				if _, err := states.Put(t.Context(), probe108ID(i), probe108Entity(t, i, total)); err != nil {
					failed.Store(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if err, _ := failed.Load().(error); err != nil {
		t.Fatalf("put: %v", err)
	}
	return time.Since(start)
}
