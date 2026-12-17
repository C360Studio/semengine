//go:build integration

package graphindex

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/vocabulary"
)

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

// waitBound bounds a cleanup's work on the server, which runs after the test's context has ended.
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

// harness is a running write path: the component built from JSON through CreateGraphIndex, its
// follower, and the ENTITY_STATES write handle the test uses in graph-ingest's place.
type harness struct {
	c      *Component
	f      *follower.Follower
	states jetstream.KeyValue
	client *natsclient.Client
	logs   *logBuffer // everything the component logs
}

// logBuffer is the component's log output, safe to write from the lanes while a test reads it.
type logBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startIndex builds graph-index from raw, ensures ENTITY_STATES and starts the component; the
// test's cleanup stops it.
func startIndex(t *testing.T, client *natsclient.Client, raw string) *harness {
	t.Helper()
	states := ensureEntityStates(t, client)
	c, logs := newIndex(t, client, raw)
	startComponent(t, c)
	return &harness{c: c, f: c.follower.Load(), states: states, client: client, logs: logs}
}

// ensureEntityStates ensures ENTITY_STATES, as graph-ingest would, and returns its write handle.
func ensureEntityStates(t *testing.T, client *natsclient.Client) jetstream.KeyValue {
	t.Helper()
	states, err := kvcatalog.EnsureCatalogBucket(t.Context(), client, graph.BucketEntityStates)
	if err != nil {
		t.Fatalf("ensure %s: %v", graph.BucketEntityStates, err)
	}
	return states
}

// newIndex builds an initialized, unstarted graph-index from raw through CreateGraphIndex, on a
// registry of its own, logging to the returned buffer.
func newIndex(t *testing.T, client *natsclient.Client, raw string) (*Component, *logBuffer) {
	t.Helper()
	logs := &logBuffer{}
	built, err := CreateGraphIndex(json.RawMessage(raw), component.Dependencies{
		NATSClient: client, MetricsRegistry: metric.NewMetricsRegistry(),
		Logger: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if err != nil {
		t.Fatalf("CreateGraphIndex: %v", err)
	}
	c := built.(*Component)
	if err := c.Initialize(); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	return c, logs
}

// startComponent starts c under the test's context; the cleanup stops it under a bounded
// context (a Stop after a Stop that returned nil does nothing).
func startComponent(t *testing.T, c *Component) {
	t.Helper()
	if err := c.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { stopComponent(t, c) })
}

// stopBound is out of reach: a Stop waits for the writes a lane has started and for the feeds to
// return, and how long that takes depends on the machine's load. go test -timeout is the
// deadline that fails a Stop that never returns, and it prints every goroutine's stack.
const stopBound = time.Hour

// stopComponent is for cleanup, where the test's context has ended or is about to; a test body calls stopNow.
func stopComponent(t *testing.T, c *Component) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), stopBound)
	defer cancel()
	if err := c.Stop(ctx); err != nil {
		t.Errorf("Stop: %v", err)
	}
}

// stopNow stops c in a test body, under the test's context. It fails the test unless Stop returns nil.
func stopNow(t *testing.T, c *Component) {
	t.Helper()
	if err := c.Stop(t.Context()); err != nil {
		t.Errorf("Stop: %v", err)
	}
}

// stmt is one statement of a stored entity.
type stmt struct {
	predicate string
	object    any
}

// entityValue is the ENTITY_STATES value for id holding stmts, each with its source and timestamp.
func entityValue(t *testing.T, id string, stmts ...stmt) []byte {
	t.Helper()
	type triple struct {
		Subject   string    `json:"subject"`
		Predicate string    `json:"predicate"`
		Object    any       `json:"object"`
		Source    string    `json:"source"`
		Timestamp time.Time `json:"timestamp"`
	}
	triples := make([]triple, 0, len(stmts))
	for _, s := range stmts {
		triples = append(triples, triple{id, s.predicate, s.object, "test", time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)})
	}
	data, err := json.Marshal(map[string]any{"id": id, "triples": triples})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func entityID(n int) string { return fmt.Sprintf("acme.ops.test.system.widget.%03d", n) }

func (h *harness) put(t *testing.T, id string, value []byte) uint64 {
	t.Helper()
	rev, err := h.states.Put(t.Context(), id, value)
	if err != nil {
		t.Fatalf("put %s: %v", id, err)
	}
	return rev
}

