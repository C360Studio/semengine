//go:build integration

package follower

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// The follower's tests run against the package's shared NATS server on the real clock, the
// heartbeat tests included: a synctest bubble's clock does not advance while a goroutine waits on a
// network read (testing/synctest's doc: network I/O is not durably blocking), and nats.go's read
// loop always does.

// shared is this package's NATS server. It starts at the first reset; TestMain removes it after the tests.
var shared natsfixture.Shared

func TestMain(m *testing.M) { os.Exit(run(m)) }

func run(m *testing.M) int {
	code := m.Run()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := shared.Stop(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return code
}

// waitBound limits a cleanup's work on the server, which runs after the test's context has ended.
const waitBound = 60 * time.Second

func fixtureClient(t *testing.T) *natsclient.Client {
	t.Helper()
	return natsfixture.Open(t, shared.Reset(t), openClient)
}

func openClient(ctx context.Context, url string) (*natsclient.Client, func(context.Context) error, error) {
	client, err := natsclient.NewClient(url,
		natsclient.WithTimeout(15*time.Second),
		natsclient.WithMaxReconnects(0),
	)
	if err != nil {
		return nil, nil, err
	}
	if err := client.Connect(ctx); err != nil {
		return nil, nil, errors.Join(err, client.Close(ctx))
	}
	if err := client.WaitForConnection(ctx); err != nil {
		return nil, nil, errors.Join(err, client.Close(ctx))
	}
	return client, client.Close, nil
}

// entityStates creates ENTITY_STATES as its owner, graph-ingest, would, and returns the write
// handle the test uses in graph-ingest's place.
func entityStates(t *testing.T, client *natsclient.Client) jetstream.KeyValue {
	t.Helper()
	kv, err := kvcatalog.EnsureCatalogBucket(t.Context(), client, graph.BucketEntityStates)
	if err != nil {
		t.Fatalf("ensure %s: %v", graph.BucketEntityStates, err)
	}
	return kv
}

// entityID is the n-th test entity's literal six-part ID.
func entityID(n int) string { return fmt.Sprintf("acme.ops.test.system.widget.%03d", n) }

// storedEntity is a value graph.UnmarshalEntityState accepts for id: one statement with its source
// and timestamp.
func storedEntity(id string) []byte {
	return []byte(`{"id":"` + id + `","triples":[{"subject":"` + id +
		`","predicate":"test.state.value","object":1,"source":"test","timestamp":"2026-10-26T12:00:00Z"}]}`)
}

func put(t *testing.T, kv jetstream.KeyValue, key string, value []byte) uint64 {
	t.Helper()
	rev, err := kv.Put(t.Context(), key, value)
	if err != nil {
		t.Fatalf("put %s: %v", key, err)
	}
	return rev
}

func open(t *testing.T, client *natsclient.Client, deliver func(context.Context, Entry), failed func() (int64, map[string]uint64)) *Follower {
	t.Helper()
	return openWith(t, client, Config{Deliver: deliver, Failed: failed})
}

// openWith opens a follower on client with the test defaults under cfg's Deliver, Failed,
// KeysOnly and Logger.
func openWith(t *testing.T, client *natsclient.Client, cfg Config) *Follower {
	t.Helper()
	f, err := Open(t.Context(), Config{
		Client:          client,
		Key:             readiness.KeyGraphIndex,
		MetricsRegistry: metric.NewMetricsRegistry(),
		Logger:          cfg.Logger,
		StartupAttempts: 3,
		StartupInterval: 50 * time.Millisecond,
		Deliver:         cfg.Deliver,
		Failed:          cfg.Failed,
		KeysOnly:        cfg.KeysOnly,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return f
}

func noFailures() (int64, map[string]uint64) { return 0, nil }

// completing is a Deliver that completes each entry at once, as a plug-in whose apply is synchronous.
func completing(f **Follower) func(context.Context, Entry) {
	return func(_ context.Context, e Entry) { (*f).Complete(e.Key, e.Revision) }
}

// start runs f.Run on a goroutine. The returned stop cancels Run's context and returns Run's
// result; a cleanup does the same if the test did not.
func start(t *testing.T, f *Follower) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- f.Run(ctx) }()
	var result error
	stopped := false
	stop = func() error {
		if stopped {
			return result
		}
		stopped = true
		cancel()
		result = <-done
		return result
	}
	t.Cleanup(func() { _ = stop() })
	return stop
}

// statusWatch watches the follower's GRAPH_STATUS key from the outside, as a reader of the key does.
func statusWatch(t *testing.T, client *natsclient.Client) jetstream.KeyWatcher {
	t.Helper()
	reader, err := kvcatalog.OpenCatalogReader(t.Context(), client, graph.BucketGraphStatus)
	if err != nil {
		t.Fatalf("open %s: %v", graph.BucketGraphStatus, err)
	}
	w, err := reader.Watch(t.Context(), readiness.KeyGraphIndex)
	if err != nil {
		t.Fatalf("watch %s/%s: %v", graph.BucketGraphStatus, readiness.KeyGraphIndex, err)
	}
	t.Cleanup(func() { _ = w.Stop() })
	return w
}

type envelope struct {
	status    graph.IndexStatusResponse
	committed time.Time // the server's commit time of the write
}

// nextEnvelope returns the next envelope written to the key.
func nextEnvelope(t *testing.T, w jetstream.KeyWatcher) envelope {
	t.Helper()
	for {
		entry, ok := <-w.Updates()
		if !ok {
			t.Fatalf("status watch closed")
		}
		if entry == nil {
			continue
		}
		var s graph.IndexStatusResponse
		if err := json.Unmarshal(entry.Value(), &s); err != nil {
			t.Fatalf("decode envelope %q: %v", entry.Value(), err)
		}
		return envelope{status: s, committed: entry.Created()}
	}
}

// awaitEnvelope reads envelopes until one satisfies done.
func awaitEnvelope(t *testing.T, w jetstream.KeyWatcher, done func(graph.IndexStatusResponse) bool) graph.IndexStatusResponse {
	t.Helper()
	for {
		if e := nextEnvelope(t, w); done(e.status) {
			return e.status
		}
	}
}

func requireCode(t *testing.T, err error, class errs.ErrorClass, code string) {
	t.Helper()
	var ce *errs.ClassifiedError
	if !errors.As(err, &ce) {
		t.Fatalf("error %v is not classified; want class %v code %s", err, class, code)
	}
	if ce.Class != class || ce.Code != code {
		t.Fatalf("error %v has class %v code %q; want class %v code %q", err, ce.Class, ce.Code, class, code)
	}
}

func stuckNames(f *Follower, text string) bool { return names(f.Stuck(), text) }

func names(stuck []string, text string) bool {
	return slices.ContainsFunc(stuck, func(s string) bool { return strings.Contains(s, text) })
}

const feedLost = "ENTITY_STATES feed lost"

// TestFollowerOpenRefusesAbsentBucket: with no ENTITY_STATES, Open gives up after its bounded wait
// with a transient error naming the bucket.
func TestFollowerOpenRefusesAbsentBucket(t *testing.T) {
	client := fixtureClient(t)
	f, err := Open(t.Context(), Config{
		Client:          client,
		Key:             readiness.KeyGraphIndex,
		StartupAttempts: 2,
		StartupInterval: 10 * time.Millisecond,
		Deliver:         func(context.Context, Entry) {},
		Failed:          noFailures,
	})
	if err == nil || f != nil {
		t.Fatalf("Open = %v, %v; want a refusal", f, err)
	}
	if !errs.IsTransient(err) || !strings.Contains(err.Error(), graph.BucketEntityStates) {
		t.Fatalf("Open error %v: want transient, naming %s", err, graph.BucketEntityStates)
	}
	// The catalog's answer for a missing bucket, whose code and owner the last lookup carried.
	var ce *errs.ClassifiedError
	if !errors.As(err, &ce) || ce.Code != errs.CodeIndexNotReady || !strings.Contains(err.Error(), "graph-ingest") {
		t.Fatalf("Open error %v: want code %s and the owner, graph-ingest", err, errs.CodeIndexNotReady)
	}
}

// TestFollowerRunReturnsAndLeavesNothing: Run refuses a nil context; after its context ends it
// returns nil, no goroutine is left in a Follower method or in nats.go's watch delivery, and the
// watch's consumer is gone from ENTITY_STATES's stream. Deliver parks on the first of more stored
// entities than the watch's buffer holds, so the native delivery is blocked sending when Run's
// context ends: nats.go v1.55.0's Stop only unsubscribes, and Run must drain it.
func TestFollowerRunReturnsAndLeavesNothing(t *testing.T) {
	client := fixtureClient(t)
	kv := entityStates(t, client)
	// nats.go v1.55.0's watch buffer holds 256 entries (jetstream/kv.go WatchFiltered).
	for n := 1; n <= 600; n++ {
		put(t, kv, entityID(n), storedEntity(entityID(n)))
	}
	if err := open(t, client, func(context.Context, Entry) {}, noFailures).Run(nil); err == nil {
		t.Fatal("Run(nil) = nil; want a refusal")
	}

	status := statusWatch(t, client)
	// Once the context ends, Run's loop picks at random between it and a ready update. A read
	// unblocks the delivery, which nats.go's own unsubscribe on that context then ends, so only
	// the first pick leaves the delivery blocked at Stop. On code that does not drain, each cycle
	// fails about half the time; ten cycles miss it about once in a thousand runs.
	for cycle := range 10 {
		entered := make(chan struct{}, 1)
		f := open(t, client, func(ctx context.Context, _ Entry) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-ctx.Done()
		}, noFailures)
		stop := start(t, f)
		if cycle == 0 {
			// The first envelope orders the check after the heartbeat goroutine started and published.
			nextEnvelope(t, status)
		}
		<-entered
		// The stack dump showing the native delivery blocked on its full buffer orders Run's
		// cancellation after the backlog, not elapsed time.
		if err := natsfixture.AwaitNativeDeliveryBlocked(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := stop(); err != nil {
			t.Fatalf("cycle %d: Run returned %v; want nil", cycle, err)
		}
		// Run has returned, so every goroutine it started has been joined: none is in a Follower method.
		if err := natsfixture.AwaitNoStacks(t.Context(), followerStacks); err != nil {
			t.Fatalf("cycle %d: a goroutine is still in a Follower method after Run returned: %v", cycle, err)
		}
		// Run drained the watch until nats.go closed it, which it does after its last delivery returns.
		if err := natsfixture.AwaitNoStacks(t.Context(), natsfixture.NativeDeliveryStacks); err != nil {
			t.Fatalf("cycle %d: nats.go's watch delivery is still running after Run returned: %v", cycle, err)
		}
	}
	js, err := client.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(t.Context(), "KV_"+graph.BucketEntityStates)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := probe.Await(t.Context(), func(ctx context.Context) (int, error) {
		info, err := stream.Info(ctx)
		if err != nil {
			return -1, err
		}
		return info.State.Consumers, nil
	}, func(n int) bool { return n == 0 }); err != nil {
		t.Fatalf("the watch's consumer is still on the stream: %v", err)
	}
}

// TestFollowerConcurrentQueryReady: while the initial build is incomplete, concurrent QueryReady
// calls and the heartbeat each read the stream status, and each call refuses with index_not_ready.
// Under -race this guards the status handle's stream-info cache: the reads share one handle.
func TestFollowerConcurrentQueryReady(t *testing.T) {
	client := fixtureClient(t)
	kv := entityStates(t, client)
	put(t, kv, entityID(1), storedEntity(entityID(1)))
	// Deliver never completes the entry, so the initial build stays incomplete.
	delivered := make(chan struct{}, 1)
	f := open(t, client, func(context.Context, Entry) { delivered <- struct{}{} }, noFailures)
	stop := start(t, f)
	<-delivered
	begin := make(chan struct{})
	errsSeen := make(chan error, 8*20)
	var calls sync.WaitGroup
	for range 8 {
		calls.Go(func() {
			<-begin
			for range 20 {
				errsSeen <- f.QueryReady(t.Context())
			}
		})
	}
	close(begin)
	calls.Wait()
	close(errsSeen)
	for err := range errsSeen {
		requireCode(t, err, errs.ErrorTransient, graph.ErrorCodeIndexNotReady)
	}
	if err := stop(); err != nil {
		t.Fatalf("Run returned %v; want nil", err)
	}
}

// TestFollowerPublishesOnEveryHeartbeat: the envelope is written once at once and then every
// DefaultHeartbeat, while Deliver is parked on the first entry for the whole run. The heartbeat
// does not wait for delivery.
func TestFollowerPublishesOnEveryHeartbeat(t *testing.T) {
	client := fixtureClient(t)
	kv := entityStates(t, client)
	put(t, kv, entityID(1), storedEntity(entityID(1)))
	parked := make(chan struct{})
	f := open(t, client, func(ctx context.Context, _ Entry) {
		close(parked)
		<-ctx.Done() // a plug-in whose lane is full: it returns only when Run's context ends
	}, noFailures)
	status := statusWatch(t, client)
	started := time.Now()
	start(t, f)

	first := nextEnvelope(t, status)
	<-parked
	// The first write comes before the first tick: within one heartbeat of Run starting.
	if elapsed := first.committed.Sub(started); elapsed >= readiness.DefaultHeartbeat {
		t.Fatalf("first envelope committed %s after Run started; want before one heartbeat", elapsed)
	}
	// Two more writes while Deliver stays parked, each within two heartbeats of the last: no tick
	// was lost behind the parked Deliver. Commit times are the server's. There is no lower bound: a
	// tick whose write is slow commits late, and the next on-time tick then lands less than one
	// heartbeat after it, so a lower bound would fail on a loaded runner.
	prev := first
	for range 2 {
		next := nextEnvelope(t, status)
		if gap := next.committed.Sub(prev.committed); gap > 2*readiness.DefaultHeartbeat {
			t.Fatalf("envelopes %s apart; want at most %s", gap, 2*readiness.DefaultHeartbeat)
		}
		prev = next
	}
}

// TestFollowerSnapshotEndSetsBootstrapTarget: at the snapshot's end the bootstrap target is the
// highest revision delivered; the latch sets when the floor reaches it although later writes keep
// the live target above, and never before. It runs with values and with keys only, since the
// keys-only watch must end its replay with the same marker.
func TestFollowerSnapshotEndSetsBootstrapTarget(t *testing.T) {
	t.Run("values", func(t *testing.T) { snapshotEndCase(t, false) })
	t.Run("keys only", func(t *testing.T) { snapshotEndCase(t, true) })
}

func snapshotEndCase(t *testing.T, keysOnly bool) {
	client := fixtureClient(t)
	kv := entityStates(t, client)
	var target uint64
	for n := 1; n <= 3; n++ {
		target = put(t, kv, entityID(n), storedEntity(entityID(n)))
	}
	delivered := make(chan Entry, 16)
	f := openWith(t, client, Config{
		Deliver:  func(_ context.Context, e Entry) { delivered <- e },
		Failed:   noFailures,
		KeysOnly: keysOnly,
	})
	start(t, f)

	var snapshot []Entry
	for range 3 {
		snapshot = append(snapshot, <-delivered)
	}
	// Two writes after the snapshot: the watch sent its end marker right after the third entry, so
	// these arrive after it and raise only the live target.
	put(t, kv, entityID(4), storedEntity(entityID(4)))
	put(t, kv, entityID(5), storedEntity(entityID(5)))
	<-delivered
	<-delivered

	for _, e := range snapshot {
		if e.Revision == target {
			continue
		}
		f.Complete(e.Key, e.Revision)
	}
	// Floor below the target: the initial build is not complete.
	if got := f.Indexed(); got >= target {
		t.Fatalf("Indexed = %d before the last snapshot entry completed; want below %d", got, target)
	}
	requireCode(t, f.QueryReady(t.Context()), errs.ErrorTransient, graph.ErrorCodeIndexNotReady)

	f.Complete(entityID(3), target)
	if got := f.Indexed(); got != target {
		t.Fatalf("Indexed = %d; want the snapshot's last revision %d", got, target)
	}
	if err := f.QueryReady(t.Context()); err != nil {
		t.Fatalf("QueryReady after the floor reached the snapshot target %d, live writes pending: %v", target, err)
	}
}

// TestEntryMarksReplay: the entries delivered before the end-of-replay marker say Replay, and an
// entry written after the follower consumed the marker does not, with and without values
// (entity-state-follower spec, "Replay then live"). The live write waits for the marker to be
// consumed, so which side of it the write lands on is decided by the test, not by timing.
func TestEntryMarksReplay(t *testing.T) {
	t.Run("values", func(t *testing.T) { entryMarksReplayCase(t, false) })
	t.Run("keys only", func(t *testing.T) { entryMarksReplayCase(t, true) })
}

func entryMarksReplayCase(t *testing.T, keysOnly bool) {
	client := fixtureClient(t)
	kv := entityStates(t, client)
	put(t, kv, entityID(1), storedEntity(entityID(1)))
	put(t, kv, entityID(2), storedEntity(entityID(2)))

	delivered := make(chan Entry, 8)
	var f *Follower
	f = openWith(t, client, Config{
		Deliver: func(_ context.Context, e Entry) {
			f.Complete(e.Key, e.Revision)
			delivered <- e
		},
		Failed:   noFailures,
		KeysOnly: keysOnly,
	})
	start(t, f)

	replayed := []Entry{<-delivered, <-delivered}
	// Run's goroutine raises snapshotDone when it takes the marker off the watch, after the two
	// stored entries; the write below is made only once it has.
	if _, err := probe.Await(t.Context(), func(context.Context) (bool, error) { return f.snapshotDone.Load(), nil },
		func(done bool) bool { return done }); err != nil {
		t.Fatalf("the end-of-replay marker was never consumed: %v", err)
	}
	put(t, kv, entityID(3), storedEntity(entityID(3)))
	live := <-delivered

	for _, e := range replayed {
		if e.Key != entityID(1) && e.Key != entityID(2) {
			t.Errorf("replayed entry for %s; want only the two stored keys", e.Key)
		}
		if !e.Replay {
			t.Errorf("stored entry %s at %d has Replay false; want true", e.Key, e.Revision)
		}
	}
	if live.Key != entityID(3) || live.Replay {
		t.Errorf("live entry = %s with Replay %v; want %s with Replay false", live.Key, live.Replay, entityID(3))
	}
}

// TestEntryCarriesDeliveredValue: a key written twice delivers each revision with the bytes written
// at it, and its delete delivers a marker with no value (entity-state-follower spec, "An entry
// carries the delivered value"). Each write waits for the previous delivery, so the watch delivers
// every revision instead of only the latest. Deliver copies Value, as a plug-in that keeps it must.
func TestEntryCarriesDeliveredValue(t *testing.T) {
	client := fixtureClient(t)
	kv := entityStates(t, client)
	id := entityID(1)
	first := storedEntity(id)
	second := []byte(strings.Replace(string(first), `"object":1`, `"object":2`, 1))

	delivered := make(chan Entry, 4)
	f := open(t, client, func(_ context.Context, e Entry) {
		e.Value = slices.Clone(e.Value)
		delivered <- e
	}, noFailures)
	start(t, f)

	written := map[uint64][]byte{put(t, kv, id, first): first}
	got := []Entry{<-delivered}
	written[put(t, kv, id, second)] = second
	got = append(got, <-delivered)
	if err := kv.Delete(t.Context(), id); err != nil {
		t.Fatalf("delete %s: %v", id, err)
	}
	marker := <-delivered

	for _, e := range got {
		if want, ok := written[e.Revision]; !ok || e.Deleted || string(e.Value) != string(want) {
			t.Errorf("entry at revision %d = %+v (value %q); want the value written at it, %q", e.Revision, e, e.Value, want)
		}
	}
	if got[0].Revision == got[1].Revision {
		t.Errorf("both entries at revision %d; want each write delivered", got[0].Revision)
	}
	if !marker.Deleted || marker.Value != nil {
		t.Errorf("delete marker = %+v; want Deleted and a nil Value", marker)
	}
}

// TestKeysOnlyEntriesCarryNoValue: with KeysOnly set, a replay and the live writes after it deliver
// every entry with Value nil and Bytes 0; a delete and a purge, stored before Run and written after
// the replay, each arrive with Deleted; revisions ascend in delivery order with no feed declared
// lost; the end-of-replay marker arrives, fixing the bootstrap target at the replay's last
// revision; and the initial build completes. This is the check, at the pinned nats.go and server,
// that a headers-only watch keeps what the follower reads from each entry.
func TestKeysOnlyEntriesCarryNoValue(t *testing.T) {
	client := fixtureClient(t)
	kv := entityStates(t, client)
	put(t, kv, entityID(1), storedEntity(entityID(1)))
	put(t, kv, entityID(2), storedEntity(entityID(2)))
	put(t, kv, entityID(3), storedEntity(entityID(3)))
	if err := kv.Delete(t.Context(), entityID(2)); err != nil {
		t.Fatalf("delete %s: %v", entityID(2), err)
	}
	if err := kv.Purge(t.Context(), entityID(3)); err != nil {
		t.Fatalf("purge %s: %v", entityID(3), err)
	}
	replayEnd := lastRevision(t, kv)

	delivered := make(chan Entry, 16)
	var f *Follower
	f = openWith(t, client, Config{
		Deliver: func(_ context.Context, e Entry) {
			f.Complete(e.Key, e.Revision)
			delivered <- e
		},
		Failed:   noFailures,
		KeysOnly: true,
	})
	start(t, f)

	// The replay delivers the last write of each key: entity 1's value and the markers of 2 and 3.
	got := []Entry{<-delivered, <-delivered, <-delivered}
	wantDeleted := map[string]bool{entityID(1): false, entityID(2): true, entityID(3): true}
	for _, e := range got {
		if want, ok := wantDeleted[e.Key]; !ok || e.Deleted != want {
			t.Errorf("replayed %+v; want Deleted %v for %s", e, want, e.Key)
		}
	}

	// Live writes after the replay, each awaited, so each arrives on its own.
	put(t, kv, entityID(4), storedEntity(entityID(4)))
	got = append(got, <-delivered)
	if err := kv.Delete(t.Context(), entityID(1)); err != nil {
		t.Fatalf("delete %s: %v", entityID(1), err)
	}
	got = append(got, <-delivered)
	if err := kv.Purge(t.Context(), entityID(4)); err != nil {
		t.Fatalf("purge %s: %v", entityID(4), err)
	}
	got = append(got, <-delivered)
	for i, want := range []Entry{{Key: entityID(4)}, {Key: entityID(1), Deleted: true}, {Key: entityID(4), Deleted: true}} {
		if e := got[3+i]; e.Key != want.Key || e.Deleted != want.Deleted {
			t.Errorf("live entry %d = %+v; want key %s, Deleted %v", i, e, want.Key, want.Deleted)
		}
	}

	for i, e := range got {
		if e.Value != nil || e.Bytes != 0 {
			t.Errorf("entry %s at %d carries Bytes %d and %d value bytes; want Value nil and Bytes 0", e.Key, e.Revision, e.Bytes, len(e.Value))
		}
		if i > 0 && e.Revision <= got[i-1].Revision {
			t.Errorf("revision %d delivered after %d; want ascending", e.Revision, got[i-1].Revision)
		}
	}
	if stuckNames(f, feedLost) {
		t.Errorf("Stuck = %q; want no lost feed", f.Stuck())
	}
	// The marker follows the replay's last entry on Run's goroutine, which nothing above orders
	// before this read, so the test waits for it.
	if _, err := probe.Await(t.Context(), func(context.Context) (bool, error) { return f.snapshotDone.Load(), nil },
		func(done bool) bool { return done }); err != nil {
		t.Fatalf("the end-of-replay marker never arrived: %v", err)
	}
	if target := f.bootstrapTarget.Load(); target != replayEnd {
		t.Errorf("bootstrap target = %d; want the replay's last revision %d", target, replayEnd)
	}
	if err := f.QueryReady(t.Context()); err != nil {
		t.Errorf("QueryReady after every entry completed = %v; want nil", err)
	}
	if !f.bootstrapped.Load() {
		t.Error("the initial build did not complete")
	}
}

// lastRevision is the last sequence of the bucket's stream: the revision of its latest write.
func lastRevision(t *testing.T, kv jetstream.KeyValue) uint64 {
	t.Helper()
	s, err := kv.Status(t.Context())
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	return s.(*jetstream.KeyValueBucketStatus).StreamInfo().State.LastSeq
}

// progressLines records the follower's initial-build progress lines; the rest it drops.
type progressLines struct {
	mu    sync.Mutex
	lines []slog.Record
}

func (p *progressLines) Enabled(context.Context, slog.Level) bool { return true }
func (p *progressLines) WithAttrs([]slog.Attr) slog.Handler       { return p }
func (p *progressLines) WithGroup(string) slog.Handler            { return p }

func (p *progressLines) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "initial build in progress" {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.lines = append(p.lines, r.Clone())
	}
	return nil
}

