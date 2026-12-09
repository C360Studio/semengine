package graphindexspatial

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/geo/geojson"
	"github.com/c360studio/semengine/pkg/errs"
)

// FuzzSpatialRequests feeds the same bytes to both request checks, the bytes a caller sends on
// either verb. Whatever arrives, neither check panics, nor does the test it returns; a refusal is
// class invalid, invalid_request; and an accepted request keeps every rule the spec states, read
// back from the bytes with a decoder of the test's own: a bounds request's four edges finite, its
// latitudes in [-90, 90] with south at most north, east no more than a turn west of west; a
// polygon of one or more closed rings of four positions or more, 1,000 at most in all, each
// position in longitude [-180, 180] and latitude [-90, 90], no edge changing longitude by more
// than 180; and a limit of 0 to 1,000 for both.
func FuzzSpatialRequests(f *testing.F) {
	for _, seed := range []string{
		// Accepted.
		`{"north":1,"south":-1,"east":1,"west":-1}`,
		`{"north":1,"south":-1,"east":-179,"west":179,"limit":1000,"min_revision":7}`,
		`{"north":90,"south":-90,"east":540,"west":-540}`,
		`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,0]]]},"limit":5}`,
		`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[10,0],[10,10],[0,0]],[[1,1],[2,1],[2,2],[1,1]]]}}`,
		// Refused.
		`{"north":91,"south":0,"east":1,"west":0}`,
		`{"north":0,"south":1,"east":1,"west":0}`,
		`{"north":1,"south":0,"east":-170,"west":200}`,
		`{"north":1,"south":0,"east":1,"west":0,"limit":-1}`,
		`{"north":1e999}`,
		`{"nrth":1}`,
		`{"polygon":null}`,
		`{"polygon":{"type":"LineString","coordinates":[[0,0],[1,1]]}}`,
		`{"polygon":{"type":"Polygon","coordinates":[]}}`,
		`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[1,0],[0,0]]]}}`,
		`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,1]]]}}`,
		`{"polygon":{"type":"Polygon","coordinates":[[[170,-10],[190,-10],[190,10],[170,10],[170,-10]]]}}`,
		`{"polygon":{"type":"Polygon","coordinates":[[[170,-10],[-170,-10],[-170,10],[170,10],[170,-10]]]}}`,
		`{"polygon":{"type":"GeometryCollection","geometries":[]}}`,
		`{"polygon":{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,0]]]}} {}`,
		``, `null`, `[]`, `{`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		check := func(name string, q spatialQuery, err error, rules func() error) {
			if err != nil {
				var refused *errs.ClassifiedError
				if !errors.As(err, &refused) || refused.Class != errs.ErrorInvalid || refused.Code != graph.ErrorCodeInvalidRequest {
					t.Fatalf("%s(%q) = %v; want class invalid, invalid_request", name, data, err)
				}
				return
			}
			if q.limit < 1 || q.limit > maxLimit {
				t.Fatalf("%s(%q) accepted with limit %d", name, data, q.limit)
			}
			if err := rules(); err != nil {
				t.Fatalf("%s(%q) accepted, but %v", name, data, err)
			}
			for _, p := range [][2]float64{{0, 0}, {90, 180}, {-90, -180}, {45.5, -120.25}} {
				q.match(p[0], p[1])
			}
		}

		q, err := parseBounds(data)
		check("parseBounds", q, err, func() error {
			var req graph.SpatialBoundsRequest
			if err := json.Unmarshal(data, &req); err != nil {
				return err
			}
			for _, v := range []float64{req.North, req.South, req.East, req.West} {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					return errors.New("an edge is not finite")
				}
			}
			if req.South < -90 || req.North > 90 || req.South > req.North {
				return errors.New("the latitudes are out of order or range")
			}
			if req.East-req.West < -360 {
				return errors.New("east is more than a turn west of west")
			}
			return nil
		})

		q, err = parsePolygon(data)
		check("parsePolygon", q, err, func() error {
			var req struct {
				Polygon struct {
					Type        string               `json:"type"`
					Coordinates [][]geojson.Position `json:"coordinates"`
				} `json:"polygon"`
			}
			if err := json.Unmarshal(data, &req); err != nil {
				return err
			}
			if req.Polygon.Type != geojson.TypePolygon || len(req.Polygon.Coordinates) == 0 {
				return errors.New("not a Polygon with a ring")
			}
			total := 0
			for _, ring := range req.Polygon.Coordinates {
				if len(ring) < 4 {
					return errors.New("a ring of fewer than four positions")
				}
				first, last := ring[0], ring[len(ring)-1]
				if len(first) != len(last) {
					return errors.New("an open ring")
				}
				for i := range first {
					if first[i] != last[i] {
						return errors.New("an open ring")
					}
				}
				for j, p := range ring {
					if len(p) < 2 || p[0] < -180 || p[0] > 180 || p[1] < -90 || p[1] > 90 {
						return errors.New("a position outside WGS84")
					}
					if j > 0 && math.Abs(p[0]-ring[j-1][0]) > 180 {
						return errors.New("an edge changing longitude by more than 180")
					}
				}
				total += len(ring)
			}
			if total > maxPolygonPositions {
				return errors.New("more than 1,000 positions")
			}
			return nil
		})
	})
}