// await waits until done accepts what observe returns. It sets no deadline of its own: probe.Await
// polls again after a failed observation, so a condition that is never met waits until go test
// -timeout, whose goroutine dump shows where.
func await[T any](t *testing.T, what string, observe func(context.Context) (T, error), done func(T) bool) T {
	t.Helper()
	v, err := probe.Await(t.Context(), observe, done)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return v
}

// awaitIndexed waits until the follower's floor reaches rev: every delivered revision at or below
// it has been applied by a lane.
func (h *harness) awaitIndexed(t *testing.T, rev uint64) {
	t.Helper()
	await(t, fmt.Sprintf("indexed revision %d", rev),
		func(context.Context) (uint64, error) { return h.f.Indexed(), nil },
		func(got uint64) bool { return got >= rev })
}

// keys is every key stored in bucket, sorted, read through its own reader.
func (h *harness) keys(t *testing.T, bucket string) []string {
	t.Helper()
	reader, err := kvcatalog.OpenCatalogReader(t.Context(), h.client, bucket)
	if err != nil {
		t.Fatalf("open %s: %v", bucket, err)
	}
	keys, err := natsclient.FilteredKeys(t.Context(), reader, ">")
	if err != nil {
		t.Fatalf("keys of %s: %v", bucket, err)
	}
	slices.Sort(keys)
	return append([]string{}, slices.Compact(keys)...)
}

func (h *harness) value(t *testing.T, bucket, k string) string {
	t.Helper()
	reader, err := kvcatalog.OpenCatalogReader(t.Context(), h.client, bucket)
	if err != nil {
		t.Fatalf("open %s: %v", bucket, err)
	}
	entry, err := reader.Get(t.Context(), k)
	if err != nil {
		t.Fatalf("get %s/%s: %v", bucket, k, err)
	}
	return string(entry.Value())
}

// The expected keys below are built from the key layouts (target.source.hex(predicate),
// predicate.entity, sha256(folded name).entity.hex(predicate)), not from the package's own builders.
func hexOf(predicate string) string { return hex.EncodeToString([]byte(predicate)) }

func nameHash(name string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(name))))
	return hex.EncodeToString(sum[:])
}

func sorted(keys ...string) []string {
	slices.Sort(keys)
	return keys
}

func assertKeys(t *testing.T, h *harness, bucket string, want []string) {
	t.Helper()
	if got := h.keys(t, bucket); !slices.Equal(got, want) {
		t.Errorf("%s keys:\n got %q\nwant %q", bucket, got, want)
	}
}

const (
	linkTo   = "test.link.to"
	armed    = "test.state.armed"
	disarmed = "test.state.disarmed"
	alias    = vocabulary.CoreIdentityAlias
)

