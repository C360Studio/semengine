package config

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The declared names of each level, written out so that the test does not read
// them from the struct tags the loader reads.
const (
	declaredTop = "Declared at the top level: archival_streams, components, model_registry, nats, platform, product, " +
		"security, services, streams, version."
	declaredPlatform  = "Declared in platform: capabilities, environment, id, org, region, type."
	declaredNATS      = "Declared in nats: jetstream, urls."
	declaredJetStream = "Declared in nats.jetstream: enabled, max_file_store, max_memory."
)

// TestLoad_RefusesUndeclaredKeys: a key Config does not declare at the top level
// or in platform, nats or nats.jetstream fails the load. One error names every
// such key and lists the declared names, so a misspelt section is corrected; it
// speaks of product only for a top-level key.
func TestLoad_RefusesUndeclaredKeys(t *testing.T) {
	const onlyProduct = " Correct the name; only your product's own data goes under product"
	const correct = " Correct the name"
	cases := []struct {
		name, document, want string
	}{
		{"misspelt section", `{"platform":{"org":"acme","id":"p1"},"stream":{}}`,
			"config keys not declared: stream. " + declaredTop + onlyProduct},
		{"null value", `{"platform":{"org":"acme","id":"p1"},"tier":null}`,
			"config keys not declared: tier. " + declaredTop + onlyProduct},
		{"platform", `{"platform":{"org":"acme","id":"p1","zone":"a"}}`,
			"config keys not declared: platform.zone. " + declaredPlatform + correct},
		{"nats", `{"platform":{"org":"acme","id":"p1"},"nats":{"extra":1}}`,
			"config keys not declared: nats.extra. " + declaredNATS + correct},
		{"nats.jetstream", `{"platform":{"org":"acme","id":"p1"},"nats":{"jetstream":{"extra":1}}}`,
			"config keys not declared: nats.jetstream.extra. " + declaredJetStream + correct},
		{"every level at once",
			`{"tier":"edge","platform":{"org":"acme","id":"p1","zone":"a"},"nats":{"extra":1,"jetstream":{"extra":1}}}`,
			"config keys not declared: nats.extra, nats.jetstream.extra, platform.zone, tier. " + declaredTop + " " +
				declaredNATS + " " + declaredJetStream + " " + declaredPlatform + onlyProduct},
	}
	for _, path := range loadPaths {
		for _, tc := range cases {
			t.Run(path.name+" "+tc.name, func(t *testing.T) {
				cfg, err := path.load(t, tc.document)
				require.Error(t, err)
				assert.Nil(t, cfg, "a refused document returns no Config")
				assert.True(t, strings.HasSuffix(err.Error(), tc.want), "got: %s\nwant it to end: %s", err, tc.want)
			})
		}
	}
}

// TestLoad_NamesAMoreSpecificRefusalFirst: beside an undeclared key, a removed
// key, an unapplied key and a key in another letter case keep their own errors.
func TestLoad_NamesAMoreSpecificRefusalFirst(t *testing.T) {
	for want, document := range map[string]string{
		"platform.instance_id": `{"platform":{"org":"acme","id":"p1","instance_id":"i"},"tier":"edge"}`,
		"nats.token":           `{"platform":{"org":"acme","id":"p1"},"nats":{"token":"x"},"tier":"edge"}`,
		"must be written nats": `{"platform":{"org":"acme","id":"p1"},"NATS":{},"tier":"edge"}`,
	} {
		for _, path := range loadPaths {
			t.Run(path.name+" "+want, func(t *testing.T) {
				_, err := path.load(t, document)
				require.ErrorContains(t, err, want)
				assert.NotContains(t, err.Error(), "not declared")
			})
		}
	}
}

// TestLoad_ChecksTheLastOfARepeatedKey: a section written twice counts once, with
// its last value, so an undeclared key is refused in that one only.
func TestLoad_ChecksTheLastOfARepeatedKey(t *testing.T) {
	const good, bad = `"nats":{"urls":["nats://last.invalid:14222"]}`, `"nats":{"extra":1}`
	for _, path := range loadPaths {
		t.Run(path.name, func(t *testing.T) {
			cfg, err := path.load(t, `{"platform":{"org":"acme","id":"p1"},`+bad+`,`+good+`}`)
			require.NoError(t, err)
			assert.Equal(t, []string{"nats://last.invalid:14222"}, cfg.NATS.URLs)

			_, err = path.load(t, `{"platform":{"org":"acme","id":"p1"},`+good+`,`+bad+`}`)
			require.ErrorContains(t, err, "config keys not declared: nats.extra.")
		})
	}
}

// TestLoad_ProductCountsTowardNesting: the document itself is one of the 100
// levels it may nest, so product may hold 99 and not 100.
func TestLoad_ProductCountsTowardNesting(t *testing.T) {
	for _, path := range loadPaths {
		t.Run(path.name, func(t *testing.T) {
			document := func(levels int) string {
				return `{"platform":{"org":"acme","id":"p1"},"product":` +
					strings.Repeat("[", levels) + strings.Repeat("]", levels) + `}`
			}
			_, err := path.load(t, document(99))
			require.NoError(t, err)

			cfg, err := path.load(t, document(100))
			require.ErrorContains(t, err, "nesting too deep")
			assert.Nil(t, cfg)
		})
	}
}

