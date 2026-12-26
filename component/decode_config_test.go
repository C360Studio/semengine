package component

import (
	"encoding/json"
	"strings"
	"testing"
)

type decodeConfigTarget struct {
	Port  int                `json:"port"`
	Name  string             `json:"name"`
	Inner *decodeConfigPort  `json:"inner"`
	Items []decodeConfigPort `json:"items"`
}

type decodeConfigPort struct {
	Port int `json:"port"`
}

// selfDecodingPort decodes itself, by pointer receiver, through an alias of the same field.
type selfDecodingPort struct {
	Port int `json:"port"`
}

func (p *selfDecodingPort) UnmarshalJSON(data []byte) error {
	type plain selfDecodingPort
	return json.Unmarshal(data, (*plain)(p))
}

type selfDecodingTarget struct {
	Custom selfDecodingPort `json:"custom"`
	Ports  *PortConfig      `json:"ports"`
}

// TestDecodeConfig proves DecodeConfig's refusals, each of the invalid class, and its stated boundary: no case check
// inside a slice element, where encoding/json matches a field name in any letter case.
func TestDecodeConfig(t *testing.T) {
	refusals := []struct {
		name   string
		config string
		names  []string
	}{
		{name: "a key the target does not define", config: `{"prot":7}`, names: []string{`"prot"`}},
		{name: "a top-level key in another letter case", config: `{"Port":7}`, names: []string{"Port", "port"}},
		{name: "a nested key in another letter case", config: `{"inner":{"PORT":7}}`,
			names: []string{"inner.PORT", "inner.port"}},
		{name: "a value of the wrong type", config: `{"port":"seven"}`, names: []string{"port"}},
		{name: "data after the object", config: `{"port":7} {"port":8}`, names: []string{"data after the first JSON value"}},
		{name: "malformed JSON", config: `{"port":`},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			var target decodeConfigTarget
			err := DecodeConfig(json.RawMessage(tc.config), &target)
			requireInvalid(t, err)
			for _, name := range tc.names {
				if !strings.Contains(err.Error(), name) {
					t.Errorf("error %q does not name %q", err, name)
				}
			}
		})
	}

	t.Run("a nil or non-pointer target", func(t *testing.T) {
		var nilPointer *decodeConfigTarget
		for _, target := range []any{nil, nilPointer, decodeConfigTarget{}} {
			// An empty configuration has nothing to decode, and its target is refused all the same.
			for _, config := range []json.RawMessage{json.RawMessage(`{"port":7}`), nil} {
				func() {
					defer func() {
						if r := recover(); r != nil {
							t.Fatalf("DecodeConfig(%q, %T) panicked: %v", config, target, r)
						}
					}()
					requireInvalid(t, DecodeConfig(config, target))
				}()
			}
		}
	})

	t.Run("an empty configuration leaves the target", func(t *testing.T) {
		target := decodeConfigTarget{Port: 9, Name: "kept"}
		for _, config := range []json.RawMessage{nil, json.RawMessage(""), json.RawMessage("  \n")} {
			if err := DecodeConfig(config, &target); err != nil {
				t.Fatalf("DecodeConfig(%q) = %v, want nil", config, err)
			}
		}
		if target.Port != 9 || target.Name != "kept" {
			t.Fatalf("target = %+v, want it unchanged", target)
		}
	})

	t.Run("a decoded configuration replaces only the keys it names", func(t *testing.T) {
		target := decodeConfigTarget{Port: 9, Name: "kept"}
		if err := DecodeConfig(json.RawMessage(`{"port":7}`), &target); err != nil {
			t.Fatalf("DecodeConfig = %v, want nil", err)
		}
		if target.Port != 7 || target.Name != "kept" {
			t.Fatalf("target = %+v, want port 7 and name kept", target)
		}
	})

	t.Run("a key in another letter case inside a self-decoding value is left to its decoder", func(t *testing.T) {
		var target selfDecodingTarget
		if err := DecodeConfig(json.RawMessage(`{"custom":{"Port":7},"ports":{"Inputs":[]}}`), &target); err != nil {
			t.Fatalf("DecodeConfig = %v, want each value's own decoder to match the key", err)
		}
		if target.Custom.Port != 7 || target.Ports == nil || target.Ports.Inputs == nil || len(target.Ports.Inputs) != 0 {
			t.Fatalf("target = %+v, ports %+v; want custom port 7 and an empty inputs list", target, target.Ports)
		}
		// The self-decoding value's own key, at an ordinary field, is still checked.
		err := DecodeConfig(json.RawMessage(`{"Custom":{"port":7}}`), &target)
		requireInvalid(t, err)
		if !strings.Contains(err.Error(), "Custom") || !strings.Contains(err.Error(), "custom") {
			t.Fatalf("error %q does not name Custom and custom", err)
		}
	})

	t.Run("a key in another letter case inside a slice element is not checked", func(t *testing.T) {
		var target decodeConfigTarget
		if err := DecodeConfig(json.RawMessage(`{"items":[{"Port":7}]}`), &target); err != nil {
			t.Fatalf("DecodeConfig = %v, want the decoder's case-insensitive match", err)
		}
		if len(target.Items) != 1 || target.Items[0].Port != 7 {
			t.Fatalf("items = %+v, want one item with port 7", target.Items)
		}
	})
}