// TestIndexReplacementThroughEveryIndex drives one entity's statements from A to B to none and then
// deletes it, and after each step reads every index bucket's complete key set. Each owned index
// holds exactly the current state, the alias index among them (ADR-114: hash(alias).entity6.
// hex(predicate)); and another source's edge to the entity survives its delete, since the source
// owns it.
func TestIndexReplacementThroughEveryIndex(t *testing.T) {
	h := startIndex(t, fixtureClient(t), `{"workers": 4}`)
	src, other, targetA, targetB := entityID(1), entityID(2), entityID(10), entityID(11)
	title := vocabulary.DCTermsTitle

	h.put(t, other, entityValue(t, other, stmt{linkTo, src}))
	revA := h.put(t, src, entityValue(t, src,
		stmt{linkTo, targetA}, stmt{armed, true}, stmt{title, "Alpha"}, stmt{alias, "alpha-1"}))
	h.awaitIndexed(t, revA)
	assertKeys(t, h, graph.BucketOutgoingIndex, sorted(src, other))
	if got, want := h.value(t, graph.BucketOutgoingIndex, src), `[{"to_entity_id":"`+targetA+`","predicate":"`+linkTo+`"}]`; got != want {
		t.Errorf("outgoing %s after A = %s, want %s", src, got, want)
	}
	assertKeys(t, h, graph.BucketIncomingIndex, sorted(
		targetA+"."+src+"."+hexOf(linkTo), src+"."+other+"."+hexOf(linkTo)))
	assertKeys(t, h, graph.BucketPredicateIndex, sorted(
		linkTo+"."+src, armed+"."+src, title+"."+src, alias+"."+src, linkTo+"."+other))
	assertKeys(t, h, graph.BucketNameIndex, sorted(nameHash("Alpha")+"."+src+"."+hexOf(title)))
	assertKeys(t, h, graph.BucketAliasIndex, sorted(nameHash("alpha-1")+"."+src+"."+hexOf(alias)))

	revB := h.put(t, src, entityValue(t, src,
		stmt{linkTo, targetB}, stmt{disarmed, true}, stmt{title, "Beta"}, stmt{alias, "beta-1"}))
	h.awaitIndexed(t, revB)
	if got, want := h.value(t, graph.BucketOutgoingIndex, src), `[{"to_entity_id":"`+targetB+`","predicate":"`+linkTo+`"}]`; got != want {
		t.Errorf("outgoing %s after B = %s, want %s", src, got, want)
	}
	assertKeys(t, h, graph.BucketIncomingIndex, sorted(
		targetB+"."+src+"."+hexOf(linkTo), src+"."+other+"."+hexOf(linkTo)))
	assertKeys(t, h, graph.BucketPredicateIndex, sorted(
		linkTo+"."+src, disarmed+"."+src, title+"."+src, alias+"."+src, linkTo+"."+other))
	assertKeys(t, h, graph.BucketNameIndex, sorted(nameHash("Beta")+"."+src+"."+hexOf(title)))
	assertKeys(t, h, graph.BucketAliasIndex, sorted(nameHash("beta-1")+"."+src+"."+hexOf(alias)))

	revNone := h.put(t, src, entityValue(t, src))
	h.awaitIndexed(t, revNone)
	if got := h.value(t, graph.BucketOutgoingIndex, src); got != `[]` {
		t.Errorf("outgoing %s after none = %s, want []", src, got)
	}
	assertKeys(t, h, graph.BucketIncomingIndex, sorted(src+"."+other+"."+hexOf(linkTo)))
	assertKeys(t, h, graph.BucketPredicateIndex, sorted(linkTo+"."+other))
	assertKeys(t, h, graph.BucketNameIndex, []string{})
	assertKeys(t, h, graph.BucketAliasIndex, []string{})

	revB2 := h.put(t, src, entityValue(t, src, stmt{linkTo, targetB}, stmt{title, "Beta"}, stmt{alias, "beta-1"}))
	h.awaitIndexed(t, revB2)
	assertKeys(t, h, graph.BucketAliasIndex, sorted(nameHash("beta-1")+"."+src+"."+hexOf(alias)))
	if err := h.states.Delete(t.Context(), src); err != nil {
		t.Fatalf("delete %s: %v", src, err)
	}
	// A later write's revision is above the delete's: the floor reaching it orders the reads below
	// after the delete's apply.
	h.awaitIndexed(t, h.put(t, entityID(50), entityValue(t, entityID(50))))
	assertKeys(t, h, graph.BucketOutgoingIndex, sorted(other, entityID(50)))
	assertKeys(t, h, graph.BucketIncomingIndex, sorted(src+"."+other+"."+hexOf(linkTo)))
	assertKeys(t, h, graph.BucketPredicateIndex, sorted(linkTo+"."+other))
	assertKeys(t, h, graph.BucketNameIndex, []string{})
	assertKeys(t, h, graph.BucketAliasIndex, []string{})
	if n := h.c.failedTotal(); n != 0 {
		t.Errorf("failed entities = %d, want 0", n)
	}
}

// TestDataFlowCountsEachEntityRead writes one entity three times with values of different sizes,
// with the coalescer on, waiting before each next write until DataFlow has counted the last one.
// So each write is read on its own, and DataFlow counts three inputs of the three lengths: one
// input is one entity graph-index reads, of the bytes it read.
func TestDataFlowCountsEachEntityRead(t *testing.T) {
	h := startIndex(t, fixtureClient(t), `{"coalesce_ms": 200}`)
	id, target := entityID(1), entityID(9)
	values := [][]byte{
		entityValue(t, id, stmt{armed, true}),
		entityValue(t, id, stmt{armed, true}, stmt{disarmed, false}),
		entityValue(t, id, stmt{linkTo, target}, stmt{armed, true}, stmt{disarmed, false}),
	}
	before := h.c.DataFlow()
	var wantBytes int64
	var last uint64
	for i, value := range values {
		last = h.put(t, id, value)
		wantBytes += int64(len(value))
		await(t, fmt.Sprintf("read %d counted", i+1),
			func(context.Context) (component.FlowMetrics, error) { return h.c.DataFlow(), nil },
			func(got component.FlowMetrics) bool { return got.Messages >= before.Messages+int64(i+1) })
	}
	h.awaitIndexed(t, last)
	after := h.c.DataFlow()
	if got := after.Messages - before.Messages; got != 3 {
		t.Errorf("DataFlow messages rose by %d, want 3", got)
	}
	if got := after.Bytes - before.Bytes; got != wantBytes {
		t.Errorf("DataFlow bytes rose by %d, want %d", got, wantBytes)
	}
	if got, want := h.value(t, graph.BucketOutgoingIndex, id), `[{"to_entity_id":"`+target+`","predicate":"`+linkTo+`"}]`; got != want {
		t.Errorf("outgoing %s = %s, want the last value's %s", id, got, want)
	}
}

