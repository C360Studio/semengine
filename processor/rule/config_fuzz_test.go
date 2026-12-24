package rule

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/rulepack"
)

// FuzzDeclarePorts checks the configuration decode on any bytes. It never
// panics and every refusal is classified invalid. An accepted configuration
// is a JSON object whose keys are only the seven the rule-processor spec
// names, spelt exactly, whose pack_id rulepack.ValidateID accepts, whose
// max_live_deliveries, when given, is a whole number of at least 1, and whose
// input ports are nats or jetstream inputs, a jetstream input neither
// acknowledging none or all nor leaving max_ack_pending unlimited, and named
// so the pack's consumer name holds none of the characters nats.go refuses in
// one and is at most 255 bytes, and with no '-', so the consumer name, whose
// last '-'-separated part is the port name, is no other pack's.
// Construction refuses whatever the declarer refuses, and when it builds, the
// declared ports are the built processor's. A configuration that names rules
// files is checked by the declarer alone, so the fuzzer never makes
// construction read a file.
func FuzzDeclarePorts(f *testing.F) {
	for _, seed := range []string{
		// Accepted.
		`{"pack_id": "p"}`,
		`{"pack_id": "p", "enable_graph_integration": true, "projection_contracts": []}`,
		`{"pack_id": "p", "ports": {"outputs": [{"name": "out", "config": {"kind": "nats", "subject": "a.b"}}]}}`,
		`{"pack_id": "p", "inline_rules": [{"id": "r", "type": "expression", "enabled": false,
		  "conditions": [{"field": "$message.x", "operator": "gt", "value": 1}]}]}`,
		`{"pack_id": "p", "ports": {"inputs": [{"name": "in", "config": {"kind": "nats", "subject": "a"}}]}}`,
		`{"pack_id": "p", "max_live_deliveries": 1, "ports": {"inputs": [{"name": "in", "config": {"kind": "jetstream",
		  "stream_name": "S", "subjects": ["a.>"], "ack_policy": "explicit", "max_ack_pending": 4}}]}}`,
		// Refused: a dead key, a key entity input will bring, a misspelling,
		// a key in another case.
		`{"pack_id": "p", "buffer_window_size": "10m"}`,
		`{"pack_id": "p", "entity_watch_buckets": {}}`,
		`{"pack_id": "p", "rule_files": []}`,
		`{"PACK_ID": "p"}`,
		// Refused: a key in another case beside a number no float64 holds,
		// which stops the letter-case check from reading the document, and a
		// string longer than the configuration check admits.
		`{"PACK_ID": "p", "inline_rules": [{"value": 1e400}]}`,
		`{"pack_id": "p", "rules_files": ["` + strings.Repeat("a", component.MaxStringLength+1) + `"]}`,
		// Refused: a repeated key, at the top and inside a value.
		`{"pack_id": "p", "pack_id": "q"}`,
		`{"pack_id": "p", "projection_contracts": [], "projection_contracts": null}`,
		`{"pack_id": "p", "ports": {"outputs": [], "outputs": []}}`,
		// Refused: pack_id missing, empty, of two tokens, too long.
		``,
		`{}`,
		`{"pack_id": ""}`,
		`{"pack_id": "a.b"}`,
		`{"pack_id": "` + strings.Repeat("p", rulepack.MaxPackIDBytes+1) + `"}`,
		// Refused: null contracts, data after the object, not an object, an
		// input port of another kind, a jetstream input that cannot settle
		// each message or leaves acknowledgements unbounded, a limit below
		// one or not a whole number, a broken port, an inline rule that is
		// not an object.
		`{"pack_id": "p", "projection_contracts": null}`,
		`{"pack_id": "p"} {}`,
		`["pack_id"]`,
		`null`,
		`{"pack_id": "p", "ports": {"inputs": [{"name": "in", "config": {"kind": "kv-watch", "bucket": "B"}}]}}`,
		`{"pack_id": "p", "ports": {"inputs": [{"name": "in", "config": {"kind": "jetstream", "stream_name": "S",
		  "subjects": ["a"], "ack_policy": "none"}}]}}`,
		`{"pack_id": "p", "ports": {"inputs": [{"name": "in", "config": {"kind": "jetstream", "stream_name": "S",
		  "subjects": ["a"], "ack_policy": "all"}}]}}`,
		`{"pack_id": "p", "ports": {"inputs": [{"name": "in", "config": {"kind": "jetstream", "stream_name": "S",
		  "subjects": ["a"], "max_ack_pending": -1}}]}}`,
		`{"pack_id": "p", "ports": {"inputs": [{"name": "in.put", "config": {"kind": "jetstream", "stream_name": "S",
		  "subjects": ["a"]}}]}}`,
		`{"pack_id": "a", "ports": {"inputs": [{"name": "b-c", "config": {"kind": "jetstream", "stream_name": "S",
		  "subjects": ["a"]}}]}}`,
		`{"pack_id": "` + strings.Repeat("p", rulepack.MaxPackIDBytes) + `", "ports": {"inputs": [{"name": "input",
		  "config": {"kind": "jetstream", "stream_name": "S", "subjects": ["a"]}}]}}`,
		`{"pack_id": "p", "ports": {"inputs": [{"name": "in", "config": {"kind": "jetstream", "stream_name": "S",
		  "subjects": ["a", "b"]}}]}}`,
		`{"pack_id": "p", "max_live_deliveries": 0}`,
		`{"pack_id": "p", "max_live_deliveries": -2}`,
		`{"pack_id": "p", "max_live_deliveries": 1.5}`,
		`{"pack_id": "p", "max_live_deliveries": null}`,
		`{"pack_id": "p", "ports": {"outputs": [{"name": "", "config": {"kind": "nats"}}]}}`,
		`{"pack_id": "p", "inline_rules": [7]}`,
	} {
		f.Add([]byte(seed))
	}
	client, err := natsclient.NewClient("")
	if err != nil {
		f.Fatalf("natsclient.NewClient: %v", err)
	}
	payloads := payloadregistry.New()
	if err := message.RegisterPayloads(payloads); err != nil {
		f.Fatalf("message.RegisterPayloads: %v", err)
	}
	factory := newFactory(Extensions{})

	f.Fuzz(func(t *testing.T, raw []byte) {
		declared, declareErr := DeclarePorts(raw, processorName)
		if declareErr != nil && !errs.IsInvalid(declareErr) {
			t.Fatalf("DeclarePorts(%q) refused, not classified invalid: %v", raw, declareErr)
		}
		if declareErr == nil {
			var keys map[string]json.RawMessage
			if err := json.Unmarshal(raw, &keys); err != nil || keys == nil {
				t.Fatalf("DeclarePorts accepted %q, which is not a JSON object", raw)
			}
			if top := topLevelKeys(t, raw); len(top) != len(keys) {
				t.Fatalf("DeclarePorts accepted %q, which repeats a key: %q", raw, top)
			}
			for key := range keys {
				switch key {
				case "pack_id", "ports", "rules_files", "inline_rules", "enable_graph_integration", "projection_contracts",
					"max_live_deliveries":
				default:
					t.Fatalf("DeclarePorts accepted %q holding the key %q", raw, key)
				}
			}
			var packID string
			if err := json.Unmarshal(keys["pack_id"], &packID); err != nil || rulepack.ValidateID(packID) != nil {
				t.Fatalf("DeclarePorts accepted %q with pack_id %s", raw, keys["pack_id"])
			}
			if limit, given := keys["max_live_deliveries"]; given {
				var n int
				if err := json.Unmarshal(limit, &n); err != nil || n < 1 {
					t.Fatalf("DeclarePorts accepted %q with max_live_deliveries %s", raw, limit)
				}
			}
			for _, input := range declared.Inputs {
				switch port := input.Config.(type) {
				case component.NATSPort:
				case component.JetStreamPort:
					if port.AckPolicy == "none" || port.AckPolicy == "all" || port.MaxAckPending < 0 {
						t.Fatalf("DeclarePorts accepted %q with input %q acknowledging %q, max_ack_pending %d",
							raw, input.Name, port.AckPolicy, port.MaxAckPending)
					}
					if len(port.Subjects) != 1 {
						t.Fatalf("DeclarePorts accepted %q with input %q of %d subjects", raw, input.Name, len(port.Subjects))
					}
					// nats.go's own refusal (jetstream/consumer.go validateConsumerName) is the oracle.
					name := "rule-" + packID + "-" + input.Name
					if strings.ContainsAny(name, ">*. /\\\t\r\n") || len(name) > 255 {
						t.Fatalf("DeclarePorts accepted %q with input %q, whose consumer name %q cannot be", raw, input.Name, name)
					}
					// The port name is the consumer name's last '-'-separated
					// part, so a port name holding '-' leaves the name another
					// pack's too ("a-b" with "c", "a" with "b-c").
					if strings.Contains(input.Name, "-") {
						t.Fatalf("DeclarePorts accepted %q with input %q, whose consumer name %q another pack's can equal", raw, input.Name, name)
					}
				default:
					t.Fatalf("DeclarePorts accepted %q with input %q of kind %s", raw, input.Name, input.Config.Kind())
				}
			}
			if _, files := keys["rules_files"]; files {
				return
			}
		}

		built, buildErr := factory(raw, component.Dependencies{NATSClient: client, PayloadRegistry: payloads})
		switch {
		case buildErr != nil && !errs.IsInvalid(buildErr):
			t.Fatalf("construction from %q refused, not classified invalid: %v", raw, buildErr)
		case declareErr != nil && buildErr == nil:
			t.Fatalf("construction built from %q, which DeclarePorts refused: %v", raw, declareErr)
		case buildErr == nil:
			p := built.(*Processor)
			got := component.PortConfigFrom(p.InputPorts(), p.OutputPorts())
			gotJSON, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			wantJSON, err := json.Marshal(declared)
			if err != nil {
				t.Fatal(err)
			}
			if string(gotJSON) != string(wantJSON) {
				t.Fatalf("from %q: declared %s, built %s", raw, wantJSON, gotJSON)
			}
		}
	})
}

// topLevelKeys returns every key of the JSON object raw in order, repeats
// included, read token by token.
func topLevelKeys(t *testing.T, raw []byte) []string {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		t.Fatalf("%q is not a JSON object: %v", raw, err)
	}
	var keys []string
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			t.Fatalf("read a key of %q: %v", raw, err)
		}
		keys = append(keys, token.(string))
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			t.Fatalf("read a value of %q: %v", raw, err)
		}
	}
	return keys
}
