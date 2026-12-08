# Pin probes for port-870-graph-index-temporal

Pin `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`, exported with `git -C <semstreams> archive 8b99efe9 | tar -x -C
/tmp/probe870` (local only; nothing in either repository changes). The pin's `go.mod` says `go 1.26.3`, so its runs
used `go1.26.4 darwin/arm64`. The behaviour probes run the pin's own code against an in-process `nats-server`
v2.12.4, the pin's own dependency (`go.mod:11`), started with default options, so the server's maximum payload is its
default. The probe source and the standard-library probe are reproduced below.

## P1. The pin's own tests

```text
$ go test -count=5 -shuffle=on -p 1 -cpu 1 ./processor/graph-index-temporal/
ok   github.com/c360studio/semstreams/processor/graph-index-temporal  26.153s
$ go test -race -count=1 ./processor/graph-index-temporal/
ok   github.com/c360studio/semstreams/processor/graph-index-temporal  6.615s
$ go test -count=1 -cover ./processor/graph-index-temporal/
ok   ...  5.491s  coverage: 78.8% of statements
```

Lines this repository's test rules refuse (`grep -n -E 'time\.Sleep|\.Skip\(|Skipf|SkipNow|//go:build'`):
`integration_test.go:1`, `lifecycle_integration_test.go:1` (`//go:build integration`, allowed);
`integration_test.go:251`, `component_test.go:654`, `:935`, `predicate_contract_test.go:237` (`time.Sleep`);
`component_test.go:645`, `:721`, `:743`, `:758`, `:780`, `:924` (`t.Skip`). None is carried (design D8).

The lifecycle suite (`internal/harness/lifecycletest`) was not run against the pin: the pin's hand-written lifecycle
(`component.go:168-705`) is replaced whole by `component.Lifecycle` and `graph/follower`, and no design statement rests
on how the pin's lifecycle behaves. The port runs the suite (task 4.6).

## P2-P17. Behaviour

```text
$ go test -count=1 -run 'TestProbe' -v ./processor/graph-index-temporal/
P2 move: reply for the old hour = []
P3 delete: reply for its hour = []
P4 cell write fails at entity 10812: cell holds 1048513 bytes, 5659467849 bytes written so far; err=Component.updateTemporalIndex: write temporal data failed: nats: maximum payload exceeded
P4 after a failed write: Healthy=false Status="running" LastError="errors occurred during processing"
P4 reply holds the failed entity: false; reply is a bare array: true
P5 limit 2 of 8: [{"id":"acme.ops.robotics.gcs.drone.008","type":"entity"},{"id":"acme.ops.robotics.gcs.drone.003","type":"entity"}]
P6 minute: keys=[2026.12.08.10.30] reply=[{"id":"acme.ops.robotics.gcs.drone.001","type":"entity"}]
P6 hour: keys=[2026.12.08.10] reply=[{"id":"acme.ops.robotics.gcs.drone.001","type":"entity"}]
P6 day: keys=[2026.12.08] reply=[]
P6 parseTimeBucketKey(day key) err = unexpected EOF
P6 parseTimeBucketKey(minute key) = 2026-12-08 10:00:00 +0000 UTC <nil>
P8 parseTripleTime("2026-12-08T10:00:00+02:00") = 2026-12-08T10:00:00+02:00 ok=true
P8 parseTripleTime("2026-12-08T10:00:00.123456789Z") = 2026-12-08T10:00:00.123456789Z ok=true
P8 parseTripleTime("2026-12-08") = 0001-01-01T00:00:00Z ok=false
P8 parseTripleTime("2026-12-08 10:00:00") = 0001-01-01T00:00:00Z ok=false
P8 parseTripleTime("10000-01-01T00:00:00Z") = 0001-01-01T00:00:00Z ok=false
P8 parseTripleTime("yesterday") = 0001-01-01T00:00:00Z ok=false
P8 parseTripleTime(NaN) = 1970-01-01T00:00:00Z ok=true
P8 parseTripleTime(+Inf) = 292277026596-12-04T15:30:07Z ok=true
P8 parseTripleTime(-Inf) = 292277026596-12-04T15:30:08Z ok=true
P8 parseTripleTime(1e+19) = 292277026596-12-04T15:30:07Z ok=true
P8 parseTripleTime(-1e+19) = 292277026596-12-04T15:30:08Z ok=true
P8 parseTripleTime(1.7000000009e+09) = 2023-11-14T22:13:20Z ok=true
P8 parseTripleTime(-1) = 1969-12-31T23:59:59Z ok=true
P8 parseTripleTime(true) = 0001-01-01T00:00:00Z ok=false
P8 parseTripleTime(<nil>) = 0001-01-01T00:00:00Z ok=false
P8 parseTripleTime(map[string]interface {}{"t":1}) = 0001-01-01T00:00:00Z ok=false
P8 year 33658: bucket="33658.09.27.01" stored timestamp="33658-09-27T01:46:40Z"
P8 stored timestamp parses back: false
P12 unparseable observation: 2026-12-08T10:05:00Z write_fallback true
P12 no observation, zero UpdatedAt: 0001-01-01 00:00:00 +0000 UTC  false
P13 two observations: 2026-12-08T11:00:00Z observed true
P8 NaN observation indexes at: 1970-01-01T00:00:00Z bucket 1970.01.01.00
P9 sub-second: query from 10:00:00.5 = []
P11 end bound inclusive: [{"id":"acme.ops.robotics.gcs.drone.002","type":"entity"}]
P11 start bound inclusive: [{"id":"acme.ops.robotics.gcs.drone.002","type":"entity"}]
P11 last minute of a day, range over midnight: [{"id":"acme.ops.robotics.gcs.drone.003","type":"entity"}]
P10 unknown key: [{"id":"acme.ops.robotics.gcs.drone.001","type":"entity"}]
P10 start after end: []
P10 limit 1e6: [{"id":"acme.ops.robotics.gcs.drone.001","type":"entity"}]
P10 negative limit: [{"id":"acme.ops.robotics.gcs.drone.001","type":"entity"}]
P10 start_time spelling: err=Component.handleQueryRangeNATS: invalid startTime format failed: parsing time "" as "2006-01-02T15:04:05Z07:00": cannot parse "" as "2006"
P10 prefixes for years 1 to 9999: 119988
P10 range of 1 years: 12 prefixes, 1ms, reply [{"id":"acme.ops.robotics.gcs.drone.001"
P10 range of 10 years: 120 prefixes, 14ms, reply [{"id":"acme.ops.robotics.gcs.drone.001"
P10 range of 100 years: 1200 prefixes, 151ms, reply [{"id":"acme.ops.robotics.gcs.drone.001"
P15 reset latch: Healthy=false Status="reset_required" LastError="graph_state_reset_required: unreadable_entity_state"
P15 query under the latch: classified=true err=graph_state_reset_required: unreadable_entity_state
P15 a valid write after the latch: Status still reset_required
P17 unknown config key: <nil>
P17 default outputs: 1 temporal_index workers 4 batch 100 <nil>
ok      github.com/c360studio/semstreams/processor/graph-index-temporal    68.166s
```

- **P2, P3.** A moved entity leaves its old hour and a deleted one leaves the index: the reverse map works when its
  writes succeed (`component.go:842-866`, `:1068-1080`).
- **P4.** Every entity whose time falls in one hour shares one stored value, rewritten whole on each update
  (`component.go:994-1064`). At the server's default maximum payload the hour's write fails at entity 10,812, after
  5.66 GB written to reach it (each write rewrites the whole hour). graph-ingest stamps `UpdatedAt` on every write
  (`processor/graph-ingest/entity_writes.go:269`, `:417`, `:499` here), so a bulk load within one hour reaches this.
  The failed entity is absent from every answer; the reply is a bare array that says nothing; one failure leaves
  `Healthy` false until restart (`component.go:376`), with `Status` still `running`.
- **P5.** A limit cut keeps the first entities in the hour's write order, not by ID or time, and nothing marks it
  (`query.go:94-148`).
- **P6.** With `time_resolution` `day` nothing is ever answered: the day prefix `YYYY.MM.DD.>` lists no day key, and
  `parseTimeBucketKey` refuses a day key (`query.go:154-161`). `minute` works: the key parses as its hour.
- **P8.** An observation is read as RFC 3339 (any offset, fractional seconds) or as a number of Unix seconds with its
  fraction dropped. NaN indexes at 1970-01-01; plus or minus infinity and 1e19 at year 292277026596, whose stored
  timestamp does not parse back, so such an entity is never answered (`component.go:956-974`). Date-only strings,
  `true`, `null` and objects are refused. The `time.Time`, `int64` and `int` cases are unreachable: a stored entity
  decodes through `encoding/json`, which gives `float64` for every number (standard-library probe below).
- **P9.** Times are stored to the second (`component.go:1031`): an entity observed at 10:00:00.700 is not answered for
  a range starting 10:00:00.5.
- **P10.** The request is decoded loosely (`query.go:48-55`): an unknown key, `start_time` spelled the way
  `graph.TemporalRangeRequest` spells it (refused as an empty `startTime`), a start after the end (answered `[]`), a
  limit of 1,000,000 and a negative limit (read as 100) all pass. A range of 100 years lists 1,200 key prefixes in 151
  ms; years 1 to 9999 would list 119,988.
- **P11.** Both ends of a range are inclusive; a range across midnight finds an entity in the last minute of the day.
- **P12, P13.** An observation that does not parse falls back to `UpdatedAt` silently (only the metric label says
  `write_fallback`); with no observation and a zero `UpdatedAt` the entity is not indexed; of two observations the
  later wins.
- **P15.** One undecodable value during the replay latches `reset_required` for the life of the process: `Health`
  says `Status` `reset_required` (the free-text status #110 item 3 names), every query is refused fatal, and a valid
  write does not clear it (`component.go:363-369`, `:757-776`, `:895-898`).
- **P17.** An unknown configuration key passes (`component.go:235`); the default configuration declares one output,
  `TEMPORAL_INDEX`, and never `TEMPORAL_INDEX_REVERSE`, which it also writes (`component.go:148-152`, `:556`).

## P18. A usable observation beside an unusable one

Run by the design reviewer and rerun by the developer on the same pin export, a test file of its own beside the
package:

```go
func TestRVMixedObservation(t *testing.T) {
    upd := time.Date(2026, 12, 8, 10, 5, 0, 0, time.UTC)
    ts, src, ok := resolveIndexTimestamp(graph.EntityState{UpdatedAt: upd, Triples: []message.Triple{
        {Predicate: predicateObservationRecorded, Object: "2026-12-08T09:00:00Z"},
        {Predicate: predicateObservationRecorded, Object: "yesterday"}}})
    fmt.Println("RV mixed usable+unusable:", ts.Format(time.RFC3339), src, ok)
}
```

```text
$ go test -count=1 -run TestRVMixedObservation -v ./processor/graph-index-temporal/
RV mixed usable+unusable: 2026-12-08T09:00:00Z observed true
ok   github.com/c360studio/semstreams/processor/graph-index-temporal  0.402s
```

- **P18.** Of a usable and an unusable observation, the usable one is used and the unusable one ignored, with no
  fallback to `UpdatedAt` (`component.go:937-952`).

## Standard library at this repository's Go version

`time.Time` decoding from JSON, as `graph.DecodeQueryRequest` decodes `TemporalRangeRequest` (`go1.26.11
darwin/arm64`, the version `go.mod` pins; identical output at `go1.26.4`):

```text
time.Time from "2026-12-08T10:00:00Z": 2026-12-08T10:00:00Z err=<nil>
time.Time from "2026-12-08T10:00:00.5+02:00": 2026-12-08T10:00:00.5+02:00 err=<nil>
time.Time from "2026-12-08": 0001-01-01T00:00:00Z err=parsing time "2026-12-08" as "2006-01-02T15:04:05Z07:00": cannot parse "" as "T"
time.Time from "2026-12-08 10:00:00Z": 0001-01-01T00:00:00Z err=parsing time "2026-12-08 10:00:00Z" as "2006-01-02T15:04:05Z07:00": cannot parse " 10:00:00Z" as "T"
time.Time from "10000-01-01T00:00:00Z": 0001-01-01T00:00:00Z err=parsing time "10000-01-01T00:00:00Z" as "2006-01-02T15:04:05Z07:00": cannot parse "0-01-01T00:00:00Z" as "-"
time.Time from "0000-01-01T00:00:00Z": 0000-01-01T00:00:00Z err=<nil>
time.Time from "2026-12-08T10:00:00z": 0001-01-01T00:00:00Z err=parsing time "2026-12-08T10:00:00z" as "2006-01-02T15:04:05Z07:00": cannot parse "z" as "Z07:00"
time.Time from "2026-12-08T24:00:00Z": 0001-01-01T00:00:00Z err=parsing time "2026-12-08T24:00:00Z": hour out of range
time.Time from null: 0001-01-01T00:00:00Z err=<nil>
time.Time from "": 0001-01-01T00:00:00Z err=parsing time "" as "2006-01-02T15:04:05Z07:00": cannot parse "" as "2006"
time.Time from 1733650000: 0001-01-01T00:00:00Z err=Time.UnmarshalJSON: input is not a JSON string
marshal year 10000:  err=json: error calling MarshalJSON for type time.Time: Time.MarshalJSON: year outside of range [0,9999]
a JSON number in an any decodes as float64
```

Read: a JSON `null` or an absent key decodes to the zero time with no error; a five-digit year is refused; a time
outside years 0 to 9999 cannot be written to JSON at all, so a reply holding one would fail to encode.

## Probe source

`processor/graph-index-temporal/probe870_test.go` in the scratch copy:

```go
package graphindextemporal

import (
    "context"
    "encoding/json"
    "fmt"
    "io"
    "log/slog"
    "math"
    "strings"
    "testing"
    "time"

    "github.com/c360studio/semstreams/graph"
    "github.com/c360studio/semstreams/message"
    "github.com/c360studio/semstreams/pkg/errs"
    natsserver "github.com/nats-io/nats-server/v2/server"
    "github.com/nats-io/nats.go"
    "github.com/nats-io/nats.go/jetstream"
)

// probeEntry is a delivered ENTITY_STATES entry.
type probeEntry struct {
    key   string
    value []byte
    rev   uint64
    op    jetstream.KeyValueOp
}

func (e probeEntry) Bucket() string                  { return "ENTITY_STATES" }
func (e probeEntry) Key() string                     { return e.key }
func (e probeEntry) Value() []byte                   { return e.value }
func (e probeEntry) Revision() uint64                { return e.rev }
func (e probeEntry) Created() time.Time              { return time.Now() }
func (e probeEntry) Delta() uint64                   { return 0 }
func (e probeEntry) Operation() jetstream.KeyValueOp { return e.op }

// probeComponent builds the pin component over real TEMPORAL_INDEX and
// TEMPORAL_INDEX_REVERSE buckets on an in-process nats-server (the pin's own
// v2.12.4, default options, so max_payload is the server default).
func probeComponent(t *testing.T, resolution string) (*Component, jetstream.KeyValue) {
    t.Helper()
    srv, err := natsserver.NewServer(&natsserver.Options{Port: -1, NoLog: true, NoSigs: true, JetStream: true, StoreDir: t.TempDir()})
    if err != nil {
        t.Fatal(err)
    }
    srv.Start()
    t.Cleanup(func() { srv.Shutdown(); srv.WaitForShutdown() })
    nc, err := nats.Connect("", nats.InProcessServer(srv))
    if err != nil {
        t.Fatal(err)
    }
    t.Cleanup(nc.Close)
    js, err := jetstream.New(nc)
    if err != nil {
        t.Fatal(err)
    }
    ctx := context.Background()
    fwd, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: graph.BucketTemporalIndex})
    if err != nil {
        t.Fatal(err)
    }
    rev, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: graph.BucketTemporalIndexReverse})
    if err != nil {
        t.Fatal(err)
    }
    cfg := DefaultConfig()
    cfg.TimeResolution = resolution
    c := &Component{config: cfg, temporalBucket: fwd, reverseBucket: rev,
        logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
    return c, fwd
}

func stateJSON(t *testing.T, id string, updated time.Time, observed ...any) []byte {
    t.Helper()
    s := graph.EntityState{ID: id, UpdatedAt: updated}
    for _, o := range observed {
        s.Triples = append(s.Triples, message.Triple{Subject: id, Predicate: predicateObservationRecorded, Object: o})
    }
    b, err := json.Marshal(s)
    if err != nil {
        t.Fatal(err)
    }
    return b
}

func index(t *testing.T, c *Component, id string, updated time.Time, observed ...any) {
    t.Helper()
    c.processEntityUpdate(context.Background(), probeEntry{key: id, value: stateJSON(t, id, updated, observed...), rev: 1, op: jetstream.KeyValuePut})
}

func rangeQuery(c *Component, req string) string {
    out, err := c.handleQueryRangeNATS(context.Background(), []byte(req))
    if err != nil {
        return "err=" + err.Error()
    }
    return string(out)
}

func id(n int) string { return fmt.Sprintf("acme.ops.robotics.gcs.drone.%03d", n) }

const hourReq = `{"startTime":"2026-12-08T10:00:00Z","endTime":"2026-12-08T10:59:59Z"}`

func TestProbeMoveAndDelete(t *testing.T) {
    c, _ := probeComponent(t, "hour")
    at10 := time.Date(2026, 12, 8, 10, 15, 0, 0, time.UTC)
    index(t, c, id(1), at10)
    index(t, c, id(1), at10.Add(3*time.Hour))
    fmt.Println("P2 move: reply for the old hour =", rangeQuery(c, hourReq))
    index(t, c, id(2), at10)
    c.handleEntityDelete(context.Background(), id(2))
    fmt.Println("P3 delete: reply for its hour =", rangeQuery(c, hourReq))
}

func TestProbeCellGrowth(t *testing.T) {
    c, fwd := probeComponent(t, "hour")
    at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
    var written int
    for n := 1; n <= 20000; n++ {
        ts := at.Add(time.Duration(n) * time.Millisecond)
        err := c.updateTemporalIndex(context.Background(), c.calculateTimeBucket(ts), id(n), ts)
        if err != nil {
            e, _ := fwd.Get(context.Background(), "2026.12.08.10")
            fmt.Printf("P4 cell write fails at entity %d: cell holds %d bytes, %d bytes written so far; err=%v\n", n, len(e.Value()), written, err)
            // The same failure through the update path: counted, logged, entity absent, Health lowered for good.
            c.running = true
            index(t, c, id(n), ts)
            h := c.Health()
            fmt.Printf("P4 after a failed write: Healthy=%v Status=%q LastError=%q\n", h.Healthy, h.Status, h.LastError)
            out := rangeQuery(c, `{"startTime":"2026-12-08T10:00:00Z","endTime":"2026-12-08T10:59:59Z","limit":100000}`)
            fmt.Printf("P4 reply holds the failed entity: %v; reply is a bare array: %v\n", strings.Contains(out, id(n)+`"`), strings.HasPrefix(out, "["))
            return
        }
        e, _ := fwd.Get(context.Background(), "2026.12.08.10")
        written += len(e.Value())
    }
    fmt.Println("P4 no failure up to 20000 entities")
}

