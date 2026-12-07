package graphindexspatial

import (
	"context"
	"fmt"
	"math"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/c360studio/semengine/graph"
)

// oracleBox is the box rule as the spec states it, computed apart from the index: latitude in
// [south, north], and a longitude matched when a walk east from west, in whole-degree steps and
// then to the exact end, passes over it. Each step is at most one degree, so moving a step onto
// [-180, 180) by whole turns needs no modulo, and a longitude is compared as itself and one turn
// either side, so 180 and -180 are one meridian.
type oracleBox struct {
	south, north, west, east float64
}

// span is east - west, plus 360 when that is negative; refused reports a span still negative.
func (b oracleBox) span() (span float64, refused bool) {
	span = b.east - b.west
	if span < 0 {
		span += 360
	}
	return span, span < 0
}

func (b oracleBox) matches(lat, lon float64) bool {
	if lat < b.south || lat > b.north {
		return false
	}
	span, _ := b.span()
	for start := 0.0; start <= span; start++ {
		from, to := b.west+start, b.west+math.Min(start+1, span)
		for from >= 180 {
			from, to = from-360, to-360
		}
		for from < -180 {
			from, to = from+360, to+360
		}
		for _, l := range []float64{lon - 360, lon, lon + 360} {
			if l >= from && l <= to {
				return true
			}
		}
	}
	return false
}

// point is one generated entity's position.
type point struct{ lat, lon float64 }

// checkBox applies points to a new index and requires the box to be refused exactly when the
// oracle refuses it, and otherwise to answer exactly the points the oracle matches, in ID order.
func checkBox(f failer, box oracleBox, points []point) {
	f.Helper()
	x := newTestIndex(f)
	for i, p := range points {
		id := propID(i)
		mustApply(f, x, stateEntry(f, id, uint64(i+1), at(id, p.lat, p.lon)))
	}
	match, err := boundsMatch(graph.SpatialBoundsRequest{South: box.south, North: box.north, West: box.west, East: box.east})
	if _, refused := box.span(); refused {
		if err == nil {
			f.Fatalf("box %+v: accepted; want refused, its span is below zero", box)
		}
		return
	}
	if err != nil {
		f.Fatalf("box %+v: refused: %v", box, err)
	}
	found, err := x.search(context.Background(), match, maxLimit)
	if err != nil {
		f.Fatalf("search: %v", err)
	}
	var want []string
	for i, p := range points {
		if box.matches(p.lat, p.lon) {
			want = append(want, propID(i))
		}
	}
	if got := hitIDs(found.hits); !slices.Equal(got, want) {
		f.Fatalf("box %+v over %+v: answered %v; the oracle matches %v", box, points, got, want)
	}
}

func propID(i int) string { return fmt.Sprintf("c360.geo.prop.fleet.drone.%03d", i) }

// quarter draws a multiple of 0.25 in [lo, hi]: every such value and every difference of two is
// exact in float64, so an edge the generator lands on is the edge, not a rounding of it.
func quarter(t *rapid.T, lo, hi float64, label string) float64 {
	return float64(rapid.IntRange(int(lo*4), int(hi*4)).Draw(t, label)) / 4
}

// onTurn moves lon by whole turns into [-180, 180].
func onTurn(lon float64) float64 {
	for lon > 180 {
		lon -= 360
	}
	for lon < -180 {
		lon += 360
	}
	return lon
}

// TestBoundsMatchesOracle: generated boxes and points, against the oracle above. West and east
// range over two turns either side, so boxes that cross the antimeridian (east below west), boxes
// with east past 180 or west past -180, spans of 360 or more and east - west below -360, which is
// refused, are all drawn; points lie anywhere on the globe, west of west included, so the modulo
// is taken of negative differences. A point may be drawn on the box's own west or east meridian or
// its south or north edge, so each edge the rule names is reached by construction, not by chance.
// The named witnesses run first through the same check.
func TestBoundsMatchesOracle(t *testing.T) {
	witnesses := []struct {
		name   string
		box    oracleBox
		points []point
	}{
		{"across the antimeridian, east below west", oracleBox{-1, 1, 179, -179}, []point{{0, 179.5}, {0, -179.5}, {0, 178.5}, {0, -178.5}}},
		{"across the antimeridian, east past 180", oracleBox{-1, 1, 179, 181}, []point{{0, 179.5}, {0, -179.5}, {0, 178.5}}},
		{"west past -180", oracleBox{-1, 1, -190, -170}, []point{{0, 175}, {0, -175}, {0, 165}}},
		{"a whole turn", oracleBox{-90, 90, -180, 180}, []point{{0, 180}, {0, -180}, {90, 0}, {-90, 17.25}}},
		{"more than a turn", oracleBox{-10, 10, 0, 400}, []point{{0, -179.75}, {0, 180}, {11, 0}}},
		{"east - west below -360", oracleBox{-10, 10, 200, -170}, []point{{0, 0}}},
		{"east - west exactly -360", oracleBox{-10, 10, 180, -180}, []point{{0, 180}, {0, -180}, {0, 179.75}}},
		{"a point west of west", oracleBox{-10, 10, 170, 190}, []point{{0, -175}, {0, 169.75}, {0, -169.75}}},
		{"the exact edges", oracleBox{10, 20, 10, 20}, []point{{10, 10}, {20, 20}, {20.25, 15}, {15, 20.25}, {9.75, 15}, {15, 9.75}}},
		{"a meridian, no width", oracleBox{-5, 5, 33, 33}, []point{{0, 33}, {0, 33.25}}},
	}
	for _, w := range witnesses {
		t.Run(w.name, func(t *testing.T) { checkBox(t, w.box, w.points) })
	}

	t.Run("generated", func(t *testing.T) {
		rapid.Check(t, func(t *rapid.T) {
			a, b := quarter(t, -90, 90, "lat a"), quarter(t, -90, 90, "lat b")
			box := oracleBox{south: math.Min(a, b), north: math.Max(a, b),
				west: quarter(t, -540, 540, "west"), east: quarter(t, -540, 540, "east")}
			n := rapid.IntRange(1, 20).Draw(t, "points")
			points := make([]point, 0, n)
			for i := range n {
				p := point{lat: quarter(t, -90, 90, fmt.Sprintf("lat %d", i)), lon: quarter(t, -180, 180, fmt.Sprintf("lon %d", i))}
				switch rapid.IntRange(0, 5).Draw(t, fmt.Sprintf("edge %d", i)) {
				case 1:
					p.lon = onTurn(box.west)
				case 2:
					p.lon = onTurn(box.east)
				case 3:
					p.lat = box.south
				case 4:
					p.lat = box.north
				}
				points = append(points, p)
			}
			checkBox(t, box, points)
		})
	})
}
