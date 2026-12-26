package config

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/model"
	"github.com/c360studio/semengine/types"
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

// undeclaredEntryKeys has one section with an undeclared key for each type that
// streams, archival_streams, components, security and model_registry hold, with
// the names declared beside the key, written out like the ones above.
var undeclaredEntryKeys = []struct{ key, section, declared string }{
	{"streams.S.max_byte", `"streams":{"S":{"subjects":["a.>"],"max_byte":1}}`,
		"discard, duplicates, max_age, max_bytes, replicas, retention, storage, subjects"},
	{"archival_streams.S.reasn", `"archival_streams":{"S":{"owner":"o","reasn":"r"}}`, "owner, reason"},
	{"components.x.confg", `"components":{"x":{"type":"input","name":"udp","confg":{}}}`, "config, enabled, name, type"},
	{"security.tsl", `"security":{"tsl":{}}`, "tls"},
	{"security.tls.serve", `"security":{"tls":{"serve":{"enabled":true}}}`, "client, server"},
	{"security.tls.server.enable", `"security":{"tls":{"server":{"enable":true}}}`,
		"acme, cert_file, enabled, key_file, min_version, mode, mtls"},
	{"security.tls.server.acme.mail", `"security":{"tls":{"server":{"acme":{"mail":"a"}}}}`,
		"ca_bundle, challenge_type, directory_url, domains, email, enabled, renew_before, storage_path"},
	{"security.tls.server.mtls.enable", `"security":{"tls":{"server":{"mtls":{"enable":true}}}}`,
		"allowed_client_cns, client_ca_files, client_cert_optional, enabled"},
	{"security.tls.client.ca_file", `"security":{"tls":{"client":{"ca_file":"a"}}}`,
		"acme, ca_files, insecure_skip_verify, min_version, mode, mtls"},
	{"security.tls.client.mtls.enable", `"security":{"tls":{"client":{"mtls":{"enable":true}}}}`,
		"cert_file, enabled, key_file"},
	{"model_registry.endpoint", `"model_registry":{"endpoint":{}}`, "capabilities, defaults, endpoints"},
	{"model_registry.endpoints.e._comment", `"model_registry":{"endpoints":{"e":{"_comment":null}}}`,
		"api_key_env, dimensions, disable_keepalives, idle_conn_timeout, input_price_per_1m_tokens, max_concurrent, " +
			"max_output_tokens, max_tokens, model, options, output_price_per_1m_tokens, provider, query_prefix, " +
			"reasoning_effort, request_timeout, requests_per_minute, response_header_timeout, stream, supports_tools, " +
			"tool_format, url, wire_backend"},
	{"model_registry.capabilities.c.prefered", `"model_registry":{"capabilities":{"c":{"prefered":["e"]}}}`,
		"description, fallback, preferred, requires_tools, timeout"},
	{"model_registry.defaults.modle", `"model_registry":{"defaults":{"modle":"e"}}`, "capability, model"},
}