func (p *progressLines) snapshot() []slog.Record {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.lines)
}

// TestFollowerLogsBuildProgressUntilComplete: while the initial build runs, each heartbeat logs a
// progress line at Info naming the entries delivered and the observed and indexed revisions; once
// an envelope reads the build complete, no further line is logged. Each line is written before its
// envelope, so an envelope read from GRAPH_STATUS orders the lines of every heartbeat up to it.
func TestFollowerLogsBuildProgressUntilComplete(t *testing.T) {
	client := fixtureClient(t)
	kv := entityStates(t, client)
	put(t, kv, entityID(1), storedEntity(entityID(1)))
	put(t, kv, entityID(2), storedEntity(entityID(2)))
	lines := &progressLines{}
	delivered := make(chan Entry, 4)
	f := openWith(t, client, Config{
		Logger:  slog.New(lines),
		Deliver: func(_ context.Context, e Entry) { delivered <- e },
		Failed:  noFailures,
	})
	status := statusWatch(t, client)
	start(t, f)

	// Nothing is completed yet, so the first envelope reads the build incomplete.
	if first := nextEnvelope(t, status); first.status.BootstrapComplete {
		t.Fatalf("first envelope %+v reads the build complete before any entry completed", first.status)
	}
	before := lines.snapshot()
	if len(before) == 0 {
		t.Fatal("no progress line before the first envelope of an incomplete build")
	}
	for _, r := range before {
		if r.Level != slog.LevelInfo {
			t.Errorf("progress line at %v; want Info", r.Level)
		}
		attrs := map[string]bool{}
		r.Attrs(func(a slog.Attr) bool { attrs[a.Key] = true; return true })
		for _, key := range []string{"delivered", "observed_revision", "indexed_revision"} {
			if !attrs[key] {
				t.Errorf("progress line lacks %q", key)
			}
		}
	}

	for range 2 {
		e := <-delivered
		f.Complete(e.Key, e.Revision)
	}
	awaitEnvelope(t, status, func(s graph.IndexStatusResponse) bool { return s.BootstrapComplete })
	atComplete := len(lines.snapshot())
	// The next heartbeat's envelope orders its line, if it logged one, before this read.
	nextEnvelope(t, status)
	if after := len(lines.snapshot()); after != atComplete {
		t.Errorf("%d progress lines after the build completed; want none", after-atComplete)
	}
}

