package graphindexspatial

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// createFromJSON builds graph-index-spatial through CreateGraphIndexSpatial from raw, as a
// composition root would, with a NATS client that is never connected: construction opens no
// connection.
func createFromJSON(t *testing.T, raw string) (*Component, error) {
	t.Helper()
	client, err := natsclient.NewClient("")
	if err != nil {
		t.Fatalf("natsclient.NewClient: %v", err)
	}
	built, err := CreateGraphIndexSpatial(json.RawMessage(raw), component.Dependencies{NATSClient: client})
	if err != nil {
		return nil, err
	}
	return built.(*Component), nil
}

// requireRefused fails the test unless raw is refused by CreateGraphIndexSpatial and by
// DeclarePorts, each with an invalid-config error whose text holds every one of want.
func requireRefused(t *testing.T, raw string, want ...string) {
	t.Helper()
	_, created := createFromJSON(t, raw)
	_, declared := DeclarePorts(json.RawMessage(raw), key)
	for what, err := range map[string]error{"CreateGraphIndexSpatial": created, "DeclarePorts": declared} {
		if err == nil {
			t.Fatalf("%s accepted %s", what, raw)
		}
		if !errs.IsInvalid(err) {
			t.Fatalf("%s(%s) = %v; want an invalid-config error", what, raw, err)
		}
		for _, w := range want {
			if !strings.Contains(err.Error(), w) {
				t.Fatalf("%s(%s) = %v; want it to say %q", what, raw, err, w)
			}
		}
	}
}

// portsJSON is a configuration whose ports block holds inputs and outputs as given.
func portsJSON(t *testing.T, inputs, outputs []component.PortDefinition) string {
	t.Helper()
	ports := map[string]any{"inputs": inputs}
	if outputs != nil {
		ports["outputs"] = outputs
	}
	raw, err := json.Marshal(map[string]any{"ports": ports})
	if err != nil {
		t.Fatalf("marshal ports: %v", err)
	}
	return string(raw)
}

// spatialQueries is the queries input as the spec states it, written here rather than read from
// the package, so a change to the package's own definition is seen.
func spatialQueries() component.PortDefinition {
	return component.PortDefinition{
		Name:     "spatial_queries",
		Required: true,
		Config: component.NATSRequestPort{
			Subject:   "graph.spatial.query.*",
			Interface: &component.InterfaceContract{Type: "graph.spatial", Version: "v1"},
		},
	}
}

// TestConfigRefusesUnknownKey: worker count, batch size and cell precision, which configurations
// written for a cell-based spatial index carry and which change nothing this index does, are refused
// at construction and at port declaration, each by name, as is any other key the component does not
// define. The keys it does define build.
func TestConfigRefusesUnknownKey(t *testing.T) {
	for _, k := range []string{"workers", "batch_size", "geohash_precision"} {
		requireRefused(t, `{"`+k+`": 4}`, `"`+k+`"`)
	}
	requireRefused(t, `{"startup_attempts": 2, "startup_intervall_ms": 10}`, `"startup_intervall_ms"`)

	c, err := createFromJSON(t, `{"startup_attempts": 2, "startup_interval_ms": 10}`)
	if err != nil {
		t.Fatalf("CreateGraphIndexSpatial with every scalar key: %v", err)
	}
	if c.config.StartupAttempts != 2 || c.config.StartupInterval != 10 {
		t.Fatalf("config = %+v; want startup_attempts 2 and startup_interval_ms 10", c.config)
	}
}

// TestConfigRefusesKeyInAnotherCase: a top-level key that matches one of the component's only in
// letter case is refused at construction and at port declaration, naming both spellings.
func TestConfigRefusesKeyInAnotherCase(t *testing.T) {
	requireRefused(t, `{"Startup_Attempts": 2}`, "Startup_Attempts", "startup_attempts")
}

// TestConfigRefusesOutputs: the index lives in memory, so a configuration listing an output, a
// kv-write on a SPATIAL_INDEX bucket among them, is refused, saying to remove ports.outputs.
func TestConfigRefusesOutputs(t *testing.T) {
	raw := portsJSON(t, []component.PortDefinition{follower.InputPort(), spatialQueries()},
		[]component.PortDefinition{{Name: "spatial_index", Config: component.KVWritePort{Bucket: "SPATIAL_INDEX"}}})
	requireRefused(t, raw, "remove ports.outputs")
}

// TestConfigRefusesNegativeStartupWait: a negative startup wait is refused naming its key; zero
// takes the follower's default and builds.
func TestConfigRefusesNegativeStartupWait(t *testing.T) {
	requireRefused(t, `{"startup_attempts": -1}`, "startup_attempts")
	requireRefused(t, `{"startup_interval_ms": -1}`, "startup_interval_ms")
	if _, err := createFromJSON(t, `{"startup_attempts": 0, "startup_interval_ms": 0}`); err != nil {
		t.Fatalf("zero startup wait: %v", err)
	}
}

