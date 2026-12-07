package graphingest

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
)

// A configuration with no ports key takes DefaultConfig's ports; a ports block that is
// present is used as written, with no merge; Validate only checks, and the ingest-lane
// clamp is ApplyDefaults'.

// createFromJSON builds graph-ingest through CreateGraphIngest from raw, as a
// composition root would.
func createFromJSON(t *testing.T, raw string) (*Component, error) {
	t.Helper()
	natsClient, err := natsclient.NewClient("")
	if err != nil {
		t.Fatalf("natsclient.NewClient: %v", err)
	}
	built, err := CreateGraphIngest(json.RawMessage(raw), testDependencies(t, natsClient))
	if err != nil {
		return nil, err
	}
	return built.(*Component), nil
}

func portNames(ports []component.Port) []string {
	names := make([]string, 0, len(ports))
	for _, port := range ports {
		names = append(names, port.Name)
	}
	return names
}

// TestConfigWithoutPortsTakesDefaultPorts: a configuration that omits ports builds
// with DefaultConfig's input ports.
func TestConfigWithoutPortsTakesDefaultPorts(t *testing.T) {
	defaults := DefaultConfig()
	for _, raw := range []string{`{}`, `{"enable_hierarchy":true}`, `{"ports":null}`} {
		t.Run(raw, func(t *testing.T) {
			c, err := createFromJSON(t, raw)
			if err != nil {
				t.Fatalf("CreateGraphIngest(%s): %v, want the default ports", raw, err)
			}
			if !reflect.DeepEqual(c.config.Ports, defaults.Ports) {
				t.Fatalf("CreateGraphIngest(%s) ports = %+v, want DefaultConfig's %+v", raw, c.config.Ports, defaults.Ports)
			}
			wantInputs := []string{"entity_stream", "mutations"}
			if got := portNames(c.InputPorts()); !slices.Equal(got, wantInputs) {
				t.Fatalf("CreateGraphIngest(%s) inputs = %v, want %v", raw, got, wantInputs)
			}
		})
	}
}

// TestConfigPresentPortsUsedAsWritten: a ports block that is present is the whole port
// set. One that omits the entity stream builds without it, and an empty one is
// refused, rather than either being filled from the defaults.
func TestConfigPresentPortsUsedAsWritten(t *testing.T) {
	mutationsOnly := `{"ports":{` +
		`"inputs":[{"name":"mutations","required":true,"config":{"kind":"nats-request","subject":"graph.mutation.>",` +
		`"interface":{"type":"semengine.graph.mutation","version":"v1"}}}]}}`
	c, err := createFromJSON(t, mutationsOnly)
	if err != nil {
		t.Fatalf("CreateGraphIngest(mutations-only ports): %v", err)
	}
	if got := portNames(c.InputPorts()); !slices.Equal(got, []string{"mutations"}) {
		t.Fatalf("inputs = %v, want only the configured [mutations]", got)
	}

	if _, err := createFromJSON(t, `{"ports":{}}`); err == nil {
		t.Fatal(`CreateGraphIngest({"ports":{}}) succeeded, want an empty ports block refused as written`)
	}
}

// TestConfigValidateOnlyChecks: Validate leaves the configuration it checks as it was.
func TestConfigValidateOnlyChecks(t *testing.T) {
	config := DefaultConfig()
	config.IngestLanes = -5
	before := DefaultConfig()
	before.IngestLanes = -5

	_ = config.Validate()

	if !reflect.DeepEqual(config, before) {
		t.Fatalf("Validate changed the configuration: got %+v, want %+v", config, before)
	}
}

// TestConfigApplyDefaultsClampsLanes: ApplyDefaults reads 0 as unset (eight lanes),
// keeps a positive count, and clamps a negative one to a single lane.
func TestConfigApplyDefaultsClampsLanes(t *testing.T) {
	for lanes, want := range map[int]int{0: 8, 1: 1, 3: 3, -1: 1, -5: 1} {
		config := Config{IngestLanes: lanes}
		config.ApplyDefaults()
		if config.IngestLanes != want {
			t.Errorf("ApplyDefaults: ingest_lanes %d became %d, want %d", lanes, config.IngestLanes, want)
		}
	}
}

// ownedBuckets are the catalog buckets graph-ingest alone writes (component-registration spec,
// "Each owner's buckets"), in declaration order.
var ownedBuckets = []string{graph.BucketEntityStates, graph.BucketGraphIngestAppliedSeq}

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

// TestDeclarePortsOwnedBuckets: graph-ingest declares a kv-write output on each bucket it alone
// writes, and no other output, whatever the configuration says: the default configuration
// and one whose ports block holds only its mutation input declare the same two, and the built
// component reports what DeclarePorts predicts.
func TestDeclarePortsOwnedBuckets(t *testing.T) {
	mutationsOnly := `{"ports":{` +
		`"inputs":[{"name":"mutations","required":true,"config":{"kind":"nats-request","subject":"graph.mutation.>",` +
		`"interface":{"type":"semengine.graph.mutation","version":"v1"}}}]}}`
	for _, raw := range []string{`{}`, mutationsOnly} {
		t.Run(raw, func(t *testing.T) {
			declared, err := DeclarePorts(json.RawMessage(raw), "graph-ingest")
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
				t.Fatalf("CreateGraphIngest(%s): %v", raw, err)
			}
			configs = configs[:0]
			for _, port := range c.OutputPorts() {
				configs = append(configs, port.Config)
			}
			if got := kvWriteBuckets(t, configs...); !slices.Equal(got, ownedBuckets) {
				t.Fatalf("CreateGraphIngest(%s) OutputPorts on %v, want %v", raw, got, ownedBuckets)
			}
		})
	}
}