// TestDataFlowCountsReplayedBytes stores entities before graph-index starts, one of them written
// twice, so the startup replay delivers each key once. The watch carries no values, so the input
// bytes come from graph-index's own reads: once the floor reaches the last write, DataFlow has
// counted one input per stored entity and the summed lengths of the values stored last.
func TestDataFlowCountsReplayedBytes(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	stored := map[string][]byte{}
	var last uint64
	write := func(id string, value []byte) {
		rev, err := states.Put(t.Context(), id, value)
		if err != nil {
			t.Fatalf("put %s: %v", id, err)
		}
		stored[id], last = value, rev
	}
	write(entityID(1), entityValue(t, entityID(1), stmt{armed, true}))
	write(entityID(2), entityValue(t, entityID(2), stmt{armed, true}, stmt{disarmed, false}))
	write(entityID(3), entityValue(t, entityID(3), stmt{linkTo, entityID(1)}))
	write(entityID(1), entityValue(t, entityID(1), stmt{armed, true}, stmt{linkTo, entityID(2)}, stmt{disarmed, false}))
	var wantBytes int64
	for _, value := range stored {
		wantBytes += int64(len(value))
	}

	h := startIndex(t, client, `{}`)
	// A lane counts the read before it completes the revision, so the floor orders the read below.
	h.awaitIndexed(t, last)
	flow := h.c.DataFlow()
	if flow.Messages != int64(len(stored)) {
		t.Errorf("DataFlow messages = %d, want %d, one per stored entity", flow.Messages, len(stored))
	}
	if flow.Bytes != wantBytes {
		t.Errorf("DataFlow bytes = %d, want %d, the stored values' total length", flow.Bytes, wantBytes)
	}
}

// TestWatchCarriesKeysOnly starts graph-index as a deployment does and reads its ENTITY_STATES
// watch's consumer from the server: it is the only consumer on the bucket's stream, and it
// delivers headers only, so a replay carries no stored values. The entity's apply orders the read
// after the watch has started and delivered.
func TestWatchCarriesKeysOnly(t *testing.T) {
	h := startIndex(t, fixtureClient(t), `{}`)
	h.awaitIndexed(t, h.put(t, entityID(1), entityValue(t, entityID(1), stmt{armed, true})))

	js, err := h.client.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(t.Context(), "KV_"+graph.BucketEntityStates)
	if err != nil {
		t.Fatal(err)
	}
	consumers := stream.ListConsumers(t.Context())
	var seen int
	for info := range consumers.Info() {
		seen++
		if !info.Config.HeadersOnly {
			t.Errorf("consumer %s on %s delivers values (HeadersOnly false); want headers only", info.Name, graph.BucketEntityStates)
		}
	}
	if err := consumers.Err(); err != nil {
		t.Fatalf("list consumers: %v", err)
	}
	if seen != 1 {
		t.Errorf("%d consumers on %s, want 1, the follower's watch", seen, graph.BucketEntityStates)
	}
}

