//go:build integration

package graphindextemporal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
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

func ensureEntityStates(t *testing.T, client *natsclient.Client) jetstream.KeyValue {
	t.Helper()
	states, err := kvcatalog.EnsureCatalogBucket(t.Context(), client, graph.BucketEntityStates)
	if err != nil {
		t.Fatalf("ensure %s: %v", graph.BucketEntityStates, err)
	}
	return states
}

// newTemporal builds an initialized, unstarted graph-index-temporal from raw through
// CreateGraphIndexTemporal, on registry, logging to logger (nowhere when nil).
func newTemporal(t *testing.T, client *natsclient.Client, raw string, registry *metric.MetricsRegistry, logger *slog.Logger) *Component {
	t.Helper()
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	built, err := CreateGraphIndexTemporal(json.RawMessage(raw), component.Dependencies{
		NATSClient: client, MetricsRegistry: registry, Logger: logger,
	})
	if err != nil {
		t.Fatalf("CreateGraphIndexTemporal: %v", err)
	}
	c := built.(*Component)
	if err := c.Initialize(); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	return c
}

// stopBound bounds a cleanup Stop: long enough for any healthy Stop, so the bound never decides
// a test.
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

// startTemporal builds graph-index-temporal on registry, logging to logger (nowhere when nil),
// and starts it; the test's cleanup stops it.
func startTemporal(t *testing.T, client *natsclient.Client, registry *metric.MetricsRegistry, logger *slog.Logger) *Component {
	t.Helper()
	c := newTemporal(t, client, `{}`, registry, logger)
	if err := c.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { stopComponent(t, c) })
	return c
}

// await polls observe until done accepts its value; go test -timeout is the one deadline.
func await[T any](t *testing.T, what string, observe func(context.Context) (T, error), done func(T) bool) T {
	t.Helper()
	v, err := probe.Await(t.Context(), observe, done)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return v
}

// awaitApplied waits until the follower's floor reaches rev and it answers queries: every
// delivered revision at or below rev is in the index.
func awaitApplied(t *testing.T, c *Component, rev uint64) {
	t.Helper()
	await(t, fmt.Sprintf("revision %d applied and the follower ready", rev),
		func(ctx context.Context) (bool, error) {
			f := c.follower.Load()
			return f.Indexed() >= rev && f.QueryReady(ctx) == nil, nil
		}, func(ok bool) bool { return ok })
}

// putObserved writes key holding one observation at at, and returns the revision.
func putObserved(t *testing.T, kv jetstream.KeyValue, key string, at time.Time) uint64 {
	t.Helper()
	return putTriples(t, kv, key, observedAt(key, at), stamp)
}

// putUnusable writes key holding one observation that is not a time, and returns the revision.
func putUnusable(t *testing.T, kv jetstream.KeyValue, key string) uint64 {
	t.Helper()
	return putTriples(t, kv, key, []message.Triple{triple(key, vocabulary.TimeObservationRecorded, "yesterday")}, stamp)
}

// putTriples writes key holding triples and written at updatedAt, as graph-ingest stores it, and
// returns the revision.
func putTriples(t *testing.T, kv jetstream.KeyValue, key string, triples []message.Triple, updatedAt time.Time) uint64 {
	t.Helper()
	return putRaw(t, kv, key, stateEntry(t, key, 0, triples, updatedAt).Value)
}

// putRaw writes value under key as it is, and returns its revision.
func putRaw(t *testing.T, kv jetstream.KeyValue, key string, value []byte) uint64 {
	t.Helper()
	rev, err := kv.Put(t.Context(), key, value)
	if err != nil {
		t.Fatalf("put %s: %v", key, err)
	}
	return rev
}

// remove deletes key and returns the delete marker's revision, the stream's last sequence:
// nothing else writes the bucket.
func remove(t *testing.T, kv jetstream.KeyValue, key string) uint64 {
	t.Helper()
	if err := kv.Delete(t.Context(), key); err != nil {
		t.Fatalf("delete %s: %v", key, err)
	}
	status, err := kv.Status(t.Context())
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	return status.(*jetstream.KeyValueBucketStatus).StreamInfo().State.LastSeq
}

// requestBound bounds one request: long enough for any healthy reply, so the bound never decides
// a test.
const requestBound = time.Hour

// subject is the subject the verb table declares for graph-index-temporal's range verb.
func subject(tb testing.TB) string {
	tb.Helper()
	for _, v := range graph.QueryVerbs() {
		if v.Responder == graph.ResponderGraphIndexTemporal && v.Name == "range" {
			return v.Subject
		}
	}
	tb.Fatalf("graph.QueryVerbs declares no range verb for graph-index-temporal")
	return ""
}

// ask sends body on the range verb's subject once and returns the reply or the refusal.
func ask(t *testing.T, client *natsclient.Client, body string) ([]byte, error) {
	t.Helper()
	return client.RequestClassified(t.Context(), subject(t), []byte(body), requestBound)
}