// TestFollowerServesPastDamagedReplay: ENTITY_STATES holds a value that does not decode when Run
// starts. The test, as the plug-in, decodes each delivered value, reports the one refused and
// completes both: the first build completes, QueryReady answers nil, and Stuck names the damaged
// key. A valid write of the key, completed, clears it with no restart.
func TestFollowerServesPastDamagedReplay(t *testing.T) {
	client := fixtureClient(t)
	kv := entityStates(t, client)
	put(t, kv, entityID(1), storedEntity(entityID(1)))
	damaged := entityID(2)
	target := put(t, kv, damaged, []byte("{not json"))
	delivered := make(chan Entry, 4)
	f := open(t, client, func(_ context.Context, e Entry) { delivered <- e }, noFailures)
	start(t, f)

	apply := func(e Entry) {
		var state graph.EntityState
		if err := graph.UnmarshalEntityState(e.Key, e.Value, &state); err != nil {
			f.ReportDamaged(e.Key, e.Revision, err)
		}
		f.Complete(e.Key, e.Revision)
	}
	apply(<-delivered)
	apply(<-delivered)
	if got := f.Indexed(); got != target {
		t.Fatalf("Indexed = %d after both stored entries completed; want the snapshot's last revision %d", got, target)
	}
	// With damage stored, the first build latches only once Run has recorded the end of the startup
	// replay, which nothing above orders before this read; QueryReady can answer index_not_ready
	// until then, so the test waits for it to answer nil. go test -timeout bounds the wait.
	if _, err := probe.Await(t.Context(), func(ctx context.Context) (error, error) { return f.QueryReady(ctx), nil },
		func(err error) bool { return err == nil }); err != nil {
		t.Fatalf("QueryReady with one damaged entity stored at start never answered nil: %v", err)
	}
	if !stuckNames(f, damaged+" ("+string(graph.GraphStateReasonUnreadableEntity)+")") {
		t.Errorf("Stuck = %q; want it to name %s", f.Stuck(), damaged)
	}

	repair := put(t, kv, damaged, storedEntity(damaged))
	e := <-delivered
	if e.Key != damaged || e.Revision != repair {
		t.Fatalf("delivered %+v; want the repair of %s at %d", e, damaged, repair)
	}
	apply(e)
	if n := f.DamagedCount(nil); n != 0 || len(f.Stuck()) != 0 {
		t.Errorf("after the repair completed: DamagedCount %d, Stuck %q; want 0 and empty", n, f.Stuck())
	}
	if err := f.QueryReady(t.Context()); err != nil {
		t.Errorf("QueryReady after the repair = %v; want nil", err)
	}
}