func TestProbeLimitAndShape(t *testing.T) {
    c, _ := probeComponent(t, "hour")
    at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
    for _, n := range []int{8, 3, 6, 1, 7, 2, 5, 4} {
        index(t, c, id(n), at.Add(time.Duration(n)*time.Minute))
    }
    fmt.Println("P5 limit 2 of 8:", rangeQuery(c, `{"startTime":"2026-12-08T10:00:00Z","endTime":"2026-12-08T10:59:59Z","limit":2}`))
}

func TestProbeResolutions(t *testing.T) {
    for _, res := range []string{"minute", "hour", "day"} {
        c, fwd := probeComponent(t, res)
        index(t, c, id(1), time.Date(2026, 12, 8, 10, 30, 0, 0, time.UTC))
        keys, _ := fwd.Keys(context.Background())
        fmt.Printf("P6 %s: keys=%v reply=%s\n", res, keys, rangeQuery(c, `{"startTime":"2026-12-08T00:00:00Z","endTime":"2026-12-08T23:59:59Z"}`))
    }
    _, err := parseTimeBucketKey("2026.12.08")
    fmt.Println("P6 parseTimeBucketKey(day key) err =", err)
    k, err := parseTimeBucketKey("2026.12.08.10.30")
    fmt.Println("P6 parseTimeBucketKey(minute key) =", k, err)
}

