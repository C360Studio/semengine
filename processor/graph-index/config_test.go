package graphindex

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// createFromJSON builds graph-index through CreateGraphIndex from raw, as a composition
// root would, with a NATS client that is never connected: construction opens no
// connection.
func createFromJSON(t *testing.T, raw string) (*Component, error) {
	t.Helper()
	client, err := natsclient.NewClient("")
	if err != nil {
		t.Fatalf("natsclient.NewClient: %v", err)
	}
	built, err := CreateGraphIndex(json.RawMessage(raw), component.Dependencies{NATSClient: client})
	if err != nil {
		return nil, err
	}
	return built.(*Component), nil
}

// defaultConfigWith is DefaultConfig marshalled to JSON with key set to value.
func defaultConfigWith(t *testing.T, key string, value any) string {
	t.Helper()
	raw, err := json.Marshal(DefaultConfig())
	if err != nil {
		t.Fatalf("marshal default config: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("unmarshal default config: %v", err)
	}
	fields[key] = value
	out, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal config with %s: %v", key, err)
	}
	return string(out)
}

// TestUnknownConfigKeyIsRefused: a configuration carrying a key graph-index does not
// define is refused at construction, naming the key; the same configuration without it
// builds (graph-index spec, "A configuration carrying batch_size"). The keys are
// batch_size, which nothing reads, and a misspelling.
func TestUnknownConfigKeyIsRefused(t *testing.T) {
	raw, err := json.Marshal(DefaultConfig())
	if err != nil {
		t.Fatalf("marshal default config: %v", err)
	}
	if _, err := createFromJSON(t, string(raw)); err != nil {
		t.Fatalf("CreateGraphIndex with the default config: %v", err)
	}

	for key, value := range map[string]any{"batch_size": 50, "worker": 2} {
		t.Run(key, func(t *testing.T) {
			_, err := createFromJSON(t, defaultConfigWith(t, key, value))
			if err == nil {
				t.Fatalf("CreateGraphIndex accepted a config with the unknown key %s", key)
			}
			if !strings.Contains(err.Error(), `"`+key+`"`) {
				t.Fatalf("CreateGraphIndex error does not name the unknown key %s: %v", key, err)
			}
			if _, err := DeclarePorts(json.RawMessage(defaultConfigWith(t, key, value)), "graph-index"); err == nil {
				t.Fatalf("DeclarePorts accepted a config with the unknown key %s", key)
			}
		})
	}
}

// TestConfigRefusesKeyInAnotherCase: a top-level key that matches one of graph-index's only in letter case is refused
// at construction and at port declaration, naming both spellings, rather than decoded into the field.
func TestConfigRefusesKeyInAnotherCase(t *testing.T) {
	raw := `{"Workers": 2}`
	if _, err := createFromJSON(t, raw); !errs.IsInvalid(err) ||
		!strings.Contains(err.Error(), "Workers") || !strings.Contains(err.Error(), "workers") {
		t.Fatalf("CreateGraphIndex(%s) = %v, want an invalid error naming Workers and workers", raw, err)
	}
	if _, err := DeclarePorts(json.RawMessage(raw), ""); !errs.IsInvalid(err) ||
		!strings.Contains(err.Error(), "Workers") || !strings.Contains(err.Error(), "workers") {
		t.Fatalf("DeclarePorts(%s) = %v, want an invalid error naming Workers and workers", raw, err)
	}
}

// TestConfigRefusesDataAfterTheObject: strict decoding keeps json.Unmarshal's refusal of
// anything after the configuration object.
func TestConfigRefusesDataAfterTheObject(t *testing.T) {
	if _, err := createFromJSON(t, `{"workers": 2} {"workers": 3}`); err == nil {
		t.Fatal("CreateGraphIndex accepted data after the configuration object")
	}
	if _, err := createFromJSON(t, `{invalid json}`); err == nil {
		t.Fatal("CreateGraphIndex accepted malformed JSON")
	}
}

