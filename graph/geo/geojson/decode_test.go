package geojson

import (
	"encoding/json"
	"strings"
	"testing"
)

// A null where a coordinate belongs is an unknown location; decoding it as
// zero would place the point at a real one.
func TestUnmarshal_RefusesNullCoordinates(t *testing.T) {
	cases := []struct {
		name   string
		decode func() error
	}{
		{"position longitude", func() error { var p Position; return json.Unmarshal([]byte(`[null,2]`), &p) }},
		{"position altitude", func() error { var p Position; return json.Unmarshal([]byte(`[1,2,null]`), &p) }},
		{"point", geometryDecoder(`{"type":"Point","coordinates":[1,null]}`)},
		{"multipoint", geometryDecoder(`{"type":"MultiPoint","coordinates":[[1,null]]}`)},
		{"polygon ring", geometryDecoder(
			`{"type":"Polygon","coordinates":[[[null,null],[1,0],[1,1],[null,null]]]}`)},
		{"polygon in a collection", geometryDecoder(`{"type":"GeometryCollection","geometries":[` +
			`{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,null],[0,0]]]}]}`)},
		{"feature geometry", func() error {
			_, err := UnmarshalFeature([]byte(
				`{"type":"Feature","properties":{},"geometry":{"type":"Point","coordinates":[null,2]}}`))
			return err
		}},
		{"feature collection", func() error {
			_, err := UnmarshalFeatureCollection([]byte(`{"type":"FeatureCollection","features":[` +
				`{"type":"Feature","properties":null,"geometry":{"type":"LineString","coordinates":[[0,0],[null,1]]}}]}`))
			return err
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.decode()
			if err == nil {
				t.Fatal("decoded a null coordinate without error")
			}
			if !strings.Contains(err.Error(), "null") {
				t.Errorf("error %q does not say the element is null", err)
			}
		})
	}
}

func geometryDecoder(data string) func() error {
	return func() error {
		_, err := UnmarshalGeometry([]byte(data))
		return err
	}
}

// Property numbers keep their JSON text: 2^53+1 has no exact float64.
func TestFeature_PreservesPropertyNumbers(t *testing.T) {
	const props = `{"big":9007199254740993,"nested":{"list":[1.50,9007199254740995]},"small":7}`
	feature := `{"type":"Feature","geometry":{"type":"Point","coordinates":[1,2]},"properties":` + props + `}`
	collection := `{"type":"FeatureCollection","features":[` + feature + `]}`

	f, err := UnmarshalFeature([]byte(feature))
	if err != nil {
		t.Fatalf("UnmarshalFeature: %v", err)
	}
	assertSameProperties(t, props, f)

	fc, err := UnmarshalFeatureCollection([]byte(collection))
	if err != nil {
		t.Fatalf("UnmarshalFeatureCollection: %v", err)
	}
	if len(fc.Features) != 1 {
		t.Fatalf("decoded %d features, want 1", len(fc.Features))
	}
	assertSameProperties(t, props, fc.Features[0])
}

// assertSameProperties marshals f and requires its properties member to be
// the JSON text want, keys in sorted order as encoding/json writes a map.
func assertSameProperties(t *testing.T, want string, f Feature) {
	t.Helper()
	out, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got struct {
		Properties json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("re-read %s: %v", out, err)
	}
	if string(got.Properties) != want {
		t.Errorf("properties = %s, want %s", got.Properties, want)
	}
}