// answer sends body on the range verb once and requires an answer, decoded with unknown fields
// refused, so a reply carrying a field the table's type does not declare fails here.
func answer(t *testing.T, client *natsclient.Client, body string) graph.QueryResponse[graph.TemporalData] {
	t.Helper()
	raw, err := ask(t, client, body)
	if err != nil {
		t.Fatalf("range %s: %v", body, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var reply graph.QueryResponse[graph.TemporalData]
	if err := decoder.Decode(&reply); err != nil {
		t.Fatalf("range %s: reply %s: %v", body, raw, err)
	}
	return reply
}

// refusal requires err to be a refusal of class with code, and returns it.
func refusal(t *testing.T, what string, raw []byte, err error, class errs.ErrorClass, code string) *errs.ClassifiedError {
	t.Helper()
	var refused *errs.ClassifiedError
	if !errors.As(err, &refused) || refused.Class != class || refused.Code != code {
		t.Fatalf("%s: reply %s err %v, want class %v code %q", what, raw, err, class, code)
	}
	return refused
}

// rangeBody is a range request from start to end, both written to the nanosecond, with extra
// appended inside the object (empty or starting with a comma).
func rangeBody(start, end time.Time, extra string) string {
	return fmt.Sprintf(`{"start_time":%q,"end_time":%q%s}`,
		start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano), extra)
}

// everything is a range holding every time an entity can have, years 0 to 9999, at the largest
// limit.
var everything = rangeBody(time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC),
	time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC), `,"limit":1000`)

// sameHits says got holds want's entities in want's order, each at the same instant, in UTC as the
// reply writes it.
func sameHits(got, want []graph.TemporalHit) bool {
	return slices.EqualFunc(got, want, func(g, w graph.TemporalHit) bool {
		return g.EntityID == w.EntityID && g.Time.Equal(w.Time) && g.Time.Location() == time.UTC
	})
}

// Times the tests write, an hour apart, so a range around one holds no other.
var (
	hour1 = time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	hour2 = time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC)
	hour3 = time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	hour4 = time.Date(2026, 12, 8, 4, 0, 0, 0, time.UTC)
)

// around is a range from a minute before at to a minute after it.
func around(at time.Time) string { return rangeBody(at.Add(-time.Minute), at.Add(time.Minute), "") }

// gate is a log handler that holds the first error record naming entity until the test releases
// it. graph-index-temporal logs a damaged entity from inside the follower's delivery, before it
// completes the revision, so while that record is held the initial build cannot complete: a
// logger writing to a slow sink holds it the same way.
type gate struct {
	entity  string
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	done    sync.Once
}

func newGate(entity string) *gate {
	return &gate{entity: entity, entered: make(chan struct{}), release: make(chan struct{})}
}

func (g *gate) logger() *slog.Logger { return slog.New(g) }

// open lets the held record, and every later one, through.
func (g *gate) open() { g.done.Do(func() { close(g.release) }) }

func (g *gate) Enabled(context.Context, slog.Level) bool { return true }

func (g *gate) Handle(_ context.Context, r slog.Record) error {
	if r.Level < slog.LevelError {
		return nil
	}
	held := false
	r.Attrs(func(a slog.Attr) bool {
		held = held || (a.Key == "entity" && a.Value.String() == g.entity)
		return !held
	})
	if held {
		g.once.Do(func() { close(g.entered) })
		<-g.release
	}
	return nil
}

func (g *gate) WithAttrs([]slog.Attr) slog.Handler { return g }
func (g *gate) WithGroup(string) slog.Handler      { return g }

// startGated writes an entity observed at hour1 and then a value under damaged that does not
// decode, and starts graph-index-temporal with a logger that holds the damaged entity's error
// record: when startGated returns, the follower is inside that delivery and the initial build
// cannot complete until the gate opens. The gate opens at the latest when the test ends, before
// the cleanup's Stop, which joins the delivery.
func startGated(t *testing.T, client *natsclient.Client, states jetstream.KeyValue, timedKey, damaged string) (*Component, *gate) {
	t.Helper()
	putObserved(t, states, timedKey, hour1)
	putRaw(t, states, damaged, []byte(`{not json`))
	g := newGate(damaged)
	c := newTemporal(t, client, `{}`, metric.NewMetricsRegistry(), g.logger())
	if err := c.Start(t.Context()); err != nil {
		g.open()
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { stopComponent(t, c) })
	// Cleanups run last registered first, so the gate opens before the Stop above joins the
	// delivery it holds.
	t.Cleanup(g.open)
	<-g.entered // the follower is inside the damaged entity's delivery
	return c, g
}