// TestFollowerDeclaresLostFeed: the two real triggers an operator causes. Deleting ENTITY_STATES
// closes the watch; deleting and creating it again leaves the watch open on a stream it no longer
// reads. Each is declared: Stuck names it, the envelope reads degraded, QueryReady answers
// index_not_ready, and the heartbeat goes on.
func TestFollowerDeclaresLostFeed(t *testing.T) {
	t.Run("deleted", func(t *testing.T) { lostFeedCase(t, false) })
	t.Run("deleted and recreated", func(t *testing.T) { lostFeedCase(t, true) })
}

func lostFeedCase(t *testing.T, recreate bool) {
	client := fixtureClient(t)
	kv := entityStates(t, client)
	put(t, kv, entityID(1), storedEntity(entityID(1)))
	var f *Follower
	f = open(t, client, completing(&f), noFailures)
	status := statusWatch(t, client)
	start(t, f)
	awaitEnvelope(t, status, func(s graph.IndexStatusResponse) bool { return s.Ready && s.BootstrapComplete })
	if err := f.QueryReady(t.Context()); err != nil {
		t.Fatalf("QueryReady before the delete: %v", err)
	}

	js, err := client.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	// Purged first: on the shared server a delete can leave the bucket's files in place while the
	// server is still removing an earlier deletion of the same name, and the next bucket of that name,
	// in this test or a later one, reads them back (docs/test-infrastructure.md).
	stream, err := js.Stream(t.Context(), "KV_"+graph.BucketEntityStates)
	if err != nil {
		t.Fatalf("look up %s: %v", graph.BucketEntityStates, err)
	}
	if err := stream.Purge(t.Context()); err != nil {
		t.Fatalf("purge %s: %v", graph.BucketEntityStates, err)
	}
	if err := js.DeleteKeyValue(t.Context(), graph.BucketEntityStates); err != nil {
		t.Fatalf("delete %s: %v", graph.BucketEntityStates, err)
	}
	if recreate {
		entityStates(t, client)
	}

	// A deleted bucket closes the watch within two of nats.go's activity checks, 20 s (measured
	// 18.00 s at nats.go v1.54.0; not promised). The wait has no deadline of its own.
	if _, err := probe.Await(t.Context(), func(context.Context) ([]string, error) { return f.Stuck(), nil },
		func(s []string) bool { return names(s, feedLost) }); err != nil {
		t.Fatalf("Stuck never named the lost feed: %v", err)
	}
	// The envelope written after the mark reads degraded; the heartbeat keeps writing.
	awaitEnvelope(t, status, func(s graph.IndexStatusResponse) bool {
		return s.State == graph.IndexStateDegraded && !s.Ready
	})
	requireCode(t, f.QueryReady(t.Context()), errs.ErrorTransient, graph.ErrorCodeIndexNotReady)
}

