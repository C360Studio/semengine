package geojson

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// The decoders read bytes from outside: a query request, an HTTP parameter,
// a message. Each fuzz target checks, for every input a decoder accepts, that
// what it writes back holds the same geometry and properties as the input,
// read by encoding/json's generic decoder as an oracle independent of this
// package's types, and that writing is stable (decode then encode again gives
// the same bytes). An input the decoder refuses must only not panic.
//
// encoding/json matches a member name to a struct field without regard to
// letter case ("go doc encoding/json Unmarshal": "preferring an exact match
// but also accepting a case-insensitive match"), so the decoders read "TYPE"
// as "type"; the generic oracle does not. An input naming a GeoJSON member in
// another letter case is therefore checked for stability only.

func geometrySeeds(f *testing.F) {
	for _, s := range []string{
		`{"type":"Point","coordinates":[1,2]}`,
		`{"type":"Point","coordinates":[1,2,3,4]}`,
		`{"type":"Point","coordinates":[1,null]}`,
		`{"type":"Point","coordinates":[1]}`,
		`{"type":"Point","coordinates":null}`,
		`{"type":"Point"}`,
		`{"type":"MultiPoint","coordinates":[[1,2],[3,4]]}`,
		`{"type":"LineString","coordinates":[[0,0],[1,1]]}`,
		`{"type":"MultiLineString","coordinates":[[[0,0],[1,1]],[]]}`,
		`{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,0]]]}`,
		`{"type":"Polygon","coordinates":[[[null,null],[1,0],[1,1],[null,null]]]}`,
		`{"type":"Polygon","coordinates":[]}`,
		`{"type":"MultiPolygon","coordinates":[[[[0,0],[1,0],[1,1],[0,0]]]]}`,
		`{"type":"GeometryCollection","geometries":[]}`,
		`{"type":"GeometryCollection"}`,
		`{"type":"GeometryCollection","geometries":[{"type":"Point","coordinates":[-0,1e-7]}]}`,
		string(nestedCollection(8)),
		string(nestedCollection(9)),
		`{"type":"Feature","geometry":null,"properties":{}}`,
		`{"type":"Hyperbola","coordinates":[0,0]}`,
		`{"type":"Point","coordinates":[1e400,0]}`,
		`{"type":`,
		`[]`,
		`null`,
	} {
		f.Add([]byte(s))
	}
}

func FuzzUnmarshalGeometry(f *testing.F) {
	geometrySeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		g, err := UnmarshalGeometry(data)
		if err != nil {
			return
		}
		out := stableMarshal(t, g, func(b []byte) (any, error) { return UnmarshalGeometry(b) })
		if foldsMemberName(data) {
			return
		}
		if want, got := geometryContent(t, data), geometryContent(t, out); !reflect.DeepEqual(want, got) {
			t.Fatalf("accepted %s, wrote %s: geometry content %#v, want %#v", data, out, got, want)
		}
	})
}

