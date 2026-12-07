package geojson

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestRoundTrip_AllGeometries verifies marshal → unmarshal
// preserves the type discriminator and coordinate shape for
// every RFC 7946 geometry kind.
func TestRoundTrip_AllGeometries(t *testing.T) {
	cases := []struct {
		name string
		geom Geometry
	}{
		{"Point", Point{Coordinates: NewPosition(-122.5, 37.7)}},
		{"MultiPoint", MultiPoint{Coordinates: []Position{
			NewPosition(-122.5, 37.7),
			NewPosition(-122.4, 37.8),
		}}},
		{"LineString", LineString{Coordinates: []Position{
			NewPosition(-122.5, 37.7),
			NewPosition(-122.4, 37.8),
		}}},
		{"MultiLineString", MultiLineString{Coordinates: [][]Position{
			{NewPosition(0, 0), NewPosition(1, 1)},
			{NewPosition(2, 2), NewPosition(3, 3)},
		}}},
		{"Polygon", Polygon{Coordinates: [][]Position{
			{
				NewPosition(0, 0),
				NewPosition(1, 0),
				NewPosition(1, 1),
				NewPosition(0, 1),
				NewPosition(0, 0),
			},
		}}},
		{"PolygonWithHole", Polygon{Coordinates: [][]Position{
			{NewPosition(0, 0), NewPosition(10, 0), NewPosition(10, 10), NewPosition(0, 10), NewPosition(0, 0)},
			{NewPosition(3, 3), NewPosition(7, 3), NewPosition(7, 7), NewPosition(3, 7), NewPosition(3, 3)},
		}}},
		{"MultiPolygon", MultiPolygon{Coordinates: [][][]Position{
			{{NewPosition(0, 0), NewPosition(1, 0), NewPosition(1, 1), NewPosition(0, 1), NewPosition(0, 0)}},
			{{NewPosition(5, 5), NewPosition(6, 5), NewPosition(6, 6), NewPosition(5, 6), NewPosition(5, 5)}},
		}}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data, err := json.Marshal(c.geom)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			got, err := UnmarshalGeometry(data)
			if err != nil {
				t.Fatalf("UnmarshalGeometry: %v\nfrom: %s", err, string(data))
			}
			if got.Type() != c.geom.Type() {
				t.Errorf("Type after roundtrip: got %q, want %q", got.Type(), c.geom.Type())
			}
			// Re-marshal and compare; the simplest deep-equality
			// test that survives unordered-map-key issues. Both
			// should be JSON-equivalent byte streams.
			roundtripped, err := json.Marshal(got)
			if err != nil {
				t.Fatalf("re-marshal: %v", err)
			}
			if string(roundtripped) != string(data) {
				t.Errorf("roundtrip differs:\n  first:  %s\n  second: %s", data, roundtripped)
			}
		})
	}
}

func TestGeometryCollection_RoundTrip(t *testing.T) {
	gc := GeometryCollection{Geometries: []Geometry{
		Point{Coordinates: NewPosition(0, 0)},
		LineString{Coordinates: []Position{NewPosition(0, 0), NewPosition(1, 1)}},
	}}
	data, err := json.Marshal(gc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	got, err := UnmarshalGeometry(data)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	gotGC, ok := got.(GeometryCollection)
	if !ok {
		t.Fatalf("expected GeometryCollection, got %T", got)
	}
	if len(gotGC.Geometries) != 2 {
		t.Fatalf("expected 2 geometries, got %d", len(gotGC.Geometries))
	}
	if gotGC.Geometries[0].Type() != TypePoint {
		t.Errorf("first geometry type = %q, want Point", gotGC.Geometries[0].Type())
	}
	if gotGC.Geometries[1].Type() != TypeLineString {
		t.Errorf("second geometry type = %q, want LineString", gotGC.Geometries[1].Type())
	}
}

func TestUnmarshalGeometry_RejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		json string
		want string // text the error must carry
	}{
		{"empty object", `{}`, `"type"`},
		{"missing coordinates", `{"type": "Point"}`, `"coordinates"`},
		{"unknown type", `{"type": "Hyperbola", "coordinates": [0, 0]}`, "Hyperbola"},
		{"malformed", `{"type":`, "probe type field"},
		{"feature passed as geometry", `{"type": "Feature", "geometry": null, "properties": {}}`, "Feature"},
		{"position with one number", `{"type": "Point", "coordinates": [1]}`, "at least 2 elements"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := UnmarshalGeometry([]byte(c.json))
			if err == nil {
				t.Fatalf("expected error for %s, got nil", c.name)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %q does not name %q", err, c.want)
			}
		})
	}
}

func TestNormalize_PropagatesThroughCollections(t *testing.T) {
	g := MultiPolygon{Coordinates: [][][]Position{
		{{
			NewPosition(190, 95), // out of range
			NewPosition(0, 0),
			NewPosition(190, 95),
		}},
	}}
	normalized := g.Normalize().(MultiPolygon)
	first := normalized.Coordinates[0][0][0]
	if first.Lon() != -170 || first.Lat() != 90 {
		t.Errorf("normalized first position: got (%v, %v), want (-170, 90)", first.Lon(), first.Lat())
	}
}