// followerStacks returns the stacks of any goroutine in a Follower method, or "".
func followerStacks() string {
	buf := make([]byte, 1<<20)
	var found []string
	for _, stack := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		if strings.Contains(stack, "follower.(*Follower)") {
			found = append(found, stack)
		}
	}
	return strings.Join(found, "\n\n")
}

// TestBuildCompletingCallAnswersPastUnwithheldFailure: a failure Withhold leaves out, held before
// the first build (a Worker failure seeded at Start), does not refuse the call whose envelope
// latches the build complete. Before it, the gate reads the envelope, which reads Failed and reads
// degraded; once that same envelope has latched the build, the call answers as every later one
// does. The follower is not run, so no heartbeat latches the build first: the snapshot is marked
// delivered over an empty bucket, and this QueryReady's envelope is the one that latches it.
func TestBuildCompletingCallAnswersPastUnwithheldFailure(t *testing.T) {
	client := fixtureClient(t)
	entityStates(t, client)
	f, err := Open(t.Context(), Config{
		Client:          client,
		Key:             readiness.KeyGraphEmbedding,
		MetricsRegistry: metric.NewMetricsRegistry(),
		Deliver:         func(context.Context, Entry) {},
		Failed:          func() (int64, map[string]uint64) { return 1, map[string]uint64{"content_error": 1} },
		Withhold:        func() int64 { return 0 },
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	f.snapshotDone.Store(true)
	if f.bootstrapped.Load() {
		t.Fatal("the build is latched before any envelope; the test reads nothing")
	}
	if err := f.QueryReady(t.Context()); err != nil {
		t.Errorf("the call that completes the build = %v; want nil", err)
	}
	if !f.bootstrapped.Load() {
		t.Error("QueryReady's envelope did not latch the build")
	}
}

// outageReader passes Status through to the follower's real reader unless down is set, when it
// fails as a read does while NATS is unreachable.
type outageReader struct {
	kvcatalog.CatalogReader
	down bool
}

func (r *outageReader) Status(ctx context.Context) (jetstream.KeyValueStatus, error) {
	if r.down {
		return nil, errors.New("nats: connection closed")
	}
	return r.CatalogReader.Status(ctx)
}

// statusReadFailed is the sentence Stuck holds while the latest ENTITY_STATES status read failed.
const statusReadFailed = "ENTITY_STATES status read failed"

// TestStuckNamesFailedStatusRead: while the follower's latest read of ENTITY_STATES' status has
// failed, Stuck names it, so the components that report Stuck as health read unhealthy during a
// NATS outage; the next successful read clears it, and the failure never marks the feed lost.
// compute runs on this goroutine, so each Stuck call reads after the read it follows.
func TestStuckNamesFailedStatusRead(t *testing.T) {
	client := fixtureClient(t)
	entityStates(t, client)
	f := open(t, client, func(context.Context, Entry) {}, noFailures)
	reader := &outageReader{CatalogReader: f.status}
	f.status = reader

	f.compute(t.Context())
	if stuck := f.Stuck(); len(stuck) != 0 {
		t.Fatalf("Stuck after a successful read: %q; want empty", stuck)
	}

	reader.down = true
	f.compute(t.Context())
	if stuck := f.Stuck(); !slices.Equal(stuck, []string{statusReadFailed}) {
		t.Fatalf("Stuck after a failed read: %q; want [%q]", stuck, statusReadFailed)
	}

	reader.down = false
	f.compute(t.Context())
	if stuck := f.Stuck(); len(stuck) != 0 {
		t.Fatalf("Stuck after the read succeeded again: %q; want empty, the feed not lost", stuck)
	}
}

// verbHandlers returns a handler for every verb the table declares for responder; each replies with its verb's name.
func verbHandlers(responder string) map[string]func(context.Context, []byte) ([]byte, error) {
	handlers := map[string]func(context.Context, []byte) ([]byte, error){}
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder == responder {
			name := verb.Name
			handlers[name] = func(context.Context, []byte) ([]byte, error) { return []byte(name), nil }
		}
	}
	return handlers
}

// drainOnCleanup drains each subscription when the test ends, under a bounded context.
func drainOnCleanup(t *testing.T, subs []*natsclient.Subscription) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), waitBound)
		defer cancel()
		for _, sub := range subs {
			if err := sub.Drain(ctx); err != nil {
				t.Errorf("drain: %v", err)
			}
		}
	})
}