// TestConfigWorkersZeroMeansOneLane: "workers": 0 builds and runs one lane, the default
// semsource relies on (graph-index spec, "workers 0"); an absent key is the same.
func TestConfigWorkersZeroMeansOneLane(t *testing.T) {
	for name, raw := range map[string]string{
		"zero":   `{"workers": 0}`,
		"absent": `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, err := createFromJSON(t, raw)
			if err != nil {
				t.Fatalf("CreateGraphIndex(%s): %v", raw, err)
			}
			if c.config.Workers != 1 {
				t.Fatalf("CreateGraphIndex(%s) lanes = %d, want 1", raw, c.config.Workers)
			}
		})
	}
}

// TestConfigWorkersRange: workers other than 0 is the lane count, 1 to 16; outside that
// range construction fails as invalid configuration.
func TestConfigWorkersRange(t *testing.T) {
	for _, workers := range []int{1, 7, 16} {
		c, err := createFromJSON(t, defaultConfigWith(t, "workers", workers))
		if err != nil {
			t.Fatalf("CreateGraphIndex with workers %d: %v", workers, err)
		}
		if c.config.Workers != workers {
			t.Fatalf("CreateGraphIndex with workers %d: lanes = %d", workers, c.config.Workers)
		}
	}
	for _, workers := range []int{-1, 17} {
		_, err := createFromJSON(t, defaultConfigWith(t, "workers", workers))
		if err == nil {
			t.Fatalf("CreateGraphIndex accepted workers %d", workers)
		}
		var classified *errs.ClassifiedError
		if !errors.As(err, &classified) || classified.Class != errs.ErrorInvalid {
			t.Fatalf("CreateGraphIndex with workers %d: error is not classified invalid: %v", workers, err)
		}
	}
}

// TestConfigDefaults: an unset startup wait stays zero, which the follower reads as its
// default (graph/follower's TestStartupWaitDefaults), coalescing is off, and each set value
// is kept.
func TestConfigDefaults(t *testing.T) {
	c, err := createFromJSON(t, `{}`)
	if err != nil {
		t.Fatalf("CreateGraphIndex({}): %v", err)
	}
	if c.config.StartupAttempts != 0 || c.config.StartupInterval != 0 || c.config.CoalesceMs != 0 {
		t.Fatalf("defaults: startup_attempts %d, startup_interval_ms %d, coalesce_ms %d; want 0, 0, 0",
			c.config.StartupAttempts, c.config.StartupInterval, c.config.CoalesceMs)
	}

	c, err = createFromJSON(t, `{"startup_attempts": 3, "startup_interval_ms": 20, "coalesce_ms": 15}`)
	if err != nil {
		t.Fatalf("CreateGraphIndex with set values: %v", err)
	}
	if c.config.StartupAttempts != 3 || c.config.StartupInterval != 20 || c.config.CoalesceMs != 15 {
		t.Fatalf("set values: startup_attempts %d, startup_interval_ms %d, coalesce_ms %d; want 3, 20, 15",
			c.config.StartupAttempts, c.config.StartupInterval, c.config.CoalesceMs)
	}
}

// ownedBuckets are the catalog buckets graph-index alone writes (component-registration spec,
// "Each owner's buckets"), in declaration order.
var ownedBuckets = []string{
	graph.BucketOutgoingIndex, graph.BucketIncomingIndex, graph.BucketAliasIndex,
	graph.BucketPredicateIndex, graph.BucketNameIndex, graph.BucketGraphIndexRecords,
}

// kvWriteBuckets returns the bucket of each port config, failing the test on one that is not
// a kv-write.
func kvWriteBuckets(t *testing.T, configs ...component.Portable) []string {
	t.Helper()
	buckets := make([]string, 0, len(configs))
	for _, config := range configs {
		write, ok := config.(component.KVWritePort)
		if !ok {
			t.Fatalf("output %+v is %T, want a kv-write", config, config)
		}
		buckets = append(buckets, write.Bucket)
	}
	return buckets
}

// TestDeclarePortsOwnedBuckets: graph-index declares a kv-write output on each bucket it alone
// writes, and no other output, whatever the configuration says: the default configuration
// and one whose ports block holds only an input declare the same six, and the built
// component reports what DeclarePorts predicts.
func TestDeclarePortsOwnedBuckets(t *testing.T) {
	inputOnly := defaultConfigWith(t, "ports", map[string]any{"inputs": []component.PortDefinition{
		{Name: "states", Config: component.KVWatchPort{Bucket: graph.BucketEntityStates}},
	}})
	for _, raw := range []string{`{}`, inputOnly} {
		t.Run(raw, func(t *testing.T) {
			declared, err := DeclarePorts(json.RawMessage(raw), "")
			if err != nil {
				t.Fatalf("DeclarePorts(%s): %v", raw, err)
			}
			var configs []component.Portable
			for _, definition := range declared.Outputs {
				configs = append(configs, definition.Config)
			}
			if got := kvWriteBuckets(t, configs...); !slices.Equal(got, ownedBuckets) {
				t.Fatalf("DeclarePorts(%s) outputs on %v, want %v", raw, got, ownedBuckets)
			}
			c, err := createFromJSON(t, raw)
			if err != nil {
				t.Fatalf("CreateGraphIndex(%s): %v", raw, err)
			}
			configs = configs[:0]
			for _, port := range c.OutputPorts() {
				configs = append(configs, port.Config)
			}
			if got := kvWriteBuckets(t, configs...); !slices.Equal(got, ownedBuckets) {
				t.Fatalf("CreateGraphIndex(%s) OutputPorts on %v, want %v", raw, got, ownedBuckets)
			}
		})
	}
}

// TestConfigRefusesOutputs: a configuration that lists outputs is refused by construction and
// by port declaration, naming the remedy, whether it lists graph-index's own buckets (as
// configurations once had to), another component's bucket, or something else.
func TestConfigRefusesOutputs(t *testing.T) {
	entityWatch := []component.PortDefinition{
		{Name: "entity_watch", Config: component.KVWatchPort{Bucket: graph.BucketEntityStates}},
	}
	cases := map[string][]component.PortDefinition{
		"its own four buckets": {
			{Name: "outgoing_index", Config: component.KVWritePort{Bucket: graph.BucketOutgoingIndex}},
			{Name: "incoming_index", Config: component.KVWritePort{Bucket: graph.BucketIncomingIndex}},
			{Name: "alias_index", Config: component.KVWritePort{Bucket: graph.BucketAliasIndex}},
			{Name: "predicate_index", Config: component.KVWritePort{Bucket: graph.BucketPredicateIndex}},
		},
		"another owner's bucket": {{Name: "entities", Config: component.KVWritePort{Bucket: graph.BucketEntityStates}}},
		"not a kv-write":         {{Name: "events", Config: component.NATSPort{Subject: "graph.index.events"}}},
	}
	for name, outputs := range cases {
		t.Run(name, func(t *testing.T) {
			raw := defaultConfigWith(t, "ports", map[string]any{"inputs": entityWatch, "outputs": outputs})
			if c, err := createFromJSON(t, raw); err == nil {
				t.Fatalf("CreateGraphIndex(%s) built with outputs %+v, want the outputs refused", raw, c.OutputPorts())
			} else if !errs.IsInvalid(err) || !strings.Contains(err.Error(), "remove ports.outputs") {
				t.Fatalf("CreateGraphIndex(%s) = %v, want an invalid-configuration error naming the remedy", raw, err)
			}
			if ports, err := DeclarePorts(json.RawMessage(raw), ""); err == nil {
				t.Fatalf("DeclarePorts(%s) declared %+v, want the outputs refused", raw, ports.Outputs)
			} else if !errs.IsInvalid(err) || !strings.Contains(err.Error(), "remove ports.outputs") {
				t.Fatalf("DeclarePorts(%s) = %v, want an invalid-configuration error naming the remedy", raw, err)
			}
		})
	}
}

// TestDefaultConfigIsValid: DefaultConfig validates, with one lane.
func TestDefaultConfigIsValid(t *testing.T) {
	config := DefaultConfig()
	if err := config.Validate(); err != nil {
		t.Fatalf("DefaultConfig does not validate: %v", err)
	}
	if config.Workers != 1 {
		t.Fatalf("DefaultConfig workers = %d, want 1", config.Workers)
	}
}

// TestConfigWithoutPortsTakesDefaultPorts: a configuration with no ports key builds with
// DefaultConfig's ports.
func TestConfigWithoutPortsTakesDefaultPorts(t *testing.T) {
	for _, raw := range []string{`{}`, `{"workers": 2}`, `{"ports": null}`} {
		t.Run(raw, func(t *testing.T) {
			c, err := createFromJSON(t, raw)
			if err != nil {
				t.Fatalf("CreateGraphIndex(%s): %v, want the default ports", raw, err)
			}
			if len(c.InputPorts()) != 1 || c.InputPorts()[0].Name != "entity_watch" {
				t.Fatalf("CreateGraphIndex(%s) inputs = %+v, want the default entity_watch", raw, c.InputPorts())
			}
		})
	}
}

// TestConfigPresentPortsUsedAsWritten: a ports block that is present is the whole set,
// never merged with the defaults, so an empty inputs list is no inputs and construction
// refuses it.
func TestConfigPresentPortsUsedAsWritten(t *testing.T) {
	// The empty list is spelled out as [] in the JSON, as a consumer would write it.
	raw := defaultConfigWith(t, "ports", map[string]any{"inputs": []any{}})
	c, err := createFromJSON(t, raw)
	if err == nil {
		t.Fatalf("CreateGraphIndex(%s) built with inputs %+v, want only the configured ports, refused", raw, c.InputPorts())
	}
	if want := "an input port watching every " + graph.BucketEntityStates; !errs.IsInvalid(err) || !strings.Contains(err.Error(), want) {
		t.Fatalf("CreateGraphIndex(%s) = %v, want an invalid-configuration error naming %q", raw, err, want)
	}
}

// TestConfigRefusesInputsTheFollowerDoesNotRead: graph-index reads one source, a watch of
// every key of ENTITY_STATES with no history (the follower's WatchAll). An input port that
// declares anything else is refused by construction and by port declaration, naming the
// port, so a composition never advertises a feed graph-index does not read. A watch of
// ENTITY_STATES under another port name is still used as written.
func TestConfigRefusesInputsTheFollowerDoesNotRead(t *testing.T) {
	renamed := []component.PortDefinition{
		{Name: "states", Config: component.KVWatchPort{Bucket: graph.BucketEntityStates}},
	}
	raw := defaultConfigWith(t, "ports", map[string]any{"inputs": renamed})
	if _, err := createFromJSON(t, raw); err != nil {
		t.Fatalf("CreateGraphIndex(%s) refused a watch of %s: %v", raw, graph.BucketEntityStates, err)
	}

	cases := map[string]component.Portable{
		"another bucket": component.KVWatchPort{Bucket: "OTHER_STATES"},
		"a key filter":   component.KVWatchPort{Bucket: graph.BucketEntityStates, Keys: []string{"c360.*.>"}},
		"history":        component.KVWatchPort{Bucket: graph.BucketEntityStates, History: true},
		"a KV read":      component.KVReadPort{Bucket: graph.BucketEntityStates},
		"a NATS subject": component.NATSPort{Subject: "graph.ingest.events"},
		// Beside the default watch: the follower reads one feed, so a second watch advertises one nothing reads.
		"a second full watch": component.KVWatchPort{Bucket: graph.BucketEntityStates},
	}
	watch := component.PortDefinition{Name: "entity_watch", Config: component.KVWatchPort{Bucket: graph.BucketEntityStates}}
	for name, portConfig := range cases {
		t.Run(name, func(t *testing.T) {
			inputs := []component.PortDefinition{{Name: "unread_feed", Config: portConfig}}
			if name == "a second full watch" {
				inputs = append([]component.PortDefinition{watch}, inputs...)
			}
			raw := defaultConfigWith(t, "ports", map[string]any{"inputs": inputs})
			if c, err := createFromJSON(t, raw); err == nil {
				t.Fatalf("CreateGraphIndex(%s) built advertising %+v, though the follower reads only a full watch of %s",
					raw, c.InputPorts(), graph.BucketEntityStates)
			} else if !errs.IsInvalid(err) || !strings.Contains(err.Error(), `"unread_feed"`) {
				t.Fatalf("CreateGraphIndex(%s) = %v, want an invalid-configuration error naming the port", raw, err)
			}
			if ports, err := DeclarePorts(json.RawMessage(raw), ""); err == nil {
				t.Fatalf("DeclarePorts(%s) declared %+v, want the input refused", raw, ports.Inputs)
			} else if !errs.IsInvalid(err) || !strings.Contains(err.Error(), `"unread_feed"`) {
				t.Fatalf("DeclarePorts(%s) = %v, want an invalid-configuration error naming the port", raw, err)
			}
		})
	}
}

// TestConfigPortsKeysKeepTheirDecoder: the letter-case check stops at the ports block, which decodes itself, so a
// key inside it in another letter case is matched by that decoder as before: the default configuration with
// "Inputs" for "inputs" builds and declares the default input.
func TestConfigPortsKeysKeepTheirDecoder(t *testing.T) {
	raw, err := json.Marshal(DefaultConfig())
	if err != nil {
		t.Fatalf("marshal default config: %v", err)
	}
	if !strings.Contains(string(raw), `"inputs"`) {
		t.Fatalf("default config %s has no inputs key to respell", raw)
	}
	respelled := strings.Replace(string(raw), `"inputs"`, `"Inputs"`, 1)
	if _, err := createFromJSON(t, respelled); err != nil {
		t.Fatalf("build(%s) = %v, want the ports block's own decoder to match Inputs", respelled, err)
	}
	ports, err := DeclarePorts(json.RawMessage(respelled), "")
	if err != nil {
		t.Fatalf("DeclarePorts(%s) = %v, want the ports block's own decoder to match Inputs", respelled, err)
	}
	if len(ports.Inputs) == 0 || ports.Inputs[0].Name != "entity_watch" {
		t.Fatalf("DeclarePorts(%s) inputs = %+v, want the default entity_watch first", respelled, ports.Inputs)
	}
}

// TestConfigRefusesNegativeStartupWait: a negative startup_attempts or startup_interval_ms is
// refused at construction, class invalid and naming the key, rather than at Start.
func TestConfigRefusesNegativeStartupWait(t *testing.T) {
	for _, key := range []string{"startup_attempts", "startup_interval_ms"} {
		t.Run(key, func(t *testing.T) {
			_, err := createFromJSON(t, defaultConfigWith(t, key, -1))
			if err == nil {
				t.Fatalf("CreateGraphIndex accepted %s -1", key)
			}
			if !errs.IsInvalid(err) || !strings.Contains(err.Error(), key) {
				t.Fatalf("CreateGraphIndex error %v: want class invalid, naming %s", err, key)
			}
		})
	}
}
