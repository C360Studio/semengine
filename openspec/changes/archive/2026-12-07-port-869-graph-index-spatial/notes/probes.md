# Pin probes for port-869-graph-index-spatial

Pin `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`, exported with `git -C <semstreams> archive 8b99efe9 | tar -x -C
/tmp/probe869` (local only; nothing in either repository changes). Go `go1.26.4 darwin/arm64`. The probe test file is
reproduced below; it uses the pin's own test fake (`mockKVBucket`, `component_test.go:23-140`).

## P1. The pin's own tests

```text
$ go test -count=5 -shuffle=on -p 1 -cpu 1 ./processor/graph-index-spatial/
ok   github.com/c360studio/semstreams/processor/graph-index-spatial  26.486s
$ go test -race -count=1 ./processor/graph-index-spatial/
ok   github.com/c360studio/semstreams/processor/graph-index-spatial  6.659s
$ go test -count=1 -cover ./processor/graph-index-spatial/
ok   ...  coverage: 71.8% of statements
```

Lines this repository's test rules refuse (`grep -n -E 'time\.Sleep|\.Skip\(|SkipNow|//go:build'`):
`integration_test.go:1`, `lifecycle_integration_test.go:1` (`//go:build integration`, allowed);
`integration_test.go:330`, `component_test.go:631`, `:912`, `predicate_contract_test.go:268` (`time.Sleep`);
`component_test.go:622`, `:698`, `:720`, `:735`, `:757`, `:901` (`t.Skip`). None is carried (design D7).

The lifecycle suite (`internal/harness/lifecycletest`) was not run against the pin: the pin's hand-written lifecycle
(`component.go:166-683`) is replaced whole by `component.Lifecycle` and `graph/follower`, and no design statement rests
on how the pin's lifecycle behaves. The port runs the suite (task 3.6).

## P2-P9. Behaviour

```text
$ go test -count=1 -run 'TestProbe' -v ./processor/graph-index-spatial/
P2 move: cells=2, hits at old position=1
P3 delete: hits after delete=1
P4 write failure: errors=1, reply=[] err=<nil>
P5 limit 2 of 8 over 50 runs: 8 distinct result sets
P6 antimeridian: east<west hits=0, east>180 hits=1, cells(east<west)=true
P7 precision: p1=geo_1_30000_57000 p7=geo_7_30000_57000 p12=geo_12_30000_57000
P7 validate precision 1: <nil>
P8 corrupt cell rewritten as: {"entities":{"acme.ops.robotics.gcs.drone.001":{...}},"last_update":...}
P9 unknown request key err=<nil>
P9 unknown config key err=<nil>
P9 limit 1e6 err=<nil>
```

- **P2.** An entity written at (10, 10) and then at (50, 50) is still found by a box around (10, 10): the old cell keeps
  it (`component.go:902-954` adds to the new cell and never removes from the old).
- **P3.** A delete leaves the entity indexed and found (`component.go:956-960`, "spatial cleanup not fully
  implemented").
- **P4.** A failed cell write raises the error counter and the entity is absent; the bounds reply is `[]` with no
  error and nothing in it says an entity is missing (`component.go:830-836`; #111 item 4).
- **P5.** With 8 matches and limit 2, 50 runs returned 8 different pairs: the cut follows map order
  (`query.go:182-198`) and nothing marks it (#111 item 4).
- **P6.** A box with `west` 179 and `east` -179 (crossing the antimeridian) finds nothing: the cell range is inverted,
  so the handler scans every key and the plain comparison matches nothing (`query.go:186-187`, `:244-247`). A box
  with `east` 181 finds the entity at longitude 179.5.
- **P7.** `geohash_precision` 1 and 12 are accepted (`component.go:77-79`) and bin exactly as 7 does
  (`component.go:984-986`), under a key prefix of their own.
- **P8.** A cell whose stored value does not decode is replaced by one holding only the entity being written, dropping
  every other entity in the cell (`component.go:906-913`).
- **P9.** An unknown request key, an unknown config key, and a limit of 1,000,000 are all accepted (`query.go:79-86`,
  `component.go:226`).

## Probe source

`processor/graph-index-spatial/probe869_test.go` in the scratch copy:

```go
package graphindexspatial

import (
    "context"
    "encoding/json"
    "errors"
    "io"
    "log/slog"
    "sort"
    "time"
    "testing"

    "github.com/c360studio/semstreams/graph"
    "github.com/c360studio/semstreams/message"
    "github.com/nats-io/nats.go/jetstream"
)

type probeEntry struct {
    key  string
    data []byte
    op   jetstream.KeyValueOp
}

func (e probeEntry) Key() string                     { return e.key }
func (e probeEntry) Value() []byte                   { return e.data }
func (e probeEntry) Revision() uint64                { return 1 }
func (e probeEntry) Created() time.Time { return time.Time{} }
func (e probeEntry) Delta() uint64                   { return 0 }
func (e probeEntry) Operation() jetstream.KeyValueOp { return e.op }
func (e probeEntry) Bucket() string                  { return "ENTITY_STATES" }

const probeID = "acme.ops.robotics.gcs.drone.001"

func probeState(t *testing.T, lat, lon float64) []byte {
    t.Helper()
    st := &graph.EntityState{ID: probeID, MessageType: message.Type{Domain: "d", Category: "c", Version: "v1"}, Version: 1,
        Triples: []message.Triple{
            {Subject: probeID, Predicate: "geo.location.latitude", Object: lat, Source: "s"},
            {Subject: probeID, Predicate: "geo.location.longitude", Object: lon, Source: "s"},
        }}
    b, err := graph.MarshalEntityState(st)
    if err != nil {
        t.Fatalf("marshal: %v", err)
    }
    return b
}

func probeComponent(b *mockKVBucket) *Component {
    c := &Component{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), spatialBucket: b, config: DefaultConfig()}
    c.bootstrapComplete.Store(true)
    return c
}

func probeBounds(t *testing.T, c *Component, req string) []SpatialResult {
    out, err := c.handleQueryBoundsNATS(context.Background(), []byte(req))
    if err != nil {
        t.Fatalf("bounds: %v", err)
    }
    var r []SpatialResult
    _ = json.Unmarshal(out, &r)
    return r
}

// P2: a moved entity stays in its old cell.
func TestProbeMoveLeavesStale(t *testing.T) {
    b := newMockKVBucket()
    c := probeComponent(b)
    c.processEntityUpdate(context.Background(), probeEntry{key: probeID, data: probeState(t, 10, 10), op: jetstream.KeyValuePut})
    c.processEntityUpdate(context.Background(), probeEntry{key: probeID, data: probeState(t, 50, 50), op: jetstream.KeyValuePut})
    old := probeBounds(t, c, `{"north":11,"south":9,"east":11,"west":9}`)
    t.Logf("P2 move: cells=%d, hits at old position=%d", len(b.data), len(old))
}

// P3: a delete leaves the entity indexed.
func TestProbeDeleteLeavesEntity(t *testing.T) {
    b := newMockKVBucket()
    c := probeComponent(b)
    c.processEntityUpdate(context.Background(), probeEntry{key: probeID, data: probeState(t, 10, 10), op: jetstream.KeyValuePut})
    c.applyEntityWatchEntry(context.Background(), probeEntry{key: probeID, op: jetstream.KeyValueDelete})
    r := probeBounds(t, c, `{"north":11,"south":9,"east":11,"west":9}`)
    t.Logf("P3 delete: hits after delete=%d", len(r))
}

// P4: a failed index write is counted and dropped; the query does not say so.
func TestProbeWriteFailureSilent(t *testing.T) {
    b := newMockKVBucket()
    b.putFunc = func(context.Context, string, []byte) (uint64, error) { return 0, errors.New("boom") }
    c := probeComponent(b)
    // Create is not routed through putFunc; force the Update path by seeding a cell.
    key := c.calculateGeohash(10, 10, c.config.GeohashPrecision)
    b.data[key] = []byte(`{"entities":{}}`)
    c.processEntityUpdate(context.Background(), probeEntry{key: probeID, data: probeState(t, 10, 10), op: jetstream.KeyValuePut})
    out, err := c.handleQueryBoundsNATS(context.Background(), []byte(`{"north":11,"south":9,"east":11,"west":9}`))
    t.Logf("P4 write failure: errors=%d, reply=%s err=%v", c.errors, out, err)
}

// P5: a limit cut is unmarked and the kept subset depends on map order.
func TestProbeLimitCut(t *testing.T) {
    cell := spatialCellData{Entities: map[string]struct {
        Lat float64 `json:"lat"`
        Lon float64 `json:"lon"`
        Alt float64 `json:"alt"`
    }{}}
    for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
        cell.Entities[id] = struct {
            Lat float64 `json:"lat"`
            Lon float64 `json:"lon"`
            Alt float64 `json:"alt"`
        }{Lat: 5, Lon: 5}
    }
    seen := map[string]bool{}
    for range 50 {
        r := filterEntitiesByPolygon([]spatialCellData{cell}, areaOfInterest, 2)
        ids := []string{r[0].ID, r[1].ID}
        sort.Strings(ids)
        seen[ids[0]+ids[1]] = true
    }
    t.Logf("P5 limit 2 of 8 over 50 runs: %d distinct result sets", len(seen))
}

// P6: a box across the antimeridian finds nothing.
func TestProbeAntimeridian(t *testing.T) {
    b := newMockKVBucket()
    c := probeComponent(b)
    c.processEntityUpdate(context.Background(), probeEntry{key: probeID, data: probeState(t, 0, 179.5), op: jetstream.KeyValuePut})
    r1 := probeBounds(t, c, `{"north":1,"south":-1,"east":-179,"west":179}`)
    r2 := probeBounds(t, c, `{"north":1,"south":-1,"east":181,"west":179}`)
    t.Logf("P6 antimeridian: east<west hits=%d, east>180 hits=%d, cells(east<west)=%v", len(r1), len(r2), geohashCellsInBounds(1, -1, -179, 179, 6) == nil)
}

// P7: precision outside 4..8 is accepted and bins like 7 under its own key prefix.
func TestProbePrecision(t *testing.T) {
    c := &Component{}
    t.Logf("P7 precision: p1=%s p7=%s p12=%s", c.calculateGeohash(10, 10, 1), c.calculateGeohash(10, 10, 7), c.calculateGeohash(10, 10, 12))
    cfg := DefaultConfig()
    cfg.GeohashPrecision = 1
    t.Logf("P7 validate precision 1: %v", cfg.Validate())
}

// P8: a cell value that does not decode is replaced, dropping the other entities in it.
func TestProbeCorruptCell(t *testing.T) {
    b := newMockKVBucket()
    c := probeComponent(b)
    key := c.calculateGeohash(10, 10, c.config.GeohashPrecision)
    b.data[key] = []byte(`not json`)
    c.processEntityUpdate(context.Background(), probeEntry{key: probeID, data: probeState(t, 10, 10), op: jetstream.KeyValuePut})
    t.Logf("P8 corrupt cell rewritten as: %s", b.data[key])
}

// P9: an unknown request key and an unknown config key are accepted.
func TestProbeUnknownKeys(t *testing.T) {
    c := probeComponent(newMockKVBucket())
    _, err := c.handleQueryBoundsNATS(context.Background(), []byte(`{"north":1,"south":-1,"east":1,"west":-1,"nrth":5}`))
    t.Logf("P9 unknown request key err=%v", err)
    _, _, _, err = resolveConfig([]byte(`{"geohash_precison":7}`))
    t.Logf("P9 unknown config key err=%v", err)
    _, err = c.handleQueryBoundsNATS(context.Background(), []byte(`{"north":1,"south":-1,"east":1,"west":-1,"limit":1000000}`))
    t.Logf("P9 limit 1e6 err=%v", err)
}
```