func TestProbeTimestampParsing(t *testing.T) {
    for _, obj := range []any{
        "2026-12-08T10:00:00+02:00", "2026-12-08T10:00:00.123456789Z", "2026-12-08", "2026-12-08 10:00:00",
        "10000-01-01T00:00:00Z", "yesterday", math.NaN(), math.Inf(1), math.Inf(-1), 1e19, -1e19, 1.7e9 + 0.9, float64(-1),
        true, nil, map[string]any{"t": 1},
    } {
        ts, ok := parseTripleTime(obj)
        fmt.Printf("P8 parseTripleTime(%#v) = %s ok=%v\n", obj, ts.Format(time.RFC3339Nano), ok)
    }
    big := time.Unix(1e12, 0).UTC()
    c, _ := probeComponent(t, "hour")
    fmt.Printf("P8 year 33658: bucket=%q stored timestamp=%q\n", c.calculateTimeBucket(big), big.Format(time.RFC3339))
    _, perr := time.Parse(time.RFC3339, big.Format(time.RFC3339))
    fmt.Println("P8 stored timestamp parses back:", perr == nil)
    // An observation that does not parse falls back to UpdatedAt with no signal but the metric label.
    upd := time.Date(2026, 12, 8, 10, 5, 0, 0, time.UTC)
    ts, src, ok := resolveIndexTimestamp(graph.EntityState{UpdatedAt: upd, Triples: []message.Triple{{Predicate: predicateObservationRecorded, Object: "yesterday"}}})
    fmt.Println("P12 unparseable observation:", ts.Format(time.RFC3339), src, ok)
    ts, src, ok = resolveIndexTimestamp(graph.EntityState{})
    fmt.Println("P12 no observation, zero UpdatedAt:", ts, src, ok)
    ts, src, ok = resolveIndexTimestamp(graph.EntityState{Triples: []message.Triple{
        {Predicate: predicateObservationRecorded, Object: "2026-12-08T09:00:00Z"},
        {Predicate: predicateObservationRecorded, Object: "2026-12-08T11:00:00Z"}}})
    fmt.Println("P13 two observations:", ts.Format(time.RFC3339), src, ok)
    ts, _, _ = resolveIndexTimestamp(graph.EntityState{Triples: []message.Triple{{Predicate: predicateObservationRecorded, Object: math.NaN()}}})
    fmt.Println("P8 NaN observation indexes at:", ts.Format(time.RFC3339), "bucket", c.calculateTimeBucket(ts))
}