// TestLoad_CarriesProductData: whatever a product puts under product reaches it
// as Config.Product, through a Clone too, and is not written to the bucket. A
// null is the same as leaving the key out.
func TestLoad_CarriesProductData(t *testing.T) {
	for _, path := range loadPaths {
		for _, value := range []string{
			`{"tier":"edge","NATS":{"Token":null},"serial":12345678901234567890}`,
			`["edge",1]`, `"edge"`, `1.0`, `false`,
		} {
			t.Run(path.name+" "+value, func(t *testing.T) {
				cfg, err := path.load(t, `{"platform":{"org":"acme","id":"p1"},"product":`+value+`}`)
				require.NoError(t, err)
				assertSameJSON(t, value, cfg.Product)
				assertSameJSON(t, value, cfg.Clone().Product)

				writes, err := encodePush(cfg)
				require.NoError(t, err)
				require.NotEmpty(t, writes)
				for _, write := range writes {
					assert.NotEqual(t, "product", write.key)
					assert.NotContains(t, string(write.value), "edge", "in %s", write.key)
				}
			})
		}
		for name, document := range map[string]string{
			"null":   `{"platform":{"org":"acme","id":"p1"},"product":null}`,
			"absent": `{"platform":{"org":"acme","id":"p1"}}`,
		} {
			t.Run(path.name+" "+name, func(t *testing.T) {
				cfg, err := path.load(t, document)
				require.NoError(t, err)
				assert.Empty(t, cfg.Product)
			})
		}
	}

	t.Run("a product decodes its own value", func(t *testing.T) {
		cfg, err := NewLoader().LoadFromBytes(
			[]byte(`{"platform":{"org":"acme","id":"p1"},"product":{"tier":"edge"}}`))
		require.NoError(t, err)
		var product struct {
			Tier string `json:"tier"`
		}
		require.NoError(t, json.Unmarshal(cfg.Product, &product))
		assert.Equal(t, "edge", product.Tier)
	})
}

// assertSameJSON compares two JSON values with each number as it was written,
// which assert.JSONEq would round to a float64.
func assertSameJSON(t *testing.T, want string, got json.RawMessage) {
	t.Helper()
	decode := func(data []byte) (value any) {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		require.NoError(t, dec.Decode(&value))
		return value
	}
	assert.Equal(t, decode([]byte(want)), decode(got))
}

// TestUpdateConfigRefusesUndeclaredNATSKey: a nats value the watch delivers with
// a key a document's nats section may not set is logged as an error naming the
// key, and none of it is applied. The log does not offer raising the file's
// version, which repairs a failed Start only.
func TestUpdateConfigRefusesUndeclaredNATSKey(t *testing.T) {
	for want, value := range map[string]string{
		"nats.extra":                `{"urls":["nats://new.invalid:14222"],"extra":1}`,
		"nats.token":                `{"urls":["nats://new.invalid:14222"],"token":"x"}`,
		"must be written nats.urls": `{"URLS":["nats://new.invalid:14222"]}`,
	} {
		t.Run(want, func(t *testing.T) {
			var log bytes.Buffer
			cm := newReconcileTestManager()
			cm.logger = slog.New(slog.NewTextHandler(&log, nil))
			cm.handleUpdate("nats", []byte(`{"urls":["nats://old.invalid:14222"]}`), 1)

			cm.handleUpdate("nats", []byte(value), 2)

			assert.Equal(t, []string{"nats://old.invalid:14222"}, cm.GetConfig().Get().NATS.URLs)
			assert.Contains(t, log.String(), "level=ERROR")
			assert.Contains(t, log.String(), want)
			assert.NotContains(t, log.String(), "version")

			// The control: a value with declared keys only is applied.
			cm.handleUpdate("nats", []byte(`{"urls":["nats://new.invalid:14222"]}`), 3)
			assert.Equal(t, []string{"nats://new.invalid:14222"}, cm.GetConfig().Get().NATS.URLs)
		})
	}
}

// TestUndeclaredKeysWalksPointersAndMapValues: a closed type is checked behind a
// pointer and as a map's value; the map's own keys and the inside of a type that
// is not closed are not.
func TestUndeclaredKeysWalksPointersAndMapValues(t *testing.T) {
	type open struct {
		A string `json:"a"`
	}
	type entry struct {
		B string `json:"b"`
	}
	type root struct {
		Entries map[string]entry `json:"entries"`
		Pointer *entry           `json:"pointer"`
		Open    open             `json:"open"`
	}
	document := map[string]any{
		"entries": map[string]any{"chosen": map[string]any{"b": "", "x": 1}},
		"pointer": map[string]any{"y": 1},
		"open":    map[string]any{"z": 1},
	}

	keys, levels := undeclaredKeys(document, reflect.TypeFor[root](), "",
		[]reflect.Type{reflect.TypeFor[root](), reflect.TypeFor[entry]()})

	assert.Equal(t, []string{"entries.chosen.x", "pointer.y"}, keys)
	assert.Equal(t, []keyLevel{{"entries.chosen", []string{"b"}}, {"pointer", []string{"b"}}}, levels)
}