// TestLoad_RefusesUndeclaredKeys: a key Config does not declare at the top level
// or inside a section SemEngine reads fails the load. One error names every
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
		{"several entries",
			`{"platform":{"org":"acme","id":"p1"},"streams":{"S":{"max_byte":1}},"components":{"x":{"confg":{}}},` +
				`"model_registry":{"endpoint":{}}}`,
			"config keys not declared: components.x.confg, model_registry.endpoint, streams.S.max_byte. " +
				"Declared in components.x: config, enabled, name, type. " +
				"Declared in model_registry: capabilities, defaults, endpoints. " +
				"Declared in streams.S: discard, duplicates, max_age, max_bytes, replicas, retention, storage, " +
				"subjects." + correct},
	}
	for _, entry := range undeclaredEntryKeys {
		cases = append(cases, struct{ name, document, want string }{entry.key,
			`{"platform":{"org":"acme","id":"p1"},` + entry.section + `}`,
			"config keys not declared: " + entry.key + ". Declared in " + entry.key[:strings.LastIndex(entry.key, ".")] +
				": " + entry.declared + "." + correct})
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

// refusedNATSValues are values of the bucket key nats that Start and the watch
// refuse, with a part of the error. They are written as bytes: a Go map cannot
// repeat a key.
var refusedNATSValues = []struct{ name, value, want string }{
	{"undeclared", `{"urls":["nats://new.invalid:14222"],"extra":1}`, "config keys not declared: nats.extra."},
	{"undeclared in jetstream", `{"jetstream":{"extra":1}}`, "config keys not declared: nats.jetstream.extra."},
	{"unapplied", `{"urls":["nats://new.invalid:14222"],"token":"x"}`, "nats.token"},
	{"another letter case", `{"URLS":["nats://new.invalid:14222"]}`, "config key nats.URLS must be written nats.urls"},
	{"undeclared number no float64 holds", `{"extra":1e400}`, "config keys not declared: nats.extra."},
	{"the same in jetstream", `{"jetstream":{"extra":1e400}}`, "config keys not declared: nats.jetstream.extra."},
	{"repeated section with a refused last value", `{"jetstream":{},"jetstream":{"MAX_MEMORY":123}}`,
		"config key nats.jetstream.MAX_MEMORY must be written nats.jetstream.max_memory"},
	{"data after the value", `{"urls":["nats://new.invalid:14222"]} {}`, "parse nats config"},
}

// appliedNATSValues are values of the bucket key nats that are applied, with what
// they make of priorNATS: a setting the value leaves out keeps its value, and
// urls always do.
var appliedNATSValues = []struct {
	name, value string
	want        NATSConfig
}{
	{"repeated section with a refused first value", `{"jetstream":{"MAX_MEMORY":123},"jetstream":{}}`, priorNATS()},
	{"repeated section with declared keys", `{"jetstream":{"max_memory":123},"jetstream":{"enabled":true}}`,
		NATSConfig{URLs: priorNATS().URLs, JetStream: JetStreamConfig{Enabled: true, MaxMemory: 7}}},
	{"integer no float64 holds", `{"jetstream":{"max_memory":9007199254740993}}`,
		NATSConfig{URLs: priorNATS().URLs, JetStream: JetStreamConfig{MaxMemory: 9007199254740993}}},
	{"null", `null`, priorNATS()},
	{"null section", `{"jetstream":null}`, priorNATS()},
	{"null urls", `{"urls":null}`, priorNATS()},
	{"empty urls", `{"urls":[]}`, priorNATS()},
	{"other urls", `{"urls":["nats://user:hidden@other.invalid:14222"],"jetstream":{"max_memory":123}}`,
		NATSConfig{URLs: priorNATS().URLs, JetStream: JetStreamConfig{MaxMemory: 123}}},
}

// priorNATS is the nats section before a stored value is applied.
func priorNATS() NATSConfig {
	return NATSConfig{URLs: []string{"nats://prior.invalid:14222"}, JetStream: JetStreamConfig{MaxMemory: 7}}
}

// TestUpdateConfigRefusesUndeclaredNATSKey: a nats value the watch delivers with
// a key a document's nats section may not set is logged as an error naming the
// key, and none of it is applied. The log does not offer raising the file's
// version, which repairs a failed Start only.
func TestUpdateConfigRefusesUndeclaredNATSKey(t *testing.T) {
	for _, tc := range refusedNATSValues {
		t.Run(tc.name, func(t *testing.T) {
			cm, log := newNATSUpdateManager(t)

			cm.handleUpdate("nats", []byte(tc.value), 1)

			assert.Equal(t, priorNATS(), cm.GetConfig().Get().NATS)
			assert.Contains(t, log.String(), "level=ERROR")
			assert.Contains(t, log.String(), tc.want)
			assert.NotContains(t, log.String(), "version")
		})
	}
}

// TestUpdateConfigAppliesTheCheckedNATSValue: what the watch applies is the value
// it checked, so a section written twice counts with its last value only, and an
// integer arrives as written.
func TestUpdateConfigAppliesTheCheckedNATSValue(t *testing.T) {
	for _, tc := range appliedNATSValues {
		t.Run(tc.name, func(t *testing.T) {
			cm, log := newNATSUpdateManager(t)

			cm.handleUpdate("nats", []byte(tc.value), 1)

			assert.Equal(t, tc.want, cm.GetConfig().Get().NATS)
			assert.NotContains(t, log.String(), "level=ERROR")
			assertStoredURLsWarning(t, log.String(), cm.bucketName, strings.Contains(tc.value, `"urls"`))
		})
	}
}

// assertStoredURLsWarning checks that log warns about stored server URLs exactly when want says so,
// naming the bucket and the key and no part of a URL.
func assertStoredURLsWarning(t *testing.T, log, bucket string, want bool) {
	t.Helper()
	if !want {
		assert.NotContains(t, log, "server URLs")
		return
	}
	assert.Regexp(t, `level=WARN msg="[^"]*server URLs[^"]*" key=nats bucket=`+regexp.QuoteMeta(bucket)+`\n`, log)
	assert.NotContains(t, log, "hidden")
	assert.NotContains(t, log, ".invalid")
	assert.NotContains(t, log, configLockedMark, "a log handler that reads the configuration would wait forever")
}

// configLockedMark is what lockCheckingLogger adds to a warning logged while the configuration is locked.
const configLockedMark = "while the configuration was locked"

// lockCheckingLogger returns a logger that writes to log and marks a warning about stored server URLs
// that is logged while the Manager's configuration is locked. It tries the lock instead of calling
// Get, so a wrong Manager fails the test and does not hang it. Only that warning is checked: when it
// is logged nothing else changes the configuration, which other records do not promise.
func lockCheckingLogger(log *bytes.Buffer, manager func() *Manager) *slog.Logger {
	return slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
		if attr.Key != slog.MessageKey || !strings.Contains(attr.Value.String(), "server URLs") {
			return attr
		}
		lock := &manager().config.mu
		if !lock.TryRLock() {
			return slog.String(attr.Key, attr.Value.String()+" "+configLockedMark)
		}
		lock.RUnlock()
		return attr
	}}))
}

