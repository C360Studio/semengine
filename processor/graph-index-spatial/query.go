package graphindexspatial

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/geo/geojson"
)

const (
	// defaultLimit is what a request's limit of 0 means.
	defaultLimit = 100
	// maxLimit is the largest limit a request may send; a larger or negative one is refused,
	// never clamped.
	maxLimit = 1000
	// maxPolygonPositions bounds a polygon's positions across all its rings: a drawn area has
	// tens to hundreds, and each position is an edge every candidate entity is tested against.
	maxPolygonPositions = 1000
	// queryBound is how long one handler may run, counted from when it is called, before it
	// refuses: a handler never answers with results once its bound has passed.
	//
	// shortcut: a query holds deliveries back for up to this long. Lower it, or scan without
	// holding deliveries back, when a measured delivery wait during the worst polygon query delays
	// readiness.
	queryBound = 5 * time.Second
	// boxMargin widens a polygon's bounding box before it turns candidates away, in degrees: about
	// a tenth of a millimetre, a thousand times geojson's boundary tolerance.
	boxMargin = 1e-9
)

// queryHandlers maps each verb graph-index-spatial answers, by its name in graph.QueryVerbs, to
// its handler.
func (c *Component) queryHandlers() map[string]func(context.Context, []byte) ([]byte, error) {
	return map[string]func(context.Context, []byte) ([]byte, error){
		"bounds":  c.handleBounds,
		"polygon": c.handlePolygon,
	}
}

// spatialQuery is a checked request: which located entities it matches, at most how many, and
// the revision the caller needs reflected.
type spatialQuery struct {
	match       func(lat, lon float64) bool
	limit       int
	minRevision uint64
}

// handleBounds answers the located entities inside a box. The request is checked first
// (parseBounds). Then the follower's position (follower.QueryPosition: readiness, then
// min_revision against the floor), read before the index: every revision at or below it is in the
// index the search reads, so the reply's indexed_revision is a lower bound on what it reflects.
func (c *Component) handleBounds(ctx context.Context, data []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, queryBound)
	defer cancel()
	q, err := parseBounds(data)
	if err != nil {
		return nil, err
	}
	return c.answer(ctx, q)
}

// handlePolygon answers the located entities inside a GeoJSON polygon, checked (parsePolygon) and
// ordered as handleBounds is.
func (c *Component) handlePolygon(ctx context.Context, data []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, queryBound)
	defer cancel()
	q, err := parsePolygon(data)
	if err != nil {
		return nil, err
	}
	return c.answer(ctx, q)
}

// parseBounds checks a bounds request: it decodes strictly, the limit is in range and the box is
// one boundsMatch accepts.
func parseBounds(data []byte) (spatialQuery, error) {
	var req graph.SpatialBoundsRequest
	if err := graph.DecodeQueryRequest(data, &req); err != nil {
		return spatialQuery{}, err
	}
	limit, err := queryLimit(req.Limit)
	if err != nil {
		return spatialQuery{}, err
	}
	match, err := boundsMatch(req)
	if err != nil {
		return spatialQuery{}, err
	}
	return spatialQuery{match: match, limit: limit, minRevision: req.MinRevision}, nil
}

// parsePolygon checks a polygon request: it decodes strictly, the limit is in range and the
// polygon is one polygonMatch accepts.
func parsePolygon(data []byte) (spatialQuery, error) {
	var req graph.SpatialPolygonRequest
	if err := graph.DecodeQueryRequest(data, &req); err != nil {
		return spatialQuery{}, err
	}
	limit, err := queryLimit(req.Limit)
	if err != nil {
		return spatialQuery{}, err
	}
	match, err := polygonMatch(req.Polygon)
	if err != nil {
		return spatialQuery{}, err
	}
	return spatialQuery{match: match, limit: limit, minRevision: req.MinRevision}, nil
}

// answer takes the follower's position, then searches the index, then builds the reply at the
// position. ctx carries the handler's queryBound. A query whose ctx ends before answer returns is
// refused transient internal, with no results: the search stops early when it sees ctx has ended,
// and the check after the reply is built, the last step, refuses whatever ended ctx later. Taking
// the index's read lock, the sort and building the reply do not watch ctx, so a refused query can
// run past its bound by those and one stride of the scan.
func (c *Component) answer(ctx context.Context, q spatialQuery) ([]byte, error) {
	at, err := c.follower.Load().QueryPosition(ctx, q.minRevision, nil)
	if err != nil {
		return nil, err
	}
	result, err := c.idx.search(ctx, q.match, q.limit)
	if err != nil {
		return nil, outOfBound(err)
	}
	reply, err := at.Reply(graph.SpatialData{
		Results:           result.hits,
		Truncated:         result.truncated,
		UnusableLocations: result.unusable,
	})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, outOfBound(err)
	}
	return reply, nil
}

// outOfBound is the refusal of a query whose context ended, by its bound or its caller.
func outOfBound(err error) error {
	return graph.InternalQueryError(fmt.Errorf("the query did not finish within its %s bound: %w", queryBound, err))
}

// queryLimit returns the limit to use: 0 means defaultLimit, 1 to maxLimit is used as given, and
// any other value is refused.
func queryLimit(limit int) (int, error) {
	switch {
	case limit == 0:
		return defaultLimit, nil
	case limit < 0 || limit > maxLimit:
		return 0, graph.InvalidQueryRequest(fmt.Errorf("limit %d is outside 0 to %d", limit, maxLimit))
	}
	return limit, nil
}

