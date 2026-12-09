package graphindexspatial

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// requireInvalid fails unless err is class invalid, code invalid_request, and its text holds want.
func requireInvalid(t *testing.T, what string, err error, want string) {
	t.Helper()
	var refused *errs.ClassifiedError
	if !errors.As(err, &refused) || refused.Class != errs.ErrorInvalid || refused.Code != graph.ErrorCodeInvalidRequest {
		t.Fatalf("%s: %v; want class invalid, code %s", what, err, graph.ErrorCodeInvalidRequest)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("%s: %v; want it to say %q", what, err, want)
	}
}

// TestBoundsRequestRefusals: each rule of a box refuses class invalid, invalid_request, naming
// what is wrong: an unknown key, malformed JSON, a value that is not a finite number, a latitude
// outside [-90, 90], south above north, east more than a turn west of west, and a limit outside 0
// to 1,000. A number JSON cannot carry as a float64 is refused by the strict decode; NaN and the
// infinities, which JSON cannot carry at all, are checked by the box rule itself. Each handler runs
// these checks before anything else (TestChecksBeforePosition).
func TestBoundsRequestRefusals(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"north":1,"south":0,"east":1,"west":0,"nrth":5}`, `"nrth"`},
		{`{"north":1,`, "invalid request"},
		{`{"north":1e999,"south":0,"east":1,"west":0}`, "invalid request"},
		{`{"north":91,"south":0,"east":1,"west":0}`, "-90 to 90"},
		{`{"north":1,"south":-90.5,"east":1,"west":0}`, "-90 to 90"},
		{`{"north":-91,"south":-92,"east":1,"west":0}`, "-90 to 90"},
		{`{"north":95,"south":91,"east":1,"west":0}`, "-90 to 90"},
		{`{"north":0,"south":1,"east":1,"west":0}`, "south 1 is above north 0"},
		{`{"north":1,"south":0,"east":-170.5,"west":190}`, "more than a turn west"},
		{`{"north":1,"south":0,"east":1,"west":0,"limit":-1}`, "limit -1"},
		{`{"north":1,"south":0,"east":1,"west":0,"limit":1001}`, "limit 1001"},
	} {
		_, err := parseBounds([]byte(tc.body))
		requireInvalid(t, tc.body, err, tc.want)
	}
	for _, edge := range []string{"north", "south", "east", "west"} {
		for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			req := graph.SpatialBoundsRequest{North: 1, South: 0, East: 1, West: 0}
			switch edge {
			case "north":
				req.North = bad
			case "south":
				req.South = bad
			case "east":
				req.East = bad
			case "west":
				req.West = bad
			}
			_, err := boundsMatch(req)
			requireInvalid(t, fmt.Sprintf("%s %v", edge, bad), err, edge+" is not a finite number")
		}
	}
	// The edges of each rule are accepted: the poles, south equal to north, east exactly a turn
	// west of west, and the limits 0 and 1,000.
	for _, req := range []graph.SpatialBoundsRequest{
		{North: 90, South: -90, East: 180, West: -180},
		{North: 5, South: 5, East: 5, West: 5},
		{North: 1, South: 0, East: -180, West: 180},
	} {
		if _, err := boundsMatch(req); err != nil {
			t.Errorf("box %+v refused: %v", req, err)
		}
	}
	for limit, want := range map[int]int{0: 100, 1: 1, 1000: 1000} {
		if got, err := queryLimit(limit); err != nil || got != want {
			t.Errorf("limit %d = %d, %v; want %d", limit, got, err, want)
		}
	}
}

// ring is a closed ring of n positions around (lon, lat), n-1 of them on a circle of radius r
// and the last equal to the first.
func ring(n int, lon, lat, r float64) string {
	positions := make([]string, 0, n)
	for i := range n - 1 {
		angle := 2 * math.Pi * float64(i) / float64(n-1)
		positions = append(positions, fmt.Sprintf("[%v,%v]", lon+r*math.Cos(angle), lat+r*math.Sin(angle)))
	}
	positions = append(positions, positions[0])
	return "[" + strings.Join(positions, ",") + "]"
}

// TestPolygonRequestRefusals: a polygon request is refused class invalid, invalid_request, naming
// what is wrong: no polygon, a geometry of another kind (named), a Polygon with no ring, a ring of
// fewer than four positions or not closed (named by its index, a hole's included), and more than
// 1,000 positions across the rings (naming the ceiling), a position outside longitude [-180, 180]
// or latitude [-90, 90], and an edge changing longitude by more than 180 degrees (named by ring and
// position). An area across the 180th meridian, written past 180 or with an edge from 170 to -170,
// is refused, not read as the rest of the world. 1,000 positions, split across an outer ring and a
// hole, are accepted, as are positions on the meridian and the poles, an edge of exactly 180, and
// the whole world written with vertices on longitude 0 (written with four corners, it is refused).
func TestPolygonRequestRefusals(t *testing.T) {
	outer := `[[0,0],[10,0],[10,10],[0,10],[0,0]]`
	for _, tc := range []struct{ body, want string }{
		{`{"limit":5}`, "polygon is required"},
		{`{"polygon":null}`, "polygon is required"},
		{`{"polygon":{"type":"LineString","coordinates":[[0,0],[1,1]]}}`, "LineString"},
		{`{"polygon":{"type":"Point","coordinates":[0,0]}}`, "Point"},
		{`{"polygon":{"type":"Polygon","coordinates":[]}}`, "no ring"},
		{`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[1,0],[0,0]]]}}`, "ring 0 has 3 positions"},
		{`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,1]]]}}`, "ring 0 is not closed"},
		{`{"polygon":{"type":"Polygon","coordinates":[` + outer + `,[[1,1],[2,1],[2,2],[1,2]]]}}`, "ring 1 is not closed"},
		{`{"polygon":{"type":"Polygon","coordinates":[` + ring(1001, 0, 0, 1) + `]}}`, "1001 positions across its rings, more than the 1000 allowed"},
		{`{"polygon":{"type":"Polygon","coordinates":[` + ring(600, 0, 0, 5) + `,` + ring(401, 0, 0, 1) + `]}}`, "more than the 1000 allowed"},
		{`{"polygon":{"type":"Polygon","coordinates":[` + outer + `]},"north":1}`, `"north"`},
		{`{"polygon":{"type":"Polygon","coordinates":[` + outer + `]},"limit":1001}`, "limit 1001"},
		{`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],"x"]]}}`, "invalid request"},
		{`{"polygon":{"type":"Polygon","coordinates":[[[170,-10],[190,-10],[190,10],[170,10],[170,-10]]]}}`, "ring 0 position 1 [190, -10] is outside"},
		{`{"polygon":{"type":"Polygon","coordinates":[[[-190,0],[-170,0],[-170,1],[-190,0]]]}}`, "ring 0 position 0 [-190, 0] is outside"},
		{`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[1,91],[1,0],[0,0]]]}}`, "ring 0 position 1 [1, 91] is outside"},
		{`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,-90.5],[0,0]]]}}`, "ring 0 position 2 [1, -90.5] is outside"},
		{`{"polygon":{"type":"Polygon","coordinates":[[[170,-10],[-170,-10],[-170,10],[170,10],[170,-10]]]}}`, "ring 0 edge 0 to 1 changes longitude by more than 180 degrees"},
		{`{"polygon":{"type":"Polygon","coordinates":[` + outer + `,[[1,1],[2,1],[2,2],[-179,2],[1,1]]]}}`, "ring 1 edge 2 to 3 changes longitude"},
		{`{"polygon":{"type":"Polygon","coordinates":[[[-180,-90],[180,-90],[180,90],[-180,90],[-180,-90]]]}}`, "ring 0 edge 0 to 1 changes longitude"},
		{`{"polygon":{"type":"Polygon","coordinates":[` + outer + `,[[1,1],[2,1],[2,2],[1,181],[1,1]]]}}`, "ring 1 position 3 [1, 181] is outside"},
	} {
		_, err := parsePolygon([]byte(tc.body))
		requireInvalid(t, tc.body, err, tc.want)
	}
	for _, raw := range []string{
		`{"type":"Polygon","coordinates":[` + ring(1000, 0, 0, 1) + `]}`,
		`{"type":"Polygon","coordinates":[` + ring(600, 0, 0, 5) + `,` + ring(400, 0, 0, 1) + `]}`,
		`{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,0]]]}`,
		`{"type":"Polygon","coordinates":[[[179,-90],[180,-90],[180,90],[179,90],[179,-90]]]}`,
		`{"type":"Polygon","coordinates":[[[-180,-10],[0,-10],[0,10],[-180,10],[-180,-10]]]}`,
		`{"type":"Polygon","coordinates":[[[-180,-90],[0,-90],[180,-90],[180,90],[0,90],[-180,90],[-180,-90]]]}`,
	} {
		if _, err := polygonMatch([]byte(raw)); err != nil {
			t.Errorf("polygon of %d bytes refused: %v", len(raw), err)
		}
	}
}

// TestPolygonMatchesContainment: an accepted polygon matches by geojson's containment: a point inside the outer ring, inside the hole, outside both, on the outer edge,
// and outside the bounding box.
func TestPolygonMatchesContainment(t *testing.T) {
	match, err := polygonMatch([]byte(`{"type":"Polygon","coordinates":[[[0,0],[10,0],[10,10],[0,10],[0,0]],[[4,4],[6,4],[6,6],[4,6],[4,4]]]}`))
	if err != nil {
		t.Fatalf("polygonMatch: %v", err)
	}
	for _, tc := range []struct {
		lat, lon float64
		want     bool
	}{
		{2, 2, true}, {5, 5, false}, {5, 11, false}, {0, 5, true}, {-1, -1, false}, {9.5, 0.5, true},
	} {
		if got := match(tc.lat, tc.lon); got != tc.want {
			t.Errorf("(%v, %v) matched %t; want %t", tc.lat, tc.lon, got, tc.want)
		}
	}
}