// TestServeQueriesServesTheDeclaredVerbs: every verb the table declares for graph-index reaches its own handler, one
// subscription is returned per declared subject, and the one "query handlers registered" record lists exactly the
// table's subjects, in table order.
func TestServeQueriesServesTheDeclaredVerbs(t *testing.T) {
	client := fixtureClient(t)
	var logged strings.Builder
	logger := slog.New(slog.NewJSONHandler(&logged, nil))

	subs, err := ServeQueries(t.Context(), client, logger, graph.ResponderGraphIndex, verbHandlers(graph.ResponderGraphIndex))
	drainOnCleanup(t, subs)
	if err != nil {
		t.Fatalf("ServeQueries: %v", err)
	}

	var want []string
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder != graph.ResponderGraphIndex {
			continue
		}
		want = append(want, verb.Subject)
		reply, err := client.RequestClassified(t.Context(), verb.Subject, []byte(`{}`), time.Hour)
		if err != nil || string(reply) != verb.Name {
			t.Errorf("%s answered %q, %v; want its own handler's %q", verb.Subject, reply, err, verb.Name)
		}
	}
	if len(subs) != len(want) {
		t.Errorf("ServeQueries returned %d subscriptions for %d declared subjects", len(subs), len(want))
	}

	// ServeQueries logged on this goroutine before it returned.
	var records []struct {
		Msg      string   `json:"msg"`
		Subjects []string `json:"subjects"`
	}
	for _, line := range strings.Split(strings.TrimSpace(logged.String()), "\n") {
		var record struct {
			Msg      string   `json:"msg"`
			Subjects []string `json:"subjects"`
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		if record.Msg == "query handlers registered" {
			records = append(records, record)
		}
	}
	if len(records) != 1 || !slices.Equal(records[0].Subjects, want) {
		t.Fatalf("query handlers registered records %+v; want one listing %v", records, want)
	}
}