// boundsMatch checks a box and returns its test. Every edge must be finite, each latitude in
// [-90, 90] and south at most north. Longitude runs east from west: the span is east - west, plus
// 360 when that is negative, so a box across the antimeridian may be written with west above east
// (RFC 7946 §5.2) or with east past 180, and a span still negative is refused. A span of 360 or
// more matches every longitude; otherwise a longitude matches when (lon - west) mod 360, taken in
// [0, 360), is at most the span.
func boundsMatch(req graph.SpatialBoundsRequest) (func(lat, lon float64) bool, error) {
	for _, edge := range []struct {
		name  string
		value float64
	}{{"north", req.North}, {"south", req.South}, {"east", req.East}, {"west", req.West}} {
		if math.IsNaN(edge.value) || math.IsInf(edge.value, 0) {
			return nil, graph.InvalidQueryRequest(fmt.Errorf("%s is not a finite number", edge.name))
		}
	}
	if req.South < -90 || req.South > 90 || req.North < -90 || req.North > 90 {
		return nil, graph.InvalidQueryRequest(fmt.Errorf("south %v and north %v must lie in -90 to 90", req.South, req.North))
	}
	if req.South > req.North {
		return nil, graph.InvalidQueryRequest(fmt.Errorf("south %v is above north %v", req.South, req.North))
	}
	span := req.East - req.West
	if span < 0 {
		span += 360
	}
	if span < 0 {
		return nil, graph.InvalidQueryRequest(fmt.Errorf("east %v is more than a turn west of west %v", req.East, req.West))
	}
	south, north, west := req.South, req.North, req.West
	return func(lat, lon float64) bool {
		if lat < south || lat > north {
			return false
		}
		if span >= 360 {
			return true
		}
		east := math.Mod(lon-west, 360)
		if east < 0 {
			east += 360
		}
		return east <= span
	}, nil
}

// polygonMatch checks a GeoJSON polygon and returns its test. It must be present and a Polygon,
// with at least one ring; each ring needs four positions or more, its first and last equal
// (RFC 7946 §3.1.6); every position has a longitude in [-180, 180] and a latitude in [-90, 90];
// no edge changes longitude by more than 180 degrees; and all rings together hold at most
// maxPolygonPositions. The polygon is read as drawn, on a plane, as geojson documents: a
// candidate well outside the polygon's bounding box is turned away, and any other is tested for
// containment. Read on a plane, a ring over the 180th meridian covers the rest of the world
// instead, so both ways of writing one are refused rather than answered: a longitude past 180,
// and an edge that jumps from one side of the meridian to the other.
func polygonMatch(raw []byte) (func(lat, lon float64) bool, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, graph.InvalidQueryRequest(errors.New("polygon is required"))
	}
	geometry, err := geojson.UnmarshalGeometry(raw)
	if err != nil {
		return nil, graph.InvalidQueryRequest(fmt.Errorf("polygon: %w", err))
	}
	polygon, ok := geometry.(geojson.Polygon)
	if !ok {
		return nil, graph.InvalidQueryRequest(fmt.Errorf("polygon is a %s, want a %s", geometry.Type(), geojson.TypePolygon))
	}
	if len(polygon.Coordinates) == 0 {
		return nil, graph.InvalidQueryRequest(errors.New("polygon has no ring"))
	}
	positions := 0
	for i, ring := range polygon.Coordinates {
		if len(ring) < 4 {
			return nil, graph.InvalidQueryRequest(fmt.Errorf("polygon ring %d has %d positions, fewer than 4", i, len(ring)))
		}
		if !slices.Equal(ring[0], ring[len(ring)-1]) {
			return nil, graph.InvalidQueryRequest(fmt.Errorf("polygon ring %d is not closed: its first and last positions differ", i))
		}
		for j, p := range ring {
			lon, lat := p.Lon(), p.Lat()
			if lon < -180 || lon > 180 || lat < -90 || lat > 90 {
				return nil, graph.InvalidQueryRequest(fmt.Errorf(
					"polygon ring %d position %d [%v, %v] is outside longitude [-180, 180] or latitude [-90, 90]", i, j, lon, lat))
			}
			if j > 0 && math.Abs(lon-ring[j-1].Lon()) > 180 {
				return nil, graph.InvalidQueryRequest(fmt.Errorf(
					"polygon ring %d edge %d to %d changes longitude by more than 180 degrees: "+
						"an area across the 180th meridian takes one request for each side", i, j-1, j))
			}
		}
		positions += len(ring)
	}
	if positions > maxPolygonPositions {
		return nil, graph.InvalidQueryRequest(fmt.Errorf("polygon has %d positions across its rings, more than the %d allowed",
			positions, maxPolygonPositions))
	}
	box := geojson.ComputeBBox(polygon)
	// Contains accepts a point within a small tolerance of the boundary, so it can accept a point
	// just outside the exact box. The box is widened by boxMargin, far more than that tolerance and
	// the rounding of its arithmetic, so turning a point away here never changes the answer.
	west, south := box.West()-boxMargin, box.South()-boxMargin
	east, north := box.East()+boxMargin, box.North()+boxMargin
	return func(lat, lon float64) bool {
		if lon < west || lon > east || lat < south || lat > north {
			return false
		}
		return polygon.Contains(geojson.NewPosition(lon, lat))
	}, nil
}