// TestFailedWriteWithholdsReadinessAndRepairClearsIt deletes INCOMING_INDEX under the running
// index, as an operator wiping it would, and writes an entity with an edge. Its required write
// fails: the entity is counted unresolved, the follower names it and refuses queries, and the
// revision still completes, so the watermark does not pin. Once the bucket is back, one repair
// pass indexes the entity and readiness returns.
func TestFailedWriteWithholdsReadinessAndRepairClearsIt(t *testing.T) {
	h := startIndex(t, fixtureClient(t), `{}`)
	src, target := entityID(1), entityID(2)
	js, err := h.client.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	if err := js.DeleteKeyValue(t.Context(), graph.BucketIncomingIndex); err != nil {
		t.Fatalf("delete %s: %v", graph.BucketIncomingIndex, err)
	}

	rev := h.put(t, src, entityValue(t, src, stmt{linkTo, target}))
	h.awaitIndexed(t, rev)
	// The lane marks the entity failed before it completes the revision, and Indexed reached rev.
	if n := h.c.failedTotal(); n != 1 {
		t.Fatalf("failed entities = %d, want 1", n)
	}
	if stuck := h.f.Stuck(); !slices.Contains(stuck, "1 unresolved failures") {
		t.Errorf("Stuck() = %q, want it to name the unresolved write", stuck)
	}
	if err := h.f.QueryReady(t.Context()); err == nil {
		t.Errorf("QueryReady = nil while a required write is unresolved")
	}
	// graph-index counts failures without reasons: its envelope carries failed_count only
	// (graph/follower's TestGraphIndexEnvelopeUnchanged).
	published := await(t, "the unresolved write published",
		func(ctx context.Context) (graph.IndexStatusResponse, error) { return publishedEnvelope(ctx, h.client) },
		func(s graph.IndexStatusResponse) bool { return s.FailedCount == 1 })
	if published.FailedReasons != nil {
		t.Errorf("published envelope %+v carries failed_reasons; want none", published)
	}

	if _, err := kvcatalog.EnsureCatalogBucket(t.Context(), h.client, graph.BucketIncomingIndex); err != nil {
		t.Fatalf("recreate %s: %v", graph.BucketIncomingIndex, err)
	}
	h.c.repairFailedEntities(t.Context())
	await(t, "repair resolves the write",
		func(context.Context) (int64, error) { return h.c.failedTotal(), nil },
		func(n int64) bool { return n == 0 })
	assertKeys(t, h, graph.BucketIncomingIndex, sorted(target+"."+src+"."+hexOf(linkTo)))
	if stuck := h.f.Stuck(); len(stuck) != 0 {
		t.Errorf("Stuck() after repair = %q, want none", stuck)
	}
	if err := h.f.QueryReady(t.Context()); err != nil {
		t.Errorf("QueryReady after repair: %v", err)
	}
}

// TestFailedWriteAfterTheLatchWithholdsReadinessAndRepairClearsIt is the failed-write test
// above run after the bootstrap latch has set. Before the latch, QueryReady refuses an
// unresolved write through compute as well; once latched, the failed-writes check in
// QueryReady is the only refusal. The latch is awaited as a remote reader sees it: the
// published envelope reading BootstrapComplete, which is written after the follower set the
// latch.
func TestFailedWriteAfterTheLatchWithholdsReadinessAndRepairClearsIt(t *testing.T) {
	h := startIndex(t, fixtureClient(t), `{}`)
	await(t, "an envelope reporting bootstrap complete",
		func(ctx context.Context) (graph.IndexStatusResponse, error) { return publishedEnvelope(ctx, h.client) },
		func(s graph.IndexStatusResponse) bool { return s.BootstrapComplete })
	if err := h.f.QueryReady(t.Context()); err != nil {
		t.Fatalf("QueryReady after the latch, before any write: %v", err)
	}

	js, err := h.client.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	if err := js.DeleteKeyValue(t.Context(), graph.BucketIncomingIndex); err != nil {
		t.Fatalf("delete %s: %v", graph.BucketIncomingIndex, err)
	}
	src, target := entityID(1), entityID(2)
	rev := h.put(t, src, entityValue(t, src, stmt{linkTo, target}))
	h.awaitIndexed(t, rev) // the lane marks the entity failed before it completes the revision
	if n := h.c.failedTotal(); n != 1 {
		t.Fatalf("failed entities = %d, want 1", n)
	}
	if err := h.f.QueryReady(t.Context()); err == nil {
		t.Errorf("QueryReady = nil after the latch while a required write is unresolved")
	}

	if _, err := kvcatalog.EnsureCatalogBucket(t.Context(), h.client, graph.BucketIncomingIndex); err != nil {
		t.Fatalf("recreate %s: %v", graph.BucketIncomingIndex, err)
	}
	h.c.repairFailedEntities(t.Context())
	await(t, "repair resolves the write",
		func(context.Context) (int64, error) { return h.c.failedTotal(), nil },
		func(n int64) bool { return n == 0 })
	if err := h.f.QueryReady(t.Context()); err != nil {
		t.Errorf("QueryReady after repair: %v", err)
	}
}