// TestServeQueriesRefusesAMissingHandler: with no handler for one declared verb, ServeQueries refuses naming the verb
// and its subject and subscribes nothing, so a request on another declared subject finds no responder.
func TestServeQueriesRefusesAMissingHandler(t *testing.T) {
	client := fixtureClient(t)
	var declared []graph.QueryVerb
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder == graph.ResponderGraphIndex {
			declared = append(declared, verb)
		}
	}
	if len(declared) < 2 {
		t.Fatalf("graph-index declares %d verbs; this test needs at least 2", len(declared))
	}
	missing := declared[len(declared)-1]
	handlers := verbHandlers(graph.ResponderGraphIndex)
	delete(handlers, missing.Name)

	subs, err := ServeQueries(t.Context(), client, slog.New(slog.DiscardHandler), graph.ResponderGraphIndex, handlers)
	drainOnCleanup(t, subs)
	if err == nil || len(subs) != 0 {
		t.Fatalf("ServeQueries = %d subscriptions, %v; want a refusal and none", len(subs), err)
	}
	if !strings.Contains(err.Error(), `"`+missing.Name+`"`) || !strings.Contains(err.Error(), missing.Subject) {
		t.Errorf("refusal %q does not name verb %q and subject %s", err, missing.Name, missing.Subject)
	}
	if _, err := client.RequestClassified(t.Context(), declared[0].Subject, []byte(`{}`), time.Hour); !natsclient.IsNoResponders(err) {
		t.Errorf("request on %s = %v; want no responders", declared[0].Subject, err)
	}
}

