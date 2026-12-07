package geojson

import (
	"encoding/json"
	"strings"
	"testing"
)

// nestedCollection wraps one point in depth GeometryCollection objects.
func nestedCollection(depth int) []byte {
	var sb strings.Builder
	for range depth {
		sb.WriteString(`{"type":"GeometryCollection","geometries":[`)
	}
	sb.WriteString(`{"type":"Point","coordinates":[1,2]}`)
	for range depth {
		sb.WriteString(`]}`)
	}
	return []byte(sb.String())
}

func TestUnmarshalGeometry_RefusesDeepNesting(t *testing.T) {
	const limit = 8 // the spec's limit, spelled here rather than read from the package
	g, err := UnmarshalGeometry(nestedCollection(limit))
	if err != nil {
		t.Fatalf("%d nested collections: %v", limit, err)
	}
	// Walk down to the point, so the accepted case is shown to decode whole.
	for range limit {
		gc, ok := g.(GeometryCollection)
		if !ok || len(gc.Geometries) != 1 {
			t.Fatalf("want a collection of one member, got %#v", g)
		}
		g = gc.Geometries[0]
	}
	if p, ok := g.(Point); !ok || p.Coordinates.Lon() != 1 || p.Coordinates.Lat() != 2 {
		t.Fatalf("innermost geometry = %#v, want Point (1, 2)", g)
	}

	_, err = UnmarshalGeometry(nestedCollection(limit + 1))
	if err == nil {
		t.Fatalf("%d nested collections decoded, want a refusal", limit+1)
	}
	if !strings.Contains(err.Error(), "8") {
		t.Errorf("error %q does not name the limit of 8", err)
	}
}

func TestMarshal_EmptyCollections(t *testing.T) {
	cases := []struct {
		name   string
		value  any
		want   string
		decode func([]byte) (int, error) // returns the member count
	}{
		{"nil geometries", GeometryCollection{}, `{"type":"GeometryCollection","geometries":[]}`, decodeGeometryCount},
		{"empty geometries", GeometryCollection{Geometries: []Geometry{}},
			`{"type":"GeometryCollection","geometries":[]}`, decodeGeometryCount},
		{"nil features", FeatureCollection{}, `{"type":"FeatureCollection","features":[]}`, decodeFeatureCount},
		{"empty features", FeatureCollection{Features: []Feature{}},
			`{"type":"FeatureCollection","features":[]}`, decodeFeatureCount},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := json.Marshal(c.value)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(got) != c.want {
				t.Fatalf("marshal = %s, want %s", got, c.want)
			}
			n, err := c.decode(got)
			if err != nil {
				t.Fatalf("decode %s: %v", got, err)
			}
			if n != 0 {
				t.Errorf("decoded %d members, want none", n)
			}
		})
	}
}

// decodeGeometryCount decodes data and re-marshals the result, which must give data again.
func decodeGeometryCount(data []byte) (int, error) {
	g, err := UnmarshalGeometry(data)
	if err != nil {
		return 0, err
	}
	return countAfterRemarshal(data, g, len(g.(GeometryCollection).Geometries))
}

func decodeFeatureCount(data []byte) (int, error) {
	fc, err := UnmarshalFeatureCollection(data)
	if err != nil {
		return 0, err
	}
	return countAfterRemarshal(data, fc, len(fc.Features))
}

func countAfterRemarshal(data []byte, v any, n int) (int, error) {
	again, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}
	if string(again) != string(data) {
		return 0, &remarshalError{first: string(data), again: string(again)}
	}
	return n, nil
}

type remarshalError struct{ first, again string }

func (e *remarshalError) Error() string {
	return "re-marshalled to " + e.again + ", want " + e.first
}
