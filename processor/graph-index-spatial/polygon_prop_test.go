package graphindexspatial

import (
	"encoding/json"
	"math"
	"testing"

	"pgregory.net/rapid"

	"github.com/c360studio/semengine/graph/geo/geojson"
)

// containmentOracle is geojson's own answer for raw: the polygon normalized, then Contains. The
// spec promises a polygon search matches exactly this; the search's bounding-box test is only a
// shortcut and must never change the answer.
func containmentOracle(f failer, raw []byte) func(lat, lon float64) bool {
	f.Helper()
	geometry, err := geojson.UnmarshalGeometry(raw)
	if err != nil {
		f.Fatalf("oracle decode: %v", err)
	}
	polygon, ok := geometry.Normalize().(geojson.Polygon)
	if !ok {
		f.Fatalf("oracle: %T is not a polygon", geometry)
	}
	return func(lat, lon float64) bool { return polygon.Contains(geojson.NewPosition(lon, lat)) }
}

// checkPolygonAgrees requires polygonMatch to answer every point exactly as the oracle does.
func checkPolygonAgrees(f failer, rings [][][2]float64, points []point) {
	f.Helper()
	raw, err := json.Marshal(map[string]any{"type": "Polygon", "coordinates": rings})
	if err != nil {
		f.Fatalf("marshal: %v", err)
	}
	match, err := polygonMatch(raw)
	if err != nil {
		f.Fatalf("polygonMatch(%s): %v", raw, err)
	}
	oracle := containmentOracle(f, raw)
	for _, p := range points {
		if got, want := match(p.lat, p.lon), oracle(p.lat, p.lon); got != want {
			f.Fatalf("polygon %s, point lat %.17g lon %.17g: matched %t; Contains after Normalize says %t",
				raw, p.lat, p.lon, got, want)
		}
	}
}

// rect is the closed ring of the box from (west, south) to (east, north), counterclockwise.
func rect(west, south, east, north float64) [][2]float64 {
	return [][2]float64{{west, south}, {east, south}, {east, north}, {west, north}, {west, south}}
}

// nudge moves v by steps representable values (negative steps move down).
func nudge(v float64, steps int) float64 {
	for ; steps > 0; steps-- {
		v = math.Nextafter(v, math.Inf(1))
	}
	for ; steps < 0; steps++ {
		v = math.Nextafter(v, math.Inf(-1))
	}
	return v
}

// nearOffsets are the distances a generated point is moved off an edge or vertex: the values next
// to it, then distances around geojson's boundary tolerance and well past it, either side.
var nearOffsets = []float64{0, 1e-13, 1e-12, 2e-12, 1e-11, 1e-10, 1e-9, 2e-9, 1e-6}

// TestPolygonPrefilterKeepsContainment: the polygon search answers exactly what geojson's
// Contains answers after Normalize, for points on and next to every edge and vertex of the outer
// ring and of a hole. The named witnesses, the representable values either side of each edge of
// the closed unit square among them, run first through the same check. The generator draws boxes
// and holes on a quarter-degree grid, so edges are exact, and points from an edge or vertex by a
// count of representable steps or by one of nearOffsets, either side, so each boundary band is
// reached by construction.
func TestPolygonPrefilterKeepsContainment(t *testing.T) {
	unit := [][][2]float64{rect(0, 0, 1, 1)}
	var unitPoints []point
	for _, steps := range []int{-2, -1, 0, 1, 2} {
		unitPoints = append(unitPoints,
			point{0.5, nudge(1, steps)}, point{0.5, nudge(0, steps)},
			point{nudge(1, steps), 0.5}, point{nudge(0, steps), 0.5},
			point{nudge(1, steps), nudge(1, steps)}, point{nudge(0, steps), nudge(0, steps)})
	}
	witnesses := []struct {
		name   string
		rings  [][][2]float64
		points []point
	}{
		{"the unit square, values either side of each edge and vertex", unit, unitPoints},
		{"a hole's edges", [][][2]float64{rect(0, 0, 10, 10), rect(4, 4, 6, 6)},
			[]point{{5, 4}, {5, nudge(4, -1)}, {5, nudge(6, 1)}, {nudge(4, -1), 5}, {5, 5}, {2, 2}}},
		{"a triangle's slanted edge", [][][2]float64{{{0, 0}, {10, 0}, {0, 10}, {0, 0}}},
			[]point{{5, 5}, {nudge(5, 1), 5}, {5, nudge(5, 1)}, {5 + 1e-12, 5}, {5 + 1e-9, 5}}},
		{"near the antimeridian and the pole", [][][2]float64{rect(179, 89, 180, 90)},
			[]point{{89.5, nudge(180, -1)}, {nudge(90, -1), 179.5}, {89.5, 180}, {90, 180}}},
	}
	for _, w := range witnesses {
		t.Run(w.name, func(t *testing.T) { checkPolygonAgrees(t, w.rings, w.points) })
	}

	t.Run("generated", func(t *testing.T) {
		rapid.Check(t, func(t *rapid.T) {
			west := quarter(t, -180, 170, "west")
			south := quarter(t, -90, 80, "south")
			east := west + quarter(t, 0.25, 10, "width")
			north := south + quarter(t, 0.25, 10, "height")
			rings := [][][2]float64{rect(west, south, east, north)}
			if rapid.Bool().Draw(t, "hole") && east-west >= 1 && north-south >= 1 {
				rings = append(rings, rect(west+0.25, south+0.25, east-0.25, north-0.25))
			}
			var points []point
			for range rapid.IntRange(1, 8).Draw(t, "points") {
				ring := rings[rapid.IntRange(0, len(rings)-1).Draw(t, "ring")]
				corner := ring[rapid.IntRange(0, 3).Draw(t, "corner")]
				next := ring[rapid.IntRange(0, 3).Draw(t, "corner")+1]
				// A point on the segment from corner to next, at a quarter-step fraction.
				frac := float64(rapid.IntRange(0, 4).Draw(t, "fraction")) / 4
				lon := corner[0] + frac*(next[0]-corner[0])
				lat := corner[1] + frac*(next[1]-corner[1])
				move := func(v float64, label string) float64 {
					if rapid.Bool().Draw(t, label+" by steps") {
						return nudge(v, rapid.IntRange(-3, 3).Draw(t, label+" steps"))
					}
					d := rapid.SampledFrom(nearOffsets).Draw(t, label+" offset")
					if rapid.Bool().Draw(t, label+" down") {
						d = -d
					}
					return v + d
				}
				points = append(points, point{move(lat, "lat"), move(lon, "lon")})
			}
			checkPolygonAgrees(t, rings, points)
		})
	})
}
