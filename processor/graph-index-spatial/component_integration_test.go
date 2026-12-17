//go:build integration

package graphindexspatial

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

// newSpatial builds an initialized, unstarted graph-index-spatial from raw through
// CreateGraphIndexSpatial, on registry, logging to logger (nowhere when nil).
func newSpatial(t *testing.T, client *natsclient.Client, raw string, registry *metric.MetricsRegistry, logger *slog.Logger) *Component {
	t.Helper()
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	built, err := CreateGraphIndexSpatial(json.RawMessage(raw), component.Dependencies{
		NATSClient: client, MetricsRegistry: registry, Logger: logger,
	})
	if err != nil {
		t.Fatalf("CreateGraphIndexSpatial: %v", err)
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

// startSpatial builds graph-index-spatial on registry, logging to logger (nowhere when nil), and
// starts it; the test's cleanup stops it.
func startSpatial(t *testing.T, client *natsclient.Client, registry *metric.MetricsRegistry, logger *slog.Logger) *Component {
	t.Helper()
	c := newSpatial(t, client, `{}`, registry, logger)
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

// putAt writes key located at lat, lon and returns the revision.
func putAt(t *testing.T, kv jetstream.KeyValue, key string, lat, lon float64) uint64 {
	t.Helper()
	return putTriples(t, kv, key, at(key, lat, lon))
}

// putTriples writes key holding triples, as graph-ingest stores it, and returns the revision.
func putTriples(t *testing.T, kv jetstream.KeyValue, key string, triples []message.Triple) uint64 {
	t.Helper()
	return putRaw(t, kv, key, stateEntry(t, key, 0, triples).Value)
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

// subject is the subject the verb table declares for graph-index-spatial's verb.
func subject(t *testing.T, verb string) string {
	t.Helper()
	for _, v := range graph.QueryVerbs() {
		if v.Responder == graph.ResponderGraphIndexSpatial && v.Name == verb {
			return v.Subject
		}
	}
	t.Fatalf("graph.QueryVerbs declares no %s verb for graph-index-spatial", verb)
	return ""
}

// ask sends body on verb's subject once and returns the reply or the refusal.
func ask(t *testing.T, client *natsclient.Client, verb, body string) ([]byte, error) {
	t.Helper()
	return client.RequestClassified(t.Context(), subject(t, verb), []byte(body), requestBound)
}

// answer sends body on verb once and requires an answer, decoded with unknown fields refused, so
// a reply carrying a field the table's type does not declare fails here.
func answer(t *testing.T, client *natsclient.Client, verb, body string) graph.QueryResponse[graph.SpatialData] {
	t.Helper()
	raw, err := ask(t, client, verb, body)
	if err != nil {
		t.Fatalf("%s %s: %v", verb, body, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var reply graph.QueryResponse[graph.SpatialData]
	if err := decoder.Decode(&reply); err != nil {
		t.Fatalf("%s %s: reply %s: %v", verb, body, raw, err)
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

// world is a box holding every position on the globe.
const world = `{"north":90,"south":-90,"east":180,"west":-180,"limit":1000}`

// worldPolygon is a polygon holding every position on the globe, on its edge included. Its vertices
// on longitude 0 keep every edge within 180 degrees of longitude, which the polygon verb requires.
const worldPolygon = `{"polygon":{"type":"Polygon","coordinates":[[[-180,-90],[0,-90],[180,-90],[180,90],[0,90],[-180,90],[-180,-90]]]},"limit":1000}`

// gate is a log handler that holds the first error record naming entity until the test releases
// it. graph-index-spatial logs a damaged entity from inside the follower's delivery, before it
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

// startGated writes a located entity and then a value under damaged that does not decode, and
// starts graph-index-spatial with a logger that holds the damaged entity's error record: when
// startGated returns, the follower is inside that delivery and the initial build cannot complete
// until the gate opens. The gate opens at the latest when the test ends, before the cleanup's
// Stop, which joins the delivery.
func startGated(t *testing.T, client *natsclient.Client, states jetstream.KeyValue, locatedKey, damaged string) (*Component, *gate) {
	t.Helper()
	putAt(t, states, locatedKey, 10, 10)
	putRaw(t, states, damaged, []byte(`{not json`))
	g := newGate(damaged)
	c := newSpatial(t, client, `{}`, metric.NewMetricsRegistry(), g.logger())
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

// TestIndexGauges: after three entities are located, one has an unusable location and one
// located entity is deleted, the located gauge reads 2 and unusable_locations 1, on the registry
// graph-index-spatial was given.
func TestIndexGauges(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	registry := metric.NewMetricsRegistry()
	c := startSpatial(t, client, registry, nil)

	putAt(t, states, "c360.geo.test.fleet.drone.a", 1, 1)
	putAt(t, states, "c360.geo.test.fleet.drone.b", 2, 2)
	putAt(t, states, "c360.geo.test.fleet.drone.c", 3, 3)
	putAt(t, states, "c360.geo.test.fleet.drone.d", 95, 3)
	rev := remove(t, states, "c360.geo.test.fleet.drone.c")
	awaitApplied(t, c, rev)

	families, err := registry.PrometheusRegistry().Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	got := map[string]float64{}
	for _, family := range families {
		for _, m := range family.GetMetric() {
			got[family.GetName()] = m.GetGauge().GetValue()
		}
	}
	want := map[string]float64{"semengine_graph_index_spatial_located": 2, "semengine_graph_index_spatial_unusable_locations": 1}
	for name, value := range want {
		if v, ok := got[name]; !ok || v != value {
			t.Errorf("%s = %v (present %t); want %v", name, v, ok, value)
		}
	}
}

// answers is what both verbs answer for every position on the globe.
func answers(t *testing.T, client *natsclient.Client) (bounds, polygon graph.SpatialData) {
	t.Helper()
	return answer(t, client, "bounds", world).Data, answer(t, client, "polygon", worldPolygon).Data
}

// TestRestartRebuildsSameAnswers: entities are written, one moved, one deleted and one given an
// unusable location before graph-index-spatial starts; both verbs answer only the live located
// entities at their current positions, and a second graph-index-spatial started after the first
// stopped gives the same answers.
func TestRestartRebuildsSameAnswers(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	const (
		a = "c360.geo.test.fleet.drone.a"
		b = "c360.geo.test.fleet.drone.b"
		c = "c360.geo.test.fleet.drone.c"
		d = "c360.geo.test.fleet.drone.d"
	)
	putAt(t, states, a, 10, 10)
	putAt(t, states, b, 20, 20)
	putAt(t, states, c, 30, 30)
	putTriples(t, states, d, append(at(d, 40, 40), triple(d, "geo.location.altitude", "high")))
	putAt(t, states, b, -20, -21.5)
	last := remove(t, states, c)

	// Written out from the writes above: a where it was written, b where it moved, c gone, d
	// counted and not placed.
	want := graph.SpatialData{
		Results:           []graph.SpatialHit{{EntityID: a, Lat: 10, Lon: 10}, {EntityID: b, Lat: -20, Lon: -21.5}},
		UnusableLocations: 1,
	}
	check := func(what string, c *Component) {
		t.Helper()
		awaitApplied(t, c, last)
		bounds, polygon := answers(t, client)
		for verb, got := range map[string]graph.SpatialData{"bounds": bounds, "polygon": polygon} {
			if !slices.Equal(got.Results, want.Results) || got.Truncated || got.UnusableLocations != want.UnusableLocations {
				t.Fatalf("%s, %s = %+v; want %+v", what, verb, got, want)
			}
		}
	}

	first := newSpatial(t, client, `{}`, metric.NewMetricsRegistry(), nil)
	if err := first.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	check("before the restart", first)
	stopNow(t, first)

	check("after the restart", startSpatial(t, client, metric.NewMetricsRegistry(), nil))
}

// TestUnusableLocationsCounted: an entity holding a latitude of 95 is in no answer and counted in
// every reply's unusable_locations, whatever the request, with damaged_entities 0; once a valid
// location is written the count returns to 0 and the entity is answered.
func TestUnusableLocationsCounted(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)
	const (
		good = "c360.geo.test.fleet.drone.good"
		bad  = "c360.geo.test.fleet.drone.bad"
	)
	putAt(t, states, good, 10, 10)
	awaitApplied(t, c, putAt(t, states, bad, 95, 10))

	// The last box holds neither entity: the count is of every entity, not of those near the box.
	for _, q := range []struct{ verb, body string }{
		{"bounds", world}, {"polygon", worldPolygon}, {"bounds", `{"north":-60,"south":-70,"east":-100,"west":-110}`},
	} {
		reply := answer(t, client, q.verb, q.body)
		if reply.Data.UnusableLocations != 1 || reply.DamagedEntities != 0 || slices.ContainsFunc(reply.Data.Results,
			func(h graph.SpatialHit) bool { return h.EntityID == bad }) {
			t.Fatalf("%s %s = %+v, damaged %d; want unusable_locations 1, damaged 0, %s not answered",
				q.verb, q.body, reply.Data, reply.DamagedEntities, bad)
		}
	}

	awaitApplied(t, c, putAt(t, states, bad, 9, 10))
	reply := answer(t, client, "bounds", world)
	if ids := hitIDsOf(reply.Data); reply.Data.UnusableLocations != 0 || !slices.Equal(ids, []string{bad, good}) {
		t.Fatalf("after a valid write = %+v; want both answered, unusable_locations 0", reply.Data)
	}
}

func hitIDsOf(data graph.SpatialData) []string { return hitIDs(data.Results) }

// TestDamagedEntityLeftOutAndCounted: an entity whose stored value does not decode is left out of
// every answer and counted in the envelope's damaged_entities, its earlier position gone; an
// entity with an unusable location beside it is counted apart, in unusable_locations. A reply
// that answers neither has each count at 1, and each returns to 0 once a valid value is written.
func TestDamagedEntityLeftOutAndCounted(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	c := startSpatial(t, client, metric.NewMetricsRegistry(), nil)
	const (
		good     = "c360.geo.test.fleet.drone.good"
		damaged  = "c360.geo.test.fleet.drone.damaged"
		unusable = "c360.geo.test.fleet.drone.unusable"
	)
	putAt(t, states, good, 10, 10)
	putAt(t, states, damaged, 10, 10)
	putAt(t, states, unusable, 95, 10)
	awaitApplied(t, c, putRaw(t, states, damaged, []byte(`{not json`)))

	for verb, body := range map[string]string{"bounds": world, "polygon": worldPolygon} {
		reply := answer(t, client, verb, body)
		if ids := hitIDsOf(reply.Data); !slices.Equal(ids, []string{good}) || reply.DamagedEntities != 1 ||
			reply.Data.UnusableLocations != 1 {
			t.Fatalf("%s = %+v, damaged %d; want [%s], damaged_entities 1, unusable_locations 1",
				verb, reply.Data, reply.DamagedEntities, good)
		}
	}

	putAt(t, states, unusable, 11, 10)
	awaitApplied(t, c, putAt(t, states, damaged, 12, 10))
	reply := answer(t, client, "bounds", world)
	if ids := hitIDsOf(reply.Data); !slices.Equal(ids, []string{damaged, good, unusable}) || reply.DamagedEntities != 0 ||
		reply.Data.UnusableLocations != 0 {
		t.Fatalf("after valid writes = %+v, damaged %d; want all three, both counts 0", reply.Data, reply.DamagedEntities)
	}
}