// TestRestartRebuildsSameAnswers: entities are written, one moved, one deleted and one given an
// unusable time before graph-index-temporal starts; the range verb answers only the live timed
// entities at their current times, and a second graph-index-temporal started after the first
// stopped gives the same answers.
func TestRestartRebuildsSameAnswers(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	const (
		a = "c360.time.test.plant.sensor.a"
		b = "c360.time.test.plant.sensor.b"
		c = "c360.time.test.plant.sensor.c"
		d = "c360.time.test.plant.sensor.d"
	)
	putObserved(t, states, a, hour1)
	putObserved(t, states, b, hour2)
	putObserved(t, states, c, hour3)
	putUnusable(t, states, d)
	putObserved(t, states, b, hour4)
	last := remove(t, states, c)

	// Written out from the writes above: a where it was written, b where it moved, c gone, d
	// counted and not placed.
	want := map[string][]graph.TemporalHit{
		everything:    {{EntityID: a, Time: hour1}, {EntityID: b, Time: hour4}},
		around(hour2): {},
		around(hour3): {},
		around(hour4): {{EntityID: b, Time: hour4}},
	}
	check := func(what string, c *Component) {
		t.Helper()
		awaitApplied(t, c, last)
		for body, hits := range want {
			got := answer(t, client, body).Data
			if !sameHits(got.Results, hits) || got.Truncated || got.UnusableTimes != 1 {
				t.Fatalf("%s, range %s = %+v; want %+v, unusable_times 1", what, body, got, hits)
			}
		}
	}

	first := newTemporal(t, client, `{}`, metric.NewMetricsRegistry(), nil)
	if err := first.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	check("before the restart", first)
	stopNow(t, first)

	check("after the restart", startTemporal(t, client, metric.NewMetricsRegistry(), nil))
}

// TestUnusableTimesCounted: an entity holding an observation of "yesterday" and one with no
// observation and no write time are in no answer and counted in every reply's unusable_times,
// whatever the range, with damaged_entities 0; once valid times are written the count returns to
// 0 and both are answered.
func TestUnusableTimesCounted(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startTemporal(t, client, metric.NewMetricsRegistry(), nil)
	const (
		good     = "c360.time.test.plant.sensor.good"
		bad      = "c360.time.test.plant.sensor.bad"
		timeless = "c360.time.test.plant.sensor.timeless"
	)
	putObserved(t, states, good, hour1)
	putUnusable(t, states, bad)
	awaitApplied(t, c, putTriples(t, states, timeless, []message.Triple{triple(timeless, "test.name.label", "x")}, time.Time{}))

	// The last range holds no entity: the count is of every entity, not of those in the range.
	for _, body := range []string{everything, around(hour1), around(time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC))} {
		reply := answer(t, client, body)
		if reply.Data.UnusableTimes != 2 || reply.DamagedEntities != 0 || slices.ContainsFunc(reply.Data.Results,
			func(h graph.TemporalHit) bool { return h.EntityID == bad || h.EntityID == timeless }) {
			t.Fatalf("range %s = %+v, damaged %d; want unusable_times 2, damaged 0, neither %s nor %s answered",
				body, reply.Data, reply.DamagedEntities, bad, timeless)
		}
	}

	putObserved(t, states, bad, hour2)
	awaitApplied(t, c, putObserved(t, states, timeless, hour3))
	got := answer(t, client, everything).Data
	want := []graph.TemporalHit{{EntityID: good, Time: hour1}, {EntityID: bad, Time: hour2}, {EntityID: timeless, Time: hour3}}
	if !sameHits(got.Results, want) || got.UnusableTimes != 0 {
		t.Fatalf("after valid writes = %+v; want %+v, unusable_times 0", got, want)
	}
}

// TestDamagedEntityLeftOutAndCounted: an entity whose stored value does not decode is left out of
// every answer and counted in the envelope's damaged_entities, its earlier time gone; an entity
// with an unusable time beside it is counted apart, in unusable_times. A reply that answers
// neither has each count at 1, and each returns to 0 once a valid value is written.
func TestDamagedEntityLeftOutAndCounted(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startTemporal(t, client, metric.NewMetricsRegistry(), nil)
	const (
		good     = "c360.time.test.plant.sensor.good"
		damaged  = "c360.time.test.plant.sensor.damaged"
		unusable = "c360.time.test.plant.sensor.unusable"
	)
	putObserved(t, states, good, hour1)
	putObserved(t, states, damaged, hour1)
	putUnusable(t, states, unusable)
	awaitApplied(t, c, putRaw(t, states, damaged, []byte(`{not json`)))

	for _, body := range []string{everything, around(hour1)} {
		reply := answer(t, client, body)
		if ids := hitIDs(reply.Data.Results); !slices.Equal(ids, []string{good}) || reply.DamagedEntities != 1 ||
			reply.Data.UnusableTimes != 1 {
			t.Fatalf("range %s = %+v, damaged %d; want [%s], damaged_entities 1, unusable_times 1",
				body, reply.Data, reply.DamagedEntities, good)
		}
	}

	putObserved(t, states, unusable, hour3)
	awaitApplied(t, c, putObserved(t, states, damaged, hour2))
	reply := answer(t, client, everything)
	want := []graph.TemporalHit{{EntityID: good, Time: hour1}, {EntityID: damaged, Time: hour2}, {EntityID: unusable, Time: hour3}}
	if !sameHits(reply.Data.Results, want) || reply.DamagedEntities != 0 || reply.Data.UnusableTimes != 0 {
		t.Fatalf("after valid writes = %+v, damaged %d; want %+v, both counts 0", reply.Data, reply.DamagedEntities, want)
	}
}
