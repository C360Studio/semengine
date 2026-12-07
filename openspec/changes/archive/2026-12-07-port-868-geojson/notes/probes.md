# Pin probes for port-868-geojson

Scratch module: `/tmp/probe868` (local only), holding the seven production and five test files of
`graph/geo/geojson` at pin `8b99efe9`, with `go.mod` naming `go 1.26` as this repository does. Commands:
`go vet ./geojson`, `go test -count=1 -race ./geojson`, `go test -count=1 -cover ./geojson`, and
`go test -count=1 -run Probe -v ./geojson` for the file below (go1.26.11 darwin/arm64).

```go
package geojson

import (
    "encoding/json"
    "strings"
    "testing"
    "time"
)

func TestProbeEmptyRoundTrip(t *testing.T) {
    for _, g := range []Geometry{Polygon{}, Polygon{Coordinates: [][]Position{}}, Point{}, GeometryCollection{}, GeometryCollection{Geometries: []Geometry{}}, MultiPolygon{Coordinates: [][][]Position{}}} {
        b, err := json.Marshal(g)
        _, uerr := UnmarshalGeometry(b)
        t.Logf("%T %s marshalErr=%v unmarshalErr=%v", g, b, err, uerr)
    }
    fb, _ := json.Marshal(FeatureCollection{})
    t.Logf("empty FC: %s", fb)
    _, err := UnmarshalFeatureCollection(fb)
    t.Logf("empty FC unmarshal err=%v", err)
}

func TestProbeDeepNesting(t *testing.T) {
    for _, depth := range []int{100, 1000, 4000, 9000} {
        var sb strings.Builder
        for range depth {
            sb.WriteString(`{"type":"GeometryCollection","geometries":[`)
        }
        sb.WriteString(`{"type":"Point","coordinates":[0,0]}`)
        for range depth {
            sb.WriteString(`]}`)
        }
        start := time.Now()
        _, err := UnmarshalGeometry([]byte(sb.String()))
        t.Logf("depth=%d bytes=%d took=%v err=%v", depth, sb.Len(), time.Since(start), err != nil)
    }
}

func TestProbeContainsNaNRing(t *testing.T) {
    p := Polygon{Coordinates: [][]Position{{NewPosition(0, 0), NewPosition(1, 0), NewPosition(1, 1), NewPosition(0, 0)}}}
    t.Logf("short ring (3 vertices) contains (0.9,0.1)? %v", p.Contains(NewPosition(0.9, 0.1)))
    t.Logf("bbox nil polygon: %v len=%d", ComputeBBox(Polygon{}), len(ComputeBBox(Polygon{})))
}
```

Output of the probe run:

```text
    probe_test.go:14: geojson.Polygon {"type":"Polygon","coordinates":null} marshalErr=<nil> unmarshalErr=<nil>
    probe_test.go:14: geojson.Polygon {"type":"Polygon","coordinates":[]} marshalErr=<nil> unmarshalErr=<nil>
    probe_test.go:14: geojson.Point {"type":"Point","coordinates":null} marshalErr=<nil> unmarshalErr=geojson: decode Point: geojson: position must have at least 2 elements (lon, lat), got 0
    probe_test.go:14: geojson.GeometryCollection {"type":"GeometryCollection"} marshalErr=<nil> unmarshalErr=<nil>
    probe_test.go:14: geojson.GeometryCollection {"type":"GeometryCollection"} marshalErr=<nil> unmarshalErr=<nil>
    probe_test.go:14: geojson.MultiPolygon {"type":"MultiPolygon","coordinates":[]} marshalErr=<nil> unmarshalErr=<nil>
    probe_test.go:17: empty FC: {"type":"FeatureCollection","features":null}
    probe_test.go:19: empty FC unmarshal err=<nil>
--- PASS: TestProbeEmptyRoundTrip (0.00s)
    probe_test.go:34: depth=100 bytes=4536 took=2.537375ms err=false
    probe_test.go:34: depth=1000 bytes=45036 took=262.829083ms err=false
    probe_test.go:34: depth=4000 bytes=180036 took=3.470864125s err=false
    probe_test.go:34: depth=9000 bytes=405036 took=576.583µs err=true
--- PASS: TestProbeDeepNesting (3.74s)
    probe_test.go:40: short ring (3 vertices) contains (0.9,0.1)? true
    probe_test.go:41: bbox nil polygon: [] len=0
--- PASS: TestProbeContainsNaNRing (0.00s)
PASS
ok      probe/geojson    3.903s
```