// TestDeclarePortsNoOutputs: the declared ports are the follower's input and the queries input,
// and no output, and they equal the built component's.
func TestDeclarePortsNoOutputs(t *testing.T) {
	declared, err := DeclarePorts(json.RawMessage(`{}`), key)
	if err != nil {
		t.Fatalf("DeclarePorts: %v", err)
	}
	if len(declared.Outputs) != 0 {
		t.Errorf("declared outputs = %+v; want none", declared.Outputs)
	}
	names := make([]string, 0, len(declared.Inputs))
	for _, input := range declared.Inputs {
		names = append(names, input.Name)
	}
	if !reflect.DeepEqual(names, []string{"entity_watch", "spatial_queries"}) {
		t.Errorf("declared inputs = %v; want entity_watch and spatial_queries", names)
	}
	c, err := createFromJSON(t, `{}`)
	if err != nil {
		t.Fatalf("CreateGraphIndexSpatial: %v", err)
	}
	if c.OutputPorts() != nil {
		t.Errorf("OutputPorts = %+v; want none", c.OutputPorts())
	}
	if want := component.PortConfigFrom(c.InputPorts(), c.OutputPorts()); !reflect.DeepEqual(declared, want) {
		t.Errorf("declared ports %+v differ from the built component's %+v", declared, want)
	}
}

// TestConfigRequiresQueriesPort: every accepted configuration carries the required nats-request
// input spatial_queries on graph.spatial.query.*, graph.spatial v1: the default holds it, and a
// ports block without it, with it changed in any part, or with it twice is refused naming it. Other
// inputs the follower does not read are refused as the follower refuses them.
func TestConfigRequiresQueriesPort(t *testing.T) {
	declared, err := DeclarePorts(json.RawMessage(`{}`), key)
	if err != nil {
		t.Fatalf("DeclarePorts: %v", err)
	}
	want, err := spatialQueries().Resolve(component.DirectionInput)
	if err != nil {
		t.Fatalf("resolve the spec's port: %v", err)
	}
	found := false
	for _, input := range declared.Inputs {
		if input.Name == want.Name {
			found = true
			if !input.Required || !reflect.DeepEqual(input.Config, want.Config) {
				t.Errorf("default spatial_queries = %+v; want %+v", input, want)
			}
		}
	}
	if !found {
		t.Fatalf("default inputs %+v hold no spatial_queries", declared.Inputs)
	}

	changed := func(edit func(*component.PortDefinition)) component.PortDefinition {
		port := spatialQueries()
		edit(&port)
		return port
	}
	cases := map[string][]component.PortDefinition{
		"missing":  {follower.InputPort()},
		"optional": {follower.InputPort(), changed(func(p *component.PortDefinition) { p.Required = false })},
		"other subject": {follower.InputPort(), changed(func(p *component.PortDefinition) {
			p.Config = component.NATSRequestPort{Subject: "graph.spatial.query.bounds",
				Interface: &component.InterfaceContract{Type: "graph.spatial", Version: "v1"}}
		})},
		"no interface": {follower.InputPort(), changed(func(p *component.PortDefinition) {
			p.Config = component.NATSRequestPort{Subject: "graph.spatial.query.*"}
		})},
		"retries": {follower.InputPort(), changed(func(p *component.PortDefinition) {
			p.Config = component.NATSRequestPort{Subject: "graph.spatial.query.*", Retries: 2,
				Interface: &component.InterfaceContract{Type: "graph.spatial", Version: "v1"}}
		})},
		"twice": {follower.InputPort(), spatialQueries(), spatialQueries()},
	}
	for name, inputs := range cases {
		t.Run(name, func(t *testing.T) {
			requireRefused(t, portsJSON(t, inputs, nil), "spatial_queries")
		})
	}
	t.Run("an input nothing reads", func(t *testing.T) {
		requireRefused(t, portsJSON(t, []component.PortDefinition{follower.InputPort(), spatialQueries(),
			{Name: "extra", Config: component.KVWatchPort{Bucket: graph.BucketCommunityIndex}}}, nil), `"extra"`)
	})
	t.Run("no entity watch", func(t *testing.T) {
		requireRefused(t, portsJSON(t, []component.PortDefinition{spatialQueries()}, nil), graph.BucketEntityStates)
	})
	t.Run("both, in either order", func(t *testing.T) {
		if _, err := createFromJSON(t, portsJSON(t, []component.PortDefinition{spatialQueries(), follower.InputPort()}, nil)); err != nil {
			t.Fatalf("both inputs, queries first: %v", err)
		}
	})
}

// TestRegisterAddsGraphIndexSpatial: Register adds the factory under graph-index-spatial, whose
// schema lists the three keys it defines and whose port declarer reports the ports the factory
// builds. A missing NATS client is a construction error.
func TestRegisterAddsGraphIndexSpatial(t *testing.T) {
	registry := component.NewRegistry()
	if err := Register(registry); err != nil {
		t.Fatalf("Register: %v", err)
	}
	registration, ok := registry.ListFactories()["graph-index-spatial"]
	if !ok {
		t.Fatal("Register did not add graph-index-spatial")
	}
	keys := []string{"ports", "startup_attempts", "startup_interval_ms"}
	for _, k := range keys {
		if _, ok := registration.Schema.Properties[k]; !ok {
			t.Errorf("schema has no %q property", k)
		}
	}
	if len(registration.Schema.Properties) != len(keys) {
		t.Errorf("schema properties = %d, want the %d defined keys", len(registration.Schema.Properties), len(keys))
	}
	if built, err := CreateGraphIndexSpatial(json.RawMessage(`{}`), component.Dependencies{}); err == nil {
		t.Fatalf("CreateGraphIndexSpatial without a NATS client built %T", built)
	}
}