func newNATSUpdateManager(t *testing.T) (*Manager, *bytes.Buffer) {
	t.Helper()
	log := &bytes.Buffer{}
	cm := newReconcileTestManager()
	cm.bucketName = "semengine_config_acme_dep"
	cm.logger = lockCheckingLogger(log, func() *Manager { return cm })
	require.NoError(t, cm.config.Mutate(func(cfg *Config) error {
		cfg.NATS = priorNATS()
		return nil
	}))
	return cm, log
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

// TestLoad_LeavesFreeFormValuesUnchecked: a component's config and an endpoint's
// options belong to the component and the provider, so a key SemEngine does not
// know loads there. The config stays raw JSON, with each number as written.
func TestLoad_LeavesFreeFormValuesUnchecked(t *testing.T) {
	const config = `{"unknown":{"Enabled":1e400},"serial":9007199254740993}`
	for _, path := range loadPaths {
		t.Run(path.name, func(t *testing.T) {
			cfg, err := path.load(t, `{"platform":{"org":"acme","id":"p1"},`+
				`"components":{"x":{"type":"input","name":"udp","config":`+config+`}},`+
				`"model_registry":{"endpoints":{"e":{"options":{"unknown":{"Model":"m"}}}}}}`)
			require.NoError(t, err)
			assertSameJSON(t, config, cfg.Components["x"].Config)
			assert.Equal(t, map[string]any{"unknown": map[string]any{"Model": "m"}},
				cfg.ModelRegistry.Endpoints["e"].Options)
		})
	}
}

// TestClosedTypesCoverConfig: every struct a document is decoded into is closed,
// or is a service entry, which refuses unknown keys in its own decoder. A new
// nested type left off the list would have its misspelt keys ignored.
func TestClosedTypesCoverConfig(t *testing.T) {
	reached := map[reflect.Type]bool{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		switch t.Kind() {
		case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Array:
			walk(t.Elem())
		case reflect.Struct:
			if reached[t] {
				return
			}
			reached[t] = true
			for i := range t.NumField() {
				walk(t.Field(i).Type)
			}
		}
	}
	walk(reflect.TypeFor[Config]())
	require.True(t, reached[reflect.TypeFor[types.ServiceConfig]()], "the walk enters map values")
	delete(reached, reflect.TypeFor[types.ServiceConfig]())

	assert.ElementsMatch(t, slices.Collect(maps.Keys(reached)), closedTypes)
}

// registryEndpoints is a registry's endpoints section that passes validation, so
// that a refused registry value is refused for its key alone.
const registryEndpoints = `"endpoints":{"e":{"provider":"ollama","model":"m","max_tokens":7}}`

// storedRegistry is the registry with registryEndpoints and e as its default.
func storedRegistry() *model.Registry {
	return &model.Registry{
		Endpoints: map[string]*model.EndpointConfig{"e": {Provider: "ollama", Model: "m", MaxTokens: 7}},
		Defaults:  model.DefaultsConfig{Model: "e"},
	}
}

// refusedStoredValues are values of the bucket keys services.metrics,
// components.udp and model_registry that Start and the watch refuse, with a part of the error. Each
// would pass validation without the fault it names.
var refusedStoredValues = []struct{ name, key, value, want string }{
	{"service in another letter case", "services.metrics", `{"Enabled":true}`,
		"config key services.metrics.Enabled must be written services.metrics.enabled"},
	{"service config key in another letter case", "services.metrics", `{"enabled":true,"CONFIG":{}}`,
		"config key services.metrics.CONFIG must be written services.metrics.config"},
	{"service with an undeclared key", "services.metrics", `{"enabled":true,"enable":true}`, "decode service config: json: unknown field"},
	{"data after a service", "services.metrics", `{"enabled":true} {}`, "parse services.metrics config"},
	{"component", "components.udp", `{"type":"input","name":"new","enabled":true,"confg":{}}`,
		"config keys not declared: components.udp.confg. Declared in components.udp: config, enabled, name, type."},
	{"component in another letter case", "components.udp", `{"type":"input","name":"new","Enabled":true}`,
		"config key components.udp.Enabled must be written components.udp.enabled"},
	{"component number no float64 holds", "components.udp", `{"type":"input","name":"new","extra":1e400}`,
		"config keys not declared: components.udp.extra."},
	{"data after a component", "components.udp", `{"type":"input","name":"new"} {}`, "parse components.udp config"},
	{"registry", "model_registry", `{"endpoint":{},"defaults":{"model":"e"},` + registryEndpoints + `}`,
		"config keys not declared: model_registry.endpoint."},
	{"registry endpoint", "model_registry",
		`{"endpoints":{"e":{"provider":"ollama","model":"m","max_tokens":7,"modle":"m"}},"defaults":{"model":"e"}}`,
		"config keys not declared: model_registry.endpoints.e.modle."},
	{"registry in another letter case", "model_registry", `{"Defaults":{"model":"e"},` + registryEndpoints + `}`,
		"config key model_registry.Defaults must be written model_registry.defaults"},
	{"registry number no float64 holds", "model_registry",
		`{"extra":1e400,"defaults":{"model":"e"},` + registryEndpoints + `}`,
		"config keys not declared: model_registry.extra."},
	{"repeated registry section with a refused last value", "model_registry",
		`{` + registryEndpoints + `,"defaults":{"model":"e"},"defaults":{"modle":"e"}}`,
		"config keys not declared: model_registry.defaults.modle."},
	// A float64 would round this fraction to 1, which an int field of any size accepts.
	{"registry fraction in an integer field", "model_registry",
		`{"endpoints":{"e":{"provider":"ollama","model":"m","max_tokens":1.0000000000000001}},"defaults":{"model":"e"}}`,
		"parse model_registry config: json: cannot unmarshal number 1.0000000000000001"},
	{"data after a registry", "model_registry", `{"defaults":{"model":"e"},` + registryEndpoints + `} {}`,
		"parse model_registry config"},
}

// appliedStoredValue is one bucket value and what it decodes to, in the field
// its key names.
type appliedStoredValue struct {
	name, key, value string
	service          types.ServiceConfig
	component        types.ComponentConfig
	registry         *model.Registry
}

// appliedStoredValues are values of the same keys that are applied, with what
// they decode to. A section written twice counts with its last value only.
var appliedStoredValues = []appliedStoredValue{
	{name: "service with free-form config", key: "services.metrics",
		value: `{"enabled":true,"config":{"Any":1e400,"serial":9007199254740993}}`,
		service: types.ServiceConfig{Enabled: true,
			Config: json.RawMessage(`{"Any":1e400,"serial":9007199254740993}`)}},
	{name: "service the engine wrote with no config", key: "services.metrics", value: `{"enabled":true,"config":null}`,
		service: types.ServiceConfig{Enabled: true, Config: json.RawMessage(`null`)}},
	// Decoding the stored bytes would keep true: a null leaves a bool field as it is.
	{name: "service with repeated keys", key: "services.metrics",
		value:   `{"enabled":true,"config":{"a":1},"enabled":null,"config":{"b":2}}`,
		service: types.ServiceConfig{Enabled: false, Config: json.RawMessage(`{"b":2}`)}},
	{name: "component with free-form config", key: "components.udp",
		value: `{"type":"input","name":"new","enabled":true,"config":{"Any":1e400,"serial":9007199254740993}}`,
		component: types.ComponentConfig{Type: "input", Name: "new", Enabled: true,
			Config: json.RawMessage(`{"Any":1e400,"serial":9007199254740993}`)}},
	{name: "component with a repeated config", key: "components.udp",
		value:     `{"type":"input","name":"new","config":{"a":1},"config":{"b":2}}`,
		component: types.ComponentConfig{Type: "input", Name: "new", Config: json.RawMessage(`{"b":2}`)}},
	{name: "repeated registry section with a refused first value", key: "model_registry",
		value:    `{` + registryEndpoints + `,"defaults":{"CAPABILITY":"old"},"defaults":{"model":"e"}}`,
		registry: storedRegistry()},
	{name: "repeated registry section with declared keys", key: "model_registry",
		value:    `{` + registryEndpoints + `,"defaults":{"capability":"old"},"defaults":{"model":"e"}}`,
		registry: storedRegistry()},
}

// priorEntries sets the service, the component and the registry a stored value would replace.
func priorEntries(cfg *Config) {
	cfg.Services = types.ServiceConfigs{"metrics": {Config: json.RawMessage(`{"prior":true}`)}}
	cfg.Components = ComponentConfigs{"udp": {Type: "input", Name: "prior", Enabled: true, Config: json.RawMessage(`{}`)}}
	cfg.ModelRegistry = &model.Registry{
		Endpoints: map[string]*model.EndpointConfig{"prior": {Provider: "ollama", Model: "m", MaxTokens: 7}},
		Defaults:  model.DefaultsConfig{Model: "prior"},
	}
}

// TestUpdateConfigRefusesUndeclaredKey: a service, component or model registry value the
// watch delivers with a key a document may not set there is logged as an error
// naming the key, and none of it is applied.
func TestUpdateConfigRefusesUndeclaredKey(t *testing.T) {
	for _, tc := range refusedStoredValues {
		t.Run(tc.name, func(t *testing.T) {
			cm, log := newEntryUpdateManager(t)
			before := cm.GetConfig().Get()

			cm.handleUpdate(tc.key, []byte(tc.value), 1)

			assert.Equal(t, before, cm.GetConfig().Get())
			assert.Contains(t, log.String(), "level=ERROR")
			assert.Contains(t, log.String(), tc.want)
			assert.NotContains(t, log.String(), "version")
		})
	}
}

// TestUpdateConfigAppliesTheCheckedValue: what the watch applies is the value it
// checked, with each number as written, and an empty value still deletes.
func TestUpdateConfigAppliesTheCheckedValue(t *testing.T) {
	for _, tc := range appliedStoredValues {
		t.Run(tc.name, func(t *testing.T) {
			cm, log := newEntryUpdateManager(t)

			cm.handleUpdate(tc.key, []byte(tc.value), 1)

			assertStoredValueApplied(t, tc, cm.GetConfig().Get())
			assert.NotContains(t, log.String(), "level=ERROR")
		})
	}
	t.Run("empty values delete", func(t *testing.T) {
		cm, log := newEntryUpdateManager(t)

		cm.handleUpdate("components.udp", nil, 1)
		cm.handleUpdate("model_registry", nil, 2)
		cm.handleUpdate("services.metrics", nil, 3)

		assert.Empty(t, cm.GetConfig().Get().Services)
		assert.Empty(t, cm.GetConfig().Get().Components)
		assert.Nil(t, cm.GetConfig().Get().ModelRegistry)
		assert.NotContains(t, log.String(), "level=ERROR")
	})
}

func assertStoredValueApplied(t *testing.T, want appliedStoredValue, got *Config) {
	t.Helper()
	switch want.key {
	case "model_registry":
		assert.Equal(t, want.registry, got.ModelRegistry)
	case "services.metrics":
		applied := got.Services["metrics"]
		assertSameJSON(t, string(want.service.Config), applied.Config)
		assert.Equal(t, want.service.Enabled, applied.Enabled)
	default:
		component, applied := want.component, got.Components["udp"]
		assertSameJSON(t, string(component.Config), applied.Config)
		component.Config, applied.Config = nil, nil
		assert.Equal(t, component, applied)
	}
}

func newEntryUpdateManager(t *testing.T) (*Manager, *bytes.Buffer) {
	t.Helper()
	log := &bytes.Buffer{}
	cm := newReconcileTestManager()
	cm.logger = slog.New(slog.NewTextHandler(log, nil))
	require.NoError(t, cm.config.Mutate(func(cfg *Config) error {
		priorEntries(cfg)
		return nil
	}))
	return cm, log
}