func TestProbeSubSecondAndBounds(t *testing.T) {
    c, _ := probeComponent(t, "hour")
    index(t, c, id(1), time.Time{}, "2026-12-08T10:00:00.700Z")
    fmt.Println("P9 sub-second: query from 10:00:00.5 =", rangeQuery(c, `{"startTime":"2026-12-08T10:00:00.5Z","endTime":"2026-12-08T10:00:01Z"}`))
    index(t, c, id(2), time.Time{}, "2026-12-08T10:30:00Z")
    fmt.Println("P11 end bound inclusive:", rangeQuery(c, `{"startTime":"2026-12-08T10:20:00Z","endTime":"2026-12-08T10:30:00Z"}`))
    fmt.Println("P11 start bound inclusive:", rangeQuery(c, `{"startTime":"2026-12-08T10:30:00Z","endTime":"2026-12-08T10:40:00Z"}`))
    // An event in a bucket that starts before the range is found through the
    // bucket's own hour: an hour bucket is listed by its day prefix.
    index(t, c, id(3), time.Time{}, "2026-12-08T23:59:30Z")
    fmt.Println("P11 last minute of a day, range over midnight:", rangeQuery(c, `{"startTime":"2026-12-08T23:59:00Z","endTime":"2026-12-09T00:01:00Z"}`))
}