// TestNoncanonicalValueIsRecordedAndCompletes writes, after the replay, a value naming another
// entity than its key. The lane records the key damaged, completes the revision, and holds no
// unresolved write; Stuck names the key with the refusal's reason.
func TestNoncanonicalValueIsRecordedAndCompletes(t *testing.T) {
	h := startIndex(t, fixtureClient(t), `{}`)
	bad := entityID(1)
	badRev := h.put(t, bad, entityValue(t, entityID(3), stmt{armed, true}))
	// The floor reaching badRev is the completion; the lane reported before it completed.
	h.awaitIndexed(t, badRev)
	if n := h.c.failedTotal(); n != 0 {
		t.Errorf("failed entities = %d, want 0: damage is not a failed write", n)
	}
	want := bad + " (" + string(graph.GraphStateReasonNoncanonicalEntityID) + ")"
	if stuck := h.f.Stuck(); !slices.ContainsFunc(stuck, func(s string) bool { return strings.Contains(s, want) }) {
		t.Errorf("Stuck() = %q, want it to name %s", stuck, want)
	}
}

// TestErrorCountCountsOutcomesNotOperations: ErrorCount counts each entity whose required writes
// ultimately failed and each newly damaged entity, once each. Failed KV operations, retries
// included, are the reconciliation metrics' to count, not ErrorCount's, and damage read again is
// not counted again.
func TestErrorCountCountsOutcomesNotOperations(t *testing.T) {
	t.Run("one entity whose writes fail on every attempt", func(t *testing.T) {
		h := startIndex(t, fixtureClient(t), `{}`)
		js, err := h.client.JetStream()
		if err != nil {
			t.Fatal(err)
		}
		if err := js.DeleteKeyValue(t.Context(), graph.BucketIncomingIndex); err != nil {
			t.Fatalf("delete %s: %v", graph.BucketIncomingIndex, err)
		}
		src := entityID(1)
		rev := h.put(t, src, entityValue(t, src, stmt{linkTo, entityID(2)}))
		// The lane completes the revision after its last attempt has failed and the entity is marked.
		h.awaitIndexed(t, rev)
		if got := h.c.Health().ErrorCount; got != 1 {
			t.Fatalf("ErrorCount = %d after one entity's writes failed on all %d attempts, want 1",
				got, indexWriteMaxAttempts)
		}
	})
	t.Run("one damaged entity read twice", func(t *testing.T) {
		h := startIndex(t, fixtureClient(t), `{}`)
		id := entityID(1)
		h.awaitIndexed(t, h.put(t, id, entityValue(t, entityID(3), stmt{armed, true})))
		if got := h.c.Health().ErrorCount; got != 1 {
			t.Fatalf("ErrorCount = %d after one noncanonical value, want 1", got)
		}
		h.awaitIndexed(t, h.put(t, id, []byte("not an entity state")))
		if got := h.c.Health().ErrorCount; got != 1 {
			t.Fatalf("ErrorCount = %d after the same entity was damaged again, want 1", got)
		}
	})
	t.Run("two damaged entities", func(t *testing.T) {
		h := startIndex(t, fixtureClient(t), `{}`)
		h.put(t, entityID(1), []byte("not an entity state"))
		h.awaitIndexed(t, h.put(t, entityID(2), []byte("not an entity state")))
		if got := h.c.Health().ErrorCount; got != 2 {
			t.Fatalf("ErrorCount = %d after two damaged entities, want 2", got)
		}
	})
}

// TestKVUnsafeAliasIsIndexed: an alias is indexed whatever its bytes, so "two words", which is not
// a NATS KV key, gets its row and resolves through the alias verb, beside the entity's other rows;
// a value empty after trimming is not an alias and gets no row (spec "An alias that is not a KV
// key"; ADR-114 §5).
func TestKVUnsafeAliasIsIndexed(t *testing.T) {
	h := startIndex(t, fixtureClient(t), `{}`)
	src, target := entityID(1), entityID(2)
	rev := h.put(t, src, entityValue(t, src,
		stmt{linkTo, target}, stmt{alias, "two words"}, stmt{alias, "alpha-1"}, stmt{alias, "   "}))
	h.awaitIndexed(t, rev)

	assertKeys(t, h, graph.BucketAliasIndex, sorted(
		nameHash("two words")+"."+src+"."+hexOf(alias),
		nameHash("alpha-1")+"."+src+"."+hexOf(alias)))
	assertKeys(t, h, graph.BucketOutgoingIndex, sorted(src))
	assertKeys(t, h, graph.BucketPredicateIndex, sorted(linkTo+"."+src, alias+"."+src))
	if n := h.c.failedTotal(); n != 0 {
		t.Errorf("failed entities = %d, want 0", n)
	}
	if got := resolveAlias(t, h, "two words", rev); got != src {
		t.Errorf(`alias "two words" = %q, want %q`, got, src)
	}
}
