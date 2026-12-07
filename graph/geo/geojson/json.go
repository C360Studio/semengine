package geojson

import (
	"encoding/json"
	"fmt"
)

// MarshalJSON for Point.
func (p Point) MarshalJSON() ([]byte, error) {
	return marshalGeometry(TypePoint, p.Coordinates)
}

// MarshalJSON for MultiPoint.
func (m MultiPoint) MarshalJSON() ([]byte, error) {
	return marshalGeometry(TypeMultiPoint, m.Coordinates)
}

// MarshalJSON for LineString.
func (l LineString) MarshalJSON() ([]byte, error) {
	return marshalGeometry(TypeLineString, l.Coordinates)
}

// MarshalJSON for MultiLineString.
func (m MultiLineString) MarshalJSON() ([]byte, error) {
	return marshalGeometry(TypeMultiLineString, m.Coordinates)
}

// MarshalJSON for Polygon.
func (p Polygon) MarshalJSON() ([]byte, error) {
	return marshalGeometry(TypePolygon, p.Coordinates)
}

// MarshalJSON for MultiPolygon.
func (m MultiPolygon) MarshalJSON() ([]byte, error) {
	return marshalGeometry(TypeMultiPolygon, m.Coordinates)
}

// MarshalJSON for GeometryCollection. RFC 7946 §3.1.8 requires the
// "geometries" member as an array, so an empty collection writes [].
func (g GeometryCollection) MarshalJSON() ([]byte, error) {
	geometries := g.Geometries
	if geometries == nil {
		geometries = []Geometry{}
	}
	return json.Marshal(struct {
		Type       string     `json:"type"`
		Geometries []Geometry `json:"geometries"`
	}{TypeGeometryCollection, geometries})
}

// marshalGeometry writes the type discriminator and coordinates
// member every non-collection geometry carries (RFC 7946 §3.1).
func marshalGeometry(typ string, coordinates any) ([]byte, error) {
	return json.Marshal(struct {
		Type        string `json:"type"`
		Coordinates any    `json:"coordinates"`
	}{typ, coordinates})
}

// UnmarshalGeometry decodes a GeoJSON object into a Geometry of
// the appropriate concrete type, switching on the "type" field
// per RFC 7946 §3.1. The returned Geometry is the concrete value
// type (Point, LineString, …), not a pointer, so callers can
// type-switch directly:
//
//	geom, err := geojson.UnmarshalGeometry(data)
//	switch g := geom.(type) {
//	case geojson.Polygon: …
//	case geojson.Point:   …
//	}
//
// Returns an error if the JSON is malformed, if GeometryCollection
// objects nest more than eight deep, or if the "type" field names
// a kind this package does not handle (including
// "Feature" / "FeatureCollection" — use UnmarshalFeature /
// UnmarshalFeatureCollection for those, since they carry
// properties beyond a Geometry).
func UnmarshalGeometry(data []byte) (Geometry, error) {
	return unmarshalGeometry(data, 0)
}

// maxCollectionDepth is how deep GeometryCollection objects may nest.
// Each level is parsed again by the level that contains it, so
// without a bound a deeply nested request costs time growing with
// the square of its size. The limit is this package's: RFC 7946
// §3.1.8 asks writers not to nest collections but does not forbid it.
const maxCollectionDepth = 8

// unmarshalGeometry is UnmarshalGeometry for an object enclosed in
// depth GeometryCollection objects.
func unmarshalGeometry(data []byte, depth int) (Geometry, error) {
	var probe struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("geojson: probe type field: %w", err)
	}
	if probe.Type == "" {
		return nil, fmt.Errorf("geojson: object missing required %q field", "type")
	}

	switch probe.Type {
	case TypePoint:
		var g Point
		if err := decodeCoordinates(data, &g.Coordinates); err != nil {
			return nil, fmt.Errorf("geojson: decode Point: %w", err)
		}
		return g, nil
	case TypeMultiPoint:
		var g MultiPoint
		if err := decodeCoordinates(data, &g.Coordinates); err != nil {
			return nil, fmt.Errorf("geojson: decode MultiPoint: %w", err)
		}
		return g, nil
	case TypeLineString:
		var g LineString
		if err := decodeCoordinates(data, &g.Coordinates); err != nil {
			return nil, fmt.Errorf("geojson: decode LineString: %w", err)
		}
		return g, nil
	case TypeMultiLineString:
		var g MultiLineString
		if err := decodeCoordinates(data, &g.Coordinates); err != nil {
			return nil, fmt.Errorf("geojson: decode MultiLineString: %w", err)
		}
		return g, nil
	case TypePolygon:
		var g Polygon
		if err := decodeCoordinates(data, &g.Coordinates); err != nil {
			return nil, fmt.Errorf("geojson: decode Polygon: %w", err)
		}
		return g, nil
	case TypeMultiPolygon:
		var g MultiPolygon
		if err := decodeCoordinates(data, &g.Coordinates); err != nil {
			return nil, fmt.Errorf("geojson: decode MultiPolygon: %w", err)
		}
		return g, nil
	case TypeGeometryCollection:
		return decodeGeometryCollection(data, depth+1)
	default:
		return nil, fmt.Errorf("geojson: unknown geometry type %q", probe.Type)
	}
}

// decodeCoordinates extracts the coordinates field from a GeoJSON
// envelope into the provided target. The target must be a pointer
// to a value compatible with the geometry's coordinate shape.
func decodeCoordinates(data []byte, target any) error {
	var envelope struct {
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("envelope: %w", err)
	}
	if len(envelope.Coordinates) == 0 {
		return fmt.Errorf("missing %q field", "coordinates")
	}
	return json.Unmarshal(envelope.Coordinates, target)
}

// decodeGeometryCollection decodes the geometries array of a
// collection enclosed in depth-1 others, dispatching each element
// through unmarshalGeometry. It refuses a collection deeper than
// maxCollectionDepth before parsing it.
func decodeGeometryCollection(data []byte, depth int) (Geometry, error) {
	if depth > maxCollectionDepth {
		return nil, fmt.Errorf("geojson: GeometryCollection nested more than %d deep", maxCollectionDepth)
	}
	var envelope struct {
		Geometries []json.RawMessage `json:"geometries"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, fmt.Errorf("envelope: %w", err)
	}
	out := GeometryCollection{Geometries: make([]Geometry, 0, len(envelope.Geometries))}
	for i, raw := range envelope.Geometries {
		g, err := unmarshalGeometry(raw, depth)
		if err != nil {
			return nil, fmt.Errorf("geometries[%d]: %w", i, err)
		}
		out.Geometries = append(out.Geometries, g)
	}
	return out, nil
}
