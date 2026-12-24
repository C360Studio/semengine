// Package keycase refuses a configuration key that differs from the name of the
// struct field it decodes into only in letter case.
//
// encoding/json matches such a key to the field anyway, so a document holding
// both spellings decodes whichever comes last, and a merge with defaults drops or
// applies it depending on what the defaults hold. config checks the
// configuration file with it, and service checks every strictly decoded service
// payload.
package keycase

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

var unmarshalerType = reflect.TypeFor[json.Unmarshaler]()

// Fields returns the type of each field of the struct type t that encoding/json
// decodes, by its JSON name. An embedded struct's promoted fields are not listed.
func Fields(t reflect.Type) map[string]reflect.Type {
	fields := map[string]reflect.Type{}
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields[name] = f.Type
	}
	return fields
}

// Check walks value, a document decoded into any, beside t, the type it will be
// decoded into, and returns an error naming the first key (in sorted order at each
// level) that matches a field name only in another letter case, with both
// spellings: "config key Port must be written port". path prefixes the names; ""
// names the document's top level.
//
// The walk follows struct fields, pointers and map values. Map keys are names a
// deployment chooses and are not checked. A value that is not an object, a key no
// field declares in any case, a slice or array, an embedded struct's promoted
// fields, and a type that decodes itself (a json.Unmarshaler) are left to the
// decoder. walk names the self-decoding types the walk enters anyway, because
// their decoder reads the same tagged fields.
func Check(value any, t reflect.Type, path string, walk ...reflect.Type) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if (t.Implements(unmarshalerType) || reflect.PointerTo(t).Implements(unmarshalerType)) &&
		!slices.Contains(walk, t) {
		return nil
	}
	obj, ok := value.(map[string]any)
	if !ok || (t.Kind() != reflect.Map && t.Kind() != reflect.Struct) {
		return nil
	}
	var fields map[string]reflect.Type
	if t.Kind() == reflect.Struct {
		fields = Fields(t)
	}
	for _, key := range slices.Sorted(maps.Keys(obj)) {
		next := key
		if path != "" {
			next = path + "." + key
		}
		elem, declared := fields[key]
		if t.Kind() == reflect.Map {
			elem, declared = t.Elem(), true
		}
		if declared {
			if err := Check(obj[key], elem, next, walk...); err != nil {
				return err
			}
			continue
		}
		for name := range fields {
			if strings.EqualFold(key, name) {
				return fmt.Errorf("config key %s must be written %s", next, strings.TrimSuffix(next, key)+name)
			}
		}
	}
	return nil
}