func TestProbeRequests(t *testing.T) {
    c, _ := probeComponent(t, "hour")
    index(t, c, id(1), time.Date(2026, 12, 8, 10, 15, 0, 0, time.UTC))
    fmt.Println("P10 unknown key:", rangeQuery(c, `{"startTime":"2026-12-08T10:00:00Z","endTime":"2026-12-08T10:59:59Z","bogus":1}`))
    fmt.Println("P10 start after end:", rangeQuery(c, `{"startTime":"2026-12-08T11:00:00Z","endTime":"2026-12-08T10:00:00Z"}`))
    fmt.Println("P10 limit 1e6:", rangeQuery(c, `{"startTime":"2026-12-08T10:00:00Z","endTime":"2026-12-08T10:59:59Z","limit":1000000}`))
    fmt.Println("P10 negative limit:", rangeQuery(c, `{"startTime":"2026-12-08T10:00:00Z","endTime":"2026-12-08T10:59:59Z","limit":-5}`))
    fmt.Println("P10 start_time spelling:", rangeQuery(c, `{"start_time":"2026-12-08T10:00:00Z","end_time":"2026-12-08T10:59:59Z"}`))
    wide := generateTemporalPrefixes(time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC))
    fmt.Println("P10 prefixes for years 1 to 9999:", len(wide))
    for _, years := range []int{1, 10, 100} {
        start := time.Now()
        out := rangeQuery(c, fmt.Sprintf(`{"startTime":"%d-01-01T00:00:00Z","endTime":"2026-12-31T23:59:59Z"}`, 2027-years))
        fmt.Printf("P10 range of %d years: %d prefixes, %s, reply %.40s\n", years,
            len(generateTemporalPrefixes(time.Date(2027-years, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))),
            time.Since(start).Round(time.Millisecond), out)
    }
}