// TestServeQueriesRefusesAnUnknownResponder: a responder no declared verb names is refused, class invalid and naming
// it, rather than served with nothing.
func TestServeQueriesRefusesAnUnknownResponder(t *testing.T) {
	client := fixtureClient(t)
	const unknown = "graph-index-spatail" // graph.ResponderGraphIndexSpatial, misspelled
	handlers := map[string]func(context.Context, []byte) ([]byte, error){
		"spatial": func(context.Context, []byte) ([]byte, error) { return nil, nil },
	}

	subs, err := ServeQueries(t.Context(), client, slog.New(slog.DiscardHandler), unknown, handlers)
	drainOnCleanup(t, subs)
	if err == nil || len(subs) != 0 {
		t.Fatalf("ServeQueries = %d subscriptions, %v; want a refusal and none", len(subs), err)
	}
	if !errs.IsInvalid(err) || !strings.Contains(err.Error(), unknown) {
		t.Errorf("refusal %v: want class invalid, naming %q", err, unknown)
	}
}

// TestServeQueriesRefusesAnUndeclaredHandler: a handler under a name that is not one of the responder's verbs is
// refused, class invalid and naming the handler and the responder, before any subscription, so a request on a
// declared subject finds no responder.
func TestServeQueriesRefusesAnUndeclaredHandler(t *testing.T) {
	client := fixtureClient(t)
	handlers := verbHandlers(graph.ResponderGraphIndex)
	if len(handlers) == 0 {
		t.Fatal("graph-index declares no verbs; this test needs one")
	}
	const extra = "spatial" // a verb of another responder, not of graph-index
	handlers[extra] = func(context.Context, []byte) ([]byte, error) { return nil, nil }

	subs, err := ServeQueries(t.Context(), client, slog.New(slog.DiscardHandler), graph.ResponderGraphIndex, handlers)
	drainOnCleanup(t, subs)
	if err == nil || len(subs) != 0 {
		t.Fatalf("ServeQueries = %d subscriptions, %v; want a refusal and none", len(subs), err)
	}
	if !errs.IsInvalid(err) || !strings.Contains(err.Error(), `"`+extra+`"`) ||
		!strings.Contains(err.Error(), graph.ResponderGraphIndex) {
		t.Errorf("refusal %v: want class invalid, naming handler %q and responder %s", err, extra, graph.ResponderGraphIndex)
	}
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder != graph.ResponderGraphIndex {
			continue
		}
		if _, err := client.RequestClassified(t.Context(), verb.Subject, []byte(`{}`), time.Hour); !natsclient.IsNoResponders(err) {
			t.Errorf("request on %s = %v; want no responders", verb.Subject, err)
		}
		break
	}
}

// TestFollowerOpenReturnsTheContextsEnd: when Open's context has ended before ENTITY_STATES exists, Open returns no
// follower and the context's own error, cancellation and expired deadline told apart, still transient, and does not
// report the bucket as unavailable. The wait is long enough that only the context can end it.
func TestFollowerOpenReturnsTheContextsEnd(t *testing.T) {
	client := fixtureClient(t)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	// Own deadline: the behaviour under test is a call given an already-expired context.
	expired, cancelExpired := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancelExpired()

	for _, tc := range []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"cancelled", cancelled, context.Canceled},
		{"deadline expired", expired, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := Open(tc.ctx, Config{
				Client:          client,
				Key:             readiness.KeyGraphIndex,
				StartupAttempts: 1000,
				StartupInterval: time.Hour,
				Deliver:         func(context.Context, Entry) {},
				Failed:          noFailures,
			})
			if err == nil || f != nil {
				t.Fatalf("Open = %v, %v; want a refusal", f, err)
			}
			if !errors.Is(err, tc.want) {
				t.Errorf("Open error %v: want one matching %v", err, tc.want)
			}
			if !errs.IsTransient(err) {
				t.Errorf("Open error %v is not transient", err)
			}
			if strings.Contains(err.Error(), "not available") {
				t.Errorf("Open error %q reports the bucket as unavailable", err)
			}
		})
	}
}
