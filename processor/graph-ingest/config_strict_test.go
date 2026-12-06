package graphingest

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/pkg/errs"
)

// TestCreateGraphIngestRefusesUnknownKey: a configuration carrying a key graph-ingest
// does not define is refused at construction, naming the key; the same configuration
// without it builds (component-registration, "Misspelled key"). The keys are a
// misspelling (ingest_lane) and a key an older configuration may still carry
// (enable_type_siblings; graph-ingest writes no sibling edges).
func TestCreateGraphIngestRefusesUnknownKey(t *testing.T) {
	valid, err := json.Marshal(DefaultConfig())
	if err != nil {
		t.Fatalf("marshal default config: %v", err)
	}
	if _, err := newUnstartedGraphIngest(t, nil, valid); err != nil {
		t.Fatalf("CreateGraphIngest with the default config: %v", err)
	}

	for key, value := range map[string]any{"ingest_lane": 4, "enable_type_siblings": false} {
		t.Run(key, func(t *testing.T) {
			var fields map[string]any
			if err := json.Unmarshal(valid, &fields); err != nil {
				t.Fatalf("unmarshal default config: %v", err)
			}
			fields[key] = value
			config, err := json.Marshal(fields)
			if err != nil {
				t.Fatalf("marshal config with %s: %v", key, err)
			}

			_, err = newUnstartedGraphIngest(t, nil, config)
			if err == nil {
				t.Fatalf("CreateGraphIngest accepted a config with the unknown key %s", key)
			}
			if !strings.Contains(err.Error(), `"`+key+`"`) {
				t.Fatalf("CreateGraphIngest error does not name the unknown key %s: %v", key, err)
			}
		})
	}
}

// TestConfigRefusesOutputs: graph-ingest declares the buckets it writes itself, so a
// configuration that lists any output is refused as invalid by DeclarePorts, construction
// and Validate, naming the remedy: a kv-write on ENTITY_STATES (as configurations once had
// to list it) and every other kind an output port may have.
func TestConfigRefusesOutputs(t *testing.T) {
	outputs := map[string]component.Portable{
		"kv-write on ENTITY_STATES":  component.KVWritePort{Bucket: "ENTITY_STATES"},
		"kv-write on another bucket": component.KVWritePort{Bucket: "OTHER"},
		"jetstream":                  component.JetStreamPort{StreamName: "GRAPH", Subjects: []string{"graph.entity.created"}},
		"nats":                       component.NATSPort{Subject: "graph.entity.events"},
		"nats-request":               component.NATSRequestPort{Subject: "graph.entity.ask"},
		"network":                    component.NetworkPort{Protocol: "tcp", Host: "example.test", Port: 443},
		"file":                       component.FilePort{Path: "entities.jsonl"},
		"store-provide":              component.StoreProvidePort{Instance: "entities"},
	}
	for kind, portConfig := range outputs {
		t.Run(kind, func(t *testing.T) {
			config := DefaultConfig()
			config.Ports.Outputs = []component.PortDefinition{{Name: "listed_output", Config: portConfig}}
			raw, err := json.Marshal(config)
			if err != nil {
				t.Fatalf("marshal config: %v", err)
			}

			ports, err := DeclarePorts(raw, "graph-ingest")
			if err == nil {
				t.Fatalf("DeclarePorts accepted a listed output: outputs %+v", ports.Outputs)
			}
			var classified *errs.ClassifiedError
			if !errors.As(err, &classified) || classified.Class != errs.ErrorInvalid {
				t.Fatalf("DeclarePorts error is not classified invalid: %v", err)
			}
			if !strings.Contains(err.Error(), "remove ports.outputs") {
				t.Fatalf("DeclarePorts error does not name the remedy: %v", err)
			}
			if built, err := newUnstartedGraphIngest(t, nil, raw); err == nil {
				t.Fatalf("CreateGraphIngest accepted a listed output: OutputPorts %+v", built.OutputPorts())
			}
			if err := config.Validate(); err == nil {
				t.Fatal("Validate accepted a listed output")
			}
		})
	}
}

// TestConfigRefusesDeclaredConsumerName: graph-ingest names each JetStream input's durable
// consumer from its subject (consume.go), so a declared consumer_name would be dropped without a
// word. Configuration validation refuses it as invalid, naming the port and the key, on every
// path that validates (graph-ingest-recovery, "A declared consumer name is refused").
func TestConfigRefusesDeclaredConsumerName(t *testing.T) {
	config := DefaultConfig()
	inputs := append([]component.PortDefinition(nil), config.Ports.Inputs...)
	declared := false
	for index, definition := range inputs {
		if js, ok := definition.Config.(component.JetStreamPort); ok {
			js.ConsumerName = "mine"
			inputs[index].Config = js
			declared = true
		}
	}
	if !declared {
		t.Fatal("the default configuration has no JetStream input to declare consumer_name on")
	}
	ports := *config.Ports
	ports.Inputs = inputs
	config.Ports = &ports
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}

	assertRefused := func(path string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s accepted a JetStream input declaring consumer_name", path)
		}
		var classified *errs.ClassifiedError
		if !errors.As(err, &classified) || classified.Class != errs.ErrorInvalid {
			t.Fatalf("%s error is not classified invalid: %v", path, err)
		}
		if !strings.Contains(err.Error(), `"entity_stream"`) || !strings.Contains(err.Error(), "consumer_name") {
			t.Fatalf("%s error does not name the port and consumer_name: %v", path, err)
		}
	}
	_, err = DeclarePorts(raw, "graph-ingest")
	assertRefused("DeclarePorts", err)
	_, err = newUnstartedGraphIngest(t, nil, raw)
	assertRefused("CreateGraphIngest", err)
	assertRefused("Validate", config.Validate())

	valid, err := json.Marshal(DefaultConfig())
	if err != nil {
		t.Fatalf("marshal default config: %v", err)
	}
	if _, err := newUnstartedGraphIngest(t, nil, valid); err != nil {
		t.Fatalf("CreateGraphIngest with the default config: %v", err)
	}
}