func FuzzUnmarshalFeature(f *testing.F) {
	for _, s := range []string{
		`{"type":"Feature","geometry":{"type":"Point","coordinates":[1,2]},"properties":{"n":9007199254740993}}`,
		`{"type":"Feature","geometry":null,"properties":null,"id":"a"}`,
		`{"type":"Feature","geometry":{"type":"Point","coordinates":[null,2]},"properties":{}}`,
		`{"type":"Feature","geometry":{"type":"Polygon","coordinates":[]},"properties":{"a":[1.50,{"b":null}]}}`,
		`{"type":"Feature","properties":{}}`,
		`{"type":"Feature","geometry":null}`,
		`{"type":"Point","coordinates":[0,0]}`,
		`{"type":"Feature","geometry":null,"properties":[]}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		feat, err := UnmarshalFeature(data)
		if err != nil {
			return
		}
		out := stableMarshal(t, feat, func(b []byte) (any, error) { return UnmarshalFeature(b) })
		if foldsMemberName(data) {
			return
		}
		checkFeatureContent(t, data, out)
	})
}

func FuzzUnmarshalFeatureCollection(f *testing.F) {
	for _, s := range []string{
		`{"type":"FeatureCollection","features":[]}`,
		`{"type":"FeatureCollection","features":null}`,
		`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":null,"properties":{"x":1e2}}]}`,
		`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"LineString",` +
			`"coordinates":[[0,0],[null,1]]},"properties":null}]}`,
		`{"type":"FeatureCollection","features":[{"type":"Point","coordinates":[0,0]}]}`,
		`{"type":"Feature","geometry":null,"properties":{}}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		fc, err := UnmarshalFeatureCollection(data)
		if err != nil {
			return
		}
		out := stableMarshal(t, fc, func(b []byte) (any, error) { return UnmarshalFeatureCollection(b) })
		if foldsMemberName(data) {
			return
		}
		in, written := genericMember(t, data, "features"), genericMember(t, out, "features")
		inFeatures, _ := in.([]any)
		outFeatures, _ := written.([]any)
		if len(inFeatures) != len(outFeatures) {
			t.Fatalf("accepted %s with %d features, wrote %d", data, len(inFeatures), len(outFeatures))
		}
		for i := range inFeatures {
			a, _ := json.Marshal(inFeatures[i])
			b, _ := json.Marshal(outFeatures[i])
			checkFeatureContent(t, a, b)
		}
	})
}

// foldsMemberName reports whether any string in data differs from a GeoJSON
// member name only in letter case. It reads values as well as names, which
// only widens what is excluded.
func foldsMemberName(data []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		s, ok := tok.(string)
		if !ok {
			continue
		}
		for _, name := range []string{"type", "coordinates", "geometries", "geometry", "properties", "features", "id"} {
			if s != name && strings.EqualFold(s, name) {
				return true
			}
		}
	}
}

// stableMarshal marshals v, decodes the result with decode and marshals
// again, failing unless both writes succeed and agree.
func stableMarshal(t *testing.T, v any, decode func([]byte) (any, error)) []byte {
	t.Helper()
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal accepted value %#v: %v", v, err)
	}
	again, err := decode(out)
	if err != nil {
		t.Fatalf("refused its own output %s: %v", out, err)
	}
	out2, err := json.Marshal(again)
	if err != nil {
		t.Fatalf("marshal re-decoded value: %v", err)
	}
	if !bytes.Equal(out, out2) {
		t.Fatalf("unstable write: %s then %s", out, out2)
	}
	return out
}

func checkFeatureContent(t *testing.T, in, out []byte) {
	t.Helper()
	if want, got := genericMember(t, in, "properties"), genericMember(t, out, "properties"); !reflect.DeepEqual(want, got) {
		t.Fatalf("accepted %s, wrote %s: properties %#v, want %#v", in, out, got, want)
	}
	if want, got := projectGeometry(genericMember(t, in, "geometry")),
		projectGeometry(genericMember(t, out, "geometry")); !reflect.DeepEqual(want, got) {
		t.Fatalf("accepted %s, wrote %s: geometry %#v, want %#v", in, out, got, want)
	}
}

// genericMember decodes data with encoding/json's generic decoder, keeping
// numbers as their text, and returns its member key.
func genericMember(t *testing.T, data []byte, key string) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("oracle cannot read %s: %v", data, err)
	}
	return m[key]
}

func geometryContent(t *testing.T, data []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("oracle cannot read %s: %v", data, err)
	}
	return projectGeometry(v)
}

// projectGeometry keeps what a geometry means: its type, its coordinates as
// float64 values (a null stays nil, so a null read as zero shows), and its
// members, a missing or null geometries list counting as empty.
func projectGeometry(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{"type": m["type"]}
	if m["type"] == TypeGeometryCollection {
		members, _ := m["geometries"].([]any)
		projected := make([]any, len(members))
		for i, g := range members {
			projected[i] = projectGeometry(g)
		}
		out["geometries"] = projected
		return out
	}
	out["coordinates"] = numbersAsFloats(m["coordinates"])
	return out
}

func numbersAsFloats(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			return x
		}
		return f
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = numbersAsFloats(e)
		}
		return out
	}
	return v
}