func TestProbeResetLatchAndConfig(t *testing.T) {
    c, _ := probeComponent(t, "hour")
    c.running = true
    c.latchGraphStateReset(graph.GraphStateReasonUnreadableEntity)
    h := c.Health()
    fmt.Printf("P15 reset latch: Healthy=%v Status=%q LastError=%q\n", h.Healthy, h.Status, h.LastError)
    _, err := c.handleQueryRangeNATS(context.Background(), []byte(hourReq))
    var ce *errs.ClassifiedError
    fmt.Printf("P15 query under the latch: classified=%v err=%v\n", errorsAs(err, &ce), err)
    c.processEntityUpdate(context.Background(), probeEntry{key: id(9), value: stateJSON(t, id(9), time.Now()), rev: 2, op: jetstream.KeyValuePut})
    fmt.Println("P15 a valid write after the latch: Status still", c.Health().Status)
    _, _, _, err = resolveConfig(json.RawMessage(`{"bogus":1,"workers":0}`))
    fmt.Println("P17 unknown config key:", err)
    cfg, _, outs, err := resolveConfig(nil)
    fmt.Println("P17 default outputs:", len(outs), outs[0].Name, "workers", cfg.Workers, "batch", cfg.BatchSize, err)
}

func errorsAs(err error, target **errs.ClassifiedError) bool {
    for e := err; e != nil; {
        if ce, ok := e.(*errs.ClassifiedError); ok {
            *target = ce
            return true
        }
        u, ok := e.(interface{ Unwrap() error })
        if !ok {
            return false
        }
        e = u.Unwrap()
    }
    return false
}
```

The standard-library probe, `main_test.go` in its own module (`module probe`, `go 1.26.11`):

```go
package probe

import (
    "encoding/json"
    "fmt"
    "testing"
    "time"
)

func TestTimeJSON(t *testing.T) {
    for _, s := range []string{`"2026-12-08T10:00:00Z"`, `"2026-12-08T10:00:00.5+02:00"`, `"2026-12-08"`, `"2026-12-08 10:00:00Z"`,
        `"10000-01-01T00:00:00Z"`, `"0000-01-01T00:00:00Z"`, `"2026-12-08T10:00:00z"`, `"2026-12-08T24:00:00Z"`, `null`, `""`, `1733650000`} {
        var v struct {
            T time.Time `json:"t"`
        }
        err := json.Unmarshal([]byte(`{"t":`+s+`}`), &v)
        fmt.Printf("time.Time from %s: %s err=%v\n", s, v.T.Format(time.RFC3339Nano), err)
    }
    b, err := json.Marshal(time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC))
    fmt.Printf("marshal year 10000: %s err=%v\n", b, err)
    var o struct{ O any }
    _ = json.Unmarshal([]byte(`{"O":1733650000}`), &o)
    fmt.Printf("a JSON number in an any decodes as %T\n", o.O)
}
```
