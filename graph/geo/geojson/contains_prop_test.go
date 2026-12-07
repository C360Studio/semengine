package geojson

import (
	"testing"

	"pgregory.net/rapid"
)

// Requirement: geojson/"Polygon.Contains tests a point against the outer ring and its holes".
//
// The law, checked against an oracle the test owns: for an axis-aligned
// rectangle, optionally with a smaller rectangular hole strictly inside it,
// Contains is true exactly when the point lies in the closed rectangle and
// not in the closed hole. Coordinates are small integers, so a generated point
// lands on an edge or a corner often, and the arithmetic is exact. Each ring
// is written in either direction and from any starting corner, since RFC 7946
// lets producers relax the winding rule.
//
// The boundaries the spec names (an outer corner and edge count as inside, a
// hole corner and edge as outside) are named witnesses run through the same
// check before the generated run, so none depends on a random draw. Every
// check runs on every case: none sits behind a guard.

type rect struct{ x0, y0, x1, y1 int }

func (r rect) holds(x, y int) bool { return r.x0 <= x && x <= r.x1 && r.y0 <= y && y <= r.y1 }

// ring writes r as a closed ring starting at corner start, clockwise or not.
func (r rect) ring(start int, clockwise bool) []Position {
	corners := []Position{
		NewPosition(float64(r.x0), float64(r.y0)),
		NewPosition(float64(r.x1), float64(r.y0)),
		NewPosition(float64(r.x1), float64(r.y1)),
		NewPosition(float64(r.x0), float64(r.y1)),
	}
	out := make([]Position, 0, 5)
	for i := range 4 {
		k := (start + i) % 4
		if clockwise {
			k = (start - i + 4) % 4
		}
		out = append(out, corners[k])
	}
	return append(out, out[0])
}

type containsCase struct {
	outer, hole rect
	withHole    bool
	start       int
	clockwise   bool
	x, y        int
}

func checkContains(t interface {
	Helper()
	Fatalf(string, ...any)
}, c containsCase) {
	t.Helper()
	poly := Polygon{Coordinates: [][]Position{c.outer.ring(c.start, c.clockwise)}}
	want := c.outer.holds(c.x, c.y)
	if c.withHole {
		poly.Coordinates = append(poly.Coordinates, c.hole.ring(c.start, !c.clockwise))
		want = want && !c.hole.holds(c.x, c.y)
	}
	if got := poly.Contains(NewPosition(float64(c.x), float64(c.y))); got != want {
		t.Fatalf("Contains(%d, %d) = %v, want %v for %+v", c.x, c.y, got, want, c)
	}
}

func TestPolygonContainsMatchesRectangle(t *testing.T) {
	outer, hole := rect{0, 0, 10, 10}, rect{3, 3, 7, 7}
	witnesses := []containsCase{
		{outer: outer, x: 0, y: 0},                                       // outer corner: inside
		{outer: outer, x: 10, y: 5, clockwise: true},                     // outer edge: inside
		{outer: outer, x: 11, y: 5},                                      // just outside
		{outer: outer, hole: hole, withHole: true, x: 5, y: 5},           // in the hole: outside
		{outer: outer, hole: hole, withHole: true, x: 3, y: 3},           // hole corner: outside
		{outer: outer, hole: hole, withHole: true, x: 7, y: 5},           // hole edge: outside
		{outer: outer, hole: hole, withHole: true, x: 2, y: 5},           // between ring and hole: inside
		{outer: outer, hole: hole, withHole: true, x: 0, y: 3, start: 2}, // outer edge level with the hole's corner
	}
	for _, w := range witnesses {
		checkContains(t, w)
	}

	rapid.Check(t, func(t *rapid.T) {
		x0 := rapid.IntRange(-20, 15).Draw(t, "x0")
		y0 := rapid.IntRange(-20, 15).Draw(t, "y0")
		c := containsCase{
			outer:     rect{x0, y0, x0 + rapid.IntRange(1, 10).Draw(t, "w"), y0 + rapid.IntRange(1, 10).Draw(t, "h")},
			start:     rapid.IntRange(0, 3).Draw(t, "start"),
			clockwise: rapid.Bool().Draw(t, "clockwise"),
		}
		// A hole needs a unit of room on every side of it.
		if c.outer.x1-c.outer.x0 >= 3 && c.outer.y1-c.outer.y0 >= 3 && rapid.Bool().Draw(t, "withHole") {
			hx0 := rapid.IntRange(c.outer.x0+1, c.outer.x1-2).Draw(t, "hx0")
			hy0 := rapid.IntRange(c.outer.y0+1, c.outer.y1-2).Draw(t, "hy0")
			c.hole = rect{hx0, hy0, rapid.IntRange(hx0+1, c.outer.x1-1).Draw(t, "hx1"),
				rapid.IntRange(hy0+1, c.outer.y1-1).Draw(t, "hy1")}
			c.withHole = true
		}
		c.x = rapid.IntRange(c.outer.x0-2, c.outer.x1+2).Draw(t, "x")
		c.y = rapid.IntRange(c.outer.y0-2, c.outer.y1+2).Draw(t, "y")
		checkContains(t, c)
	})
}
