package rule

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/types"
)

const (
	testPackID = "test-pack"
	// testEntityPattern is the entity pattern of the entity rules below.
	testEntityPattern = "c360.platform1.robotics.mav1.drone.*"
)

// buildWith builds the rule processor from raw the way the component manager
// does: register calls Register or RegisterWith on a new registry, and boot
// admission (Registry.CreateComponent) runs the registered factory and checks
// its ports against the registered port declarer.
func buildWith(t *testing.T, register func(*component.Registry) error, raw string) (*Processor, error) {
	t.Helper()
	registry := component.NewRegistry()
	require.NoError(t, register(registry))
	return admit(t, registry, processorName, raw)
}

// admit builds the rule processor registered on registry from raw, admitted
// under instance, with testPayloads as its payload registry. The NATS client
// is never connected: construction opens no connection.
func admit(t *testing.T, registry *component.Registry, instance, raw string) (*Processor, error) {
	t.Helper()
	client, err := natsclient.NewClient("")
	require.NoError(t, err)
	return admitWith(t, registry, instance, raw, component.Dependencies{NATSClient: client, PayloadRegistry: testPayloads(t)})
}

// admitWith is admit with deps as the component's dependencies.
func admitWith(t *testing.T, registry *component.Registry, instance, raw string, deps component.Dependencies,
) (*Processor, error) {
	t.Helper()
	built, err := registry.CreateComponent(instance, types.ComponentConfig{
		Type: "processor", Name: processorName, Enabled: true, Config: json.RawMessage(raw),
	}, deps, nil)
	if err != nil {
		return nil, err
	}
	return built.(*Processor), nil
}

// entityFieldPayload is a typed payload that lets rules read an `entity_id`
// field. A rule field never keys a message, so this one stays unkeyed
// whatever the field holds.
type entityFieldPayload struct {
	EntityID string `json:"entity_id"`
	Level    int    `json:"level"`
}

func (p *entityFieldPayload) Schema() message.Type {
	return message.Type{Domain: "test", Category: "entity-field", Version: "v1"}
}

func (p *entityFieldPayload) Validate() error { return nil }

func (p *entityFieldPayload) MarshalJSON() ([]byte, error) {
	type alias entityFieldPayload
	return json.Marshal((*alias)(p))
}

func (p *entityFieldPayload) UnmarshalJSON(data []byte) error {
	type alias entityFieldPayload
	return json.Unmarshal(data, (*alias)(p))
}

func (p *entityFieldPayload) RuleFields() map[string]any {
	return map[string]any{"entity_id": p.EntityID, "level": p.Level}
}

// ruleKeyedPayload is a typed payload that states the entity whose rule
// state it changes, so its messages are keyed by Key.
type ruleKeyedPayload struct {
	Key   string `json:"key"`
	Level int    `json:"level"`
}

func (p *ruleKeyedPayload) Schema() message.Type {
	return message.Type{Domain: "test", Category: "rule-keyed", Version: "v1"}
}

func (p *ruleKeyedPayload) Validate() error { return nil }

func (p *ruleKeyedPayload) MarshalJSON() ([]byte, error) {
	type alias ruleKeyedPayload
	return json.Marshal((*alias)(p))
}

func (p *ruleKeyedPayload) UnmarshalJSON(data []byte) error {
	type alias ruleKeyedPayload
	return json.Unmarshal(data, (*alias)(p))
}

func (p *ruleKeyedPayload) RuleFields() map[string]any { return map[string]any{"level": p.Level} }

func (p *ruleKeyedPayload) RuleEntityID() string { return p.Key }

// unreadableKeyedPayload offers a rule key and declares no rule fields, as a
// payload part way through adopting both rule interfaces might.
type unreadableKeyedPayload struct {
	Key string `json:"key"`
}

func (p *unreadableKeyedPayload) Schema() message.Type {
	return message.Type{Domain: "test", Category: "unreadable-keyed", Version: "v1"}
}

func (p *unreadableKeyedPayload) Validate() error { return nil }

func (p *unreadableKeyedPayload) MarshalJSON() ([]byte, error) {
	type alias unreadableKeyedPayload
	return json.Marshal((*alias)(p))
}

func (p *unreadableKeyedPayload) UnmarshalJSON(data []byte) error {
	type alias unreadableKeyedPayload
	return json.Unmarshal(data, (*alias)(p))
}

func (p *unreadableKeyedPayload) RuleEntityID() string { return p.Key }

// graphEntityPayload names a graph entity through EntityID, as a Graphable
// does, and lets rules read it as `entity_id`. Neither keys a message: only
// RuleEntityID does, so this one stays unkeyed.
type graphEntityPayload struct {
	ID    string `json:"id"`
	Level int    `json:"level"`
}

func (p *graphEntityPayload) Schema() message.Type {
	return message.Type{Domain: "test", Category: "graph-entity", Version: "v1"}
}

func (p *graphEntityPayload) Validate() error { return nil }

func (p *graphEntityPayload) MarshalJSON() ([]byte, error) {
	type alias graphEntityPayload
	return json.Marshal((*alias)(p))
}

func (p *graphEntityPayload) UnmarshalJSON(data []byte) error {
	type alias graphEntityPayload
	return json.Unmarshal(data, (*alias)(p))
}

func (p *graphEntityPayload) RuleFields() map[string]any {
	return map[string]any{"entity_id": p.ID, "level": p.Level}
}

func (p *graphEntityPayload) EntityID() string { return p.ID }

// loopReportPayload is a typed payload, as an agent loop's completion
// report might be, that lets rules read its identifying fields and withholds
// its content: the result and the prompt are not rule fields.
type loopReportPayload struct {
	LoopID     string `json:"loop_id"`
	TaskID     string `json:"task_id"`
	Role       string `json:"role"`
	Outcome    string `json:"outcome"`
	Model      string `json:"model"`
	Iterations int    `json:"iterations"`
	Result     string `json:"result"`
	Prompt     string `json:"prompt"`
}

func (p *loopReportPayload) Schema() message.Type {
	return message.Type{Domain: "test", Category: "loop-report", Version: "v1"}
}

func (p *loopReportPayload) Validate() error { return nil }

func (p *loopReportPayload) MarshalJSON() ([]byte, error) {
	type alias loopReportPayload
	return json.Marshal((*alias)(p))
}

func (p *loopReportPayload) UnmarshalJSON(data []byte) error {
	type alias loopReportPayload
	return json.Unmarshal(data, (*alias)(p))
}

func (p *loopReportPayload) RuleFields() map[string]any {
	return map[string]any{"loop_id": p.LoopID, "task_id": p.TaskID, "role": p.Role, "outcome": p.Outcome,
		"model": p.Model, "iterations": p.Iterations}
}

// testPayloads is a payload registry holding core.json.v1 and the test
// payload types: five a rule reads (declaredSubsetPayload,
// entityFieldPayload, ruleKeyedPayload, graphEntityPayload,
// loopReportPayload) and three it cannot (unreadablePayload,
// otherUnreadablePayload, unreadableKeyedPayload).
func testPayloads(t *testing.T) *payloadregistry.Registry {
	t.Helper()
	registry := payloadregistry.New()
	require.NoError(t, message.RegisterPayloads(registry))
	for _, factory := range []func() message.Payload{
		func() message.Payload { return &declaredSubsetPayload{} },
		func() message.Payload { return &entityFieldPayload{} },
		func() message.Payload { return &ruleKeyedPayload{} },
		func() message.Payload { return &graphEntityPayload{} },
		func() message.Payload { return &loopReportPayload{} },
		func() message.Payload { return &unreadablePayload{} },
		func() message.Payload { return &otherUnreadablePayload{} },
		func() message.Payload { return &unreadableKeyedPayload{} },
	} {
		schema := factory().Schema()
		require.NoError(t, registry.Register(&payloadregistry.Registration{
			Domain: schema.Domain, Category: schema.Category, Version: schema.Version,
			Description: "test payload", Factory: func() any { return factory() },
		}))
	}
	return registry
}

// natsInput is a nats input port named name on subject.
func natsInput(name, subject string) map[string]any {
	return map[string]any{"name": name, "config": map[string]any{"kind": "nats", "subject": subject}}
}

// jetStreamInput is a jetstream input port named name on the stream
// RULE_INPUT, with each key of extra added to its configuration.
func jetStreamInput(name string, extra map[string]any) map[string]any {
	config := map[string]any{"kind": "jetstream", "stream_name": "RULE_INPUT", "subjects": []string{"rule.input.>"}}
	for key, value := range extra {
		config[key] = value
	}
	return map[string]any{"name": name, "config": config}
}

// inputs is a ports value of the given input ports and no output.
func inputs(ports ...map[string]any) map[string]any {
	list := make([]any, 0, len(ports))
	for _, port := range ports {
		list = append(list, port)
	}
	return map[string]any{"inputs": list}
}

// entityPort is the entity input port named name: a kv-watch of every
// ENTITY_STATES key with no history, with each key of extra added to its
// configuration.
func entityPort(name string, extra map[string]any) map[string]any {
	config := map[string]any{"kind": "kv-watch", "bucket": "ENTITY_STATES"}
	for key, value := range extra {
		config[key] = value
	}
	return map[string]any{"name": name, "config": config}
}

// entityPack is a configuration of pack testPackID with the entity input
// entities and an enabled entity rule, with each key of extra added.
func entityPack(t *testing.T, extra map[string]any) string {
	t.Helper()
	declareTestPredicates()
	fields := map[string]any{
		"ports":        inputs(entityPort("entities", nil)),
		"inline_rules": []any{rawRule(t, entityRule("on-entities", true))},
	}
	for key, value := range extra {
		fields[key] = value
	}
	return configJSON(t, fields)
}

// build is buildWith through Register.
func build(t *testing.T, raw string) (*Processor, error) {
	t.Helper()
	return buildWith(t, Register, raw)
}

// mustBuild is build failing the test on a refusal.
func mustBuild(t *testing.T, raw string) *Processor {
	t.Helper()
	p, err := build(t, raw)
	require.NoError(t, err, "build(%s)", raw)
	return p
}

// configJSON is a configuration of pack testPackID with each key of extra
// added, marshalled.
func configJSON(t *testing.T, extra map[string]any) string {
	t.Helper()
	fields := map[string]any{"pack_id": testPackID}
	for key, value := range extra {
		fields[key] = value
	}
	raw, err := json.Marshal(fields)
	require.NoError(t, err)
	return string(raw)
}

// rawRule is one rule, written as JSON, as a configuration value.
func rawRule(t *testing.T, rule string) json.RawMessage {
	t.Helper()
	require.True(t, json.Valid([]byte(rule)), "test rule is not JSON: %s", rule)
	return json.RawMessage(rule)
}

// messageRule is an expression rule with no entity pattern, so it runs on
// messages, publishing on entry.
func messageRule(id string, enabled bool) string {
	return `{"id": "` + id + `", "type": "expression", "enabled": ` + boolText(enabled) + `,
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
	  "on_enter": [{"type": "publish", "subject": "alerts.raised"}]}`
}

// entityRule is an expression rule on entities, publishing on entry.
func entityRule(id string, enabled bool) string {
	return `{"id": "` + id + `", "type": "expression", "enabled": ` + boolText(enabled) + `,
	  "entity": {"pattern": "` + testEntityPattern + `"},
	  "conditions": [{"field": "` + conditionPredicate + `", "operator": "eq", "value": "x"}],
	  "on_enter": [{"type": "publish", "subject": "alerts.raised"}]}`
}

// ruleWithAction is a disabled entity rule whose one on_enter action is
// action.
func ruleWithAction(id, action string) string {
	return `{"id": "` + id + `", "type": "expression", "enabled": false,
	  "entity": {"pattern": "` + testEntityPattern + `"},
	  "conditions": [{"field": "` + conditionPredicate + `", "operator": "eq", "value": "x"}],
	  "on_enter": [` + action + `]}`
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// writeFile writes content to name in a new directory and returns its path.
func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// ruleIDs returns the IDs of the rules p holds, in order, and how many of
// them are enabled.
func ruleIDs(p *Processor) ([]string, int) {
	var ids []string
	enabled := 0
	for _, r := range p.set.Load().rules {
		ids = append(ids, r.def.ID)
		if r.def.Enabled {
			enabled++
		}
	}
	return ids, enabled
}

// requireRefusal requires err to be a refusal classified invalid whose text
// holds every one of want.
func requireRefusal(t *testing.T, err error, want ...string) {
	t.Helper()
	require.Error(t, err)
	require.True(t, errs.IsInvalid(err), "refusal not classified invalid: %v", err)
	for _, w := range want {
		require.Contains(t, err.Error(), w)
	}
}

// Requirement: component-registration/"Components refuse a top-level key in
// another letter case". A key that matches one of the processor's only in
// letter case is refused by construction and by the port declarer, naming the
// key as given and as the processor spells it; spelt that way it builds.
func TestConfigRefusesKeyInAnotherCase(t *testing.T) {
	mustBuild(t, `{"pack_id": "p"}`)

	raw := `{"PACK_ID": "p"}`
	_, err := build(t, raw)
	requireRefusal(t, err, "PACK_ID", "pack_id")
	_, err = DeclarePorts(json.RawMessage(raw), processorName)
	requireRefusal(t, err, "PACK_ID", "pack_id")
}

// Requirement: rule-processor/"The configuration is strict", scenario "A dead
// key". Keys that nothing would read, the entity-watch pattern list included,
// and a misspelling are each refused by construction and by the port
// declarer, naming the key, both in a pack with no input and in a pack with
// an entity input and an entity rule; the same configuration without the key
// builds, so each refusal is the key's.
func TestConfigRefusesUnknownKeys(t *testing.T) {
	for name, base := range map[string]func(extra map[string]any) string{
		"no input":     func(extra map[string]any) string { return configJSON(t, extra) },
		"entity input": func(extra map[string]any) string { return entityPack(t, extra) },
	} {
		t.Run(name, func(t *testing.T) {
			mustBuild(t, base(nil))
			_, err := DeclarePorts(json.RawMessage(base(nil)), processorName)
			require.NoError(t, err)

			for key, value := range map[string]any{
				"message_cache":         map[string]any{"enabled": true},
				"buffer_window_size":    "10m",
				"alert_cooldown_period": "2m",
				"consumer":              map[string]any{"enabled": true},
				"entity_watch_buckets":  map[string]any{"ENTITY_STATES": []string{testEntityPattern}},
				"rule_files":            []string{"rules.json"},
			} {
				t.Run(key, func(t *testing.T) {
					raw := base(map[string]any{key: value})
					_, err := build(t, raw)
					requireRefusal(t, err, key)
					_, err = DeclarePorts(json.RawMessage(raw), processorName)
					requireRefusal(t, err, key)
				})
			}
		})
	}
}

// jsonText is v as JSON text.
func jsonText(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	return string(data)
}

// Requirement: rule-processor/"The port declarer refuses what the raw
// configuration shows", scenario "The declarer and construction agree". Each
// configuration the raw text alone shows is wrong is refused by both, naming
// the same key or port; a rules file that does not exist is construction's
// to find, as the declarer reads no file; and an accepted configuration's
// declared ports, inputs included, are the constructed processor's.
func TestDeclarePortsMatchesConstruction(t *testing.T) {
	filtered := inputs(entityPort("entities", map[string]any{"keys": []string{testEntityPattern}}))
	refused := []struct {
		name string
		raw  string
		want []string
	}{
		{"unknown key", configJSON(t, map[string]any{"rules": map[string]any{}}), []string{`"rules"`}},
		{"a key in another case", `{"pack_id": "p", "Enable_Graph_Integration": true}`, []string{"Enable_Graph_Integration", "enable_graph_integration"}},
		{"null projection_contracts in another case", `{"pack_id": "p", "Projection_Contracts": null}`, []string{"Projection_Contracts", "projection_contracts"}},
		{"a repeated key", `{"pack_id": "p", "enable_graph_integration": true, "pack_id": "q"}`, []string{`duplicate key "pack_id"`}},
		{"a repeated key in a port", `{"pack_id": "p", "ports": {"outputs": [{"name": "a", "name": "b",
		  "config": {"kind": "nats", "subject": "s"}}]}}`, []string{`duplicate key "name"`}},
		{"a kv-watch input holding a key filter", configJSON(t, map[string]any{"ports": filtered}), []string{"entities", "kv-watch"}},
		{"a second kv-watch input", configJSON(t, map[string]any{"ports": inputs(entityPort("entities", nil),
			entityPort("more_entities", nil))}), []string{"more_entities", "second"}},
		{"an entity key with no entity input", configJSON(t, map[string]any{"debounce_delay_ms": 100}),
			[]string{"debounce_delay_ms", "entity input"}},
		{"a jetstream input acknowledging none", configJSON(t, map[string]any{"ports": inputs(
			jetStreamInput("zone_stream", map[string]any{"ack_policy": "none"}))}), []string{"zone_stream", `"none"`}},
		{"a jetstream input whose name cannot be in a consumer name", configJSON(t, map[string]any{"ports": inputs(
			jetStreamInput("zone.stream", nil))}), []string{"zone.stream", "consumer name"}},
		{"a jetstream input whose name holds '-'", configJSON(t, map[string]any{"ports": inputs(
			jetStreamInput("zone-stream", nil))}), []string{"zone-stream", "'-'"}},
		{"a jetstream input whose consumer name is too long", `{"pack_id": "` + strings.Repeat("p", 246) +
			`", "ports": {"inputs": [` + jsonText(t, jetStreamInput("zone_stream", nil)) + `]}}`,
			[]string{"zone_stream", "consumer name", "255"}},
		{"a jetstream input of two subjects", configJSON(t, map[string]any{"ports": inputs(
			jetStreamInput("zone_stream", map[string]any{"subjects": []string{"a.>", "b.>"}}))}),
			[]string{"zone_stream", "2 subjects"}},
		{"max_live_deliveries of 0", configJSON(t, map[string]any{"max_live_deliveries": 0}), []string{"max_live_deliveries"}},
		{"a null max_live_deliveries", `{"pack_id": "p", "max_live_deliveries": null}`, []string{"max_live_deliveries", "null"}},
		{"no pack_id", `{"rules_files": []}`, []string{"pack_id"}},
		{"empty pack_id", `{"pack_id": ""}`, []string{"pack_id"}},
		{"pack_id of two tokens", `{"pack_id": "a.b"}`, []string{"pack_id", "a.b"}},
		{"pack_id too long", `{"pack_id": "` + strings.Repeat("p", 247) + `"}`, []string{"pack_id", "247"}},
		{"null projection_contracts", `{"pack_id": "p", "projection_contracts": null}`, []string{"projection_contracts", "null"}},
		{"data after the object", `{"pack_id": "p"} {"pack_id": "q"}`, []string{"after"}},
		{"a string past the configuration check's limit", configJSON(t, map[string]any{
			"rules_files": []string{strings.Repeat("a", component.MaxStringLength+1)}}), []string{"string length"}},
		{"a key in another case beside a number no float64 holds", `{"PACK_ID": "p", "inline_rules": [{"value": 1e400}]}`,
			[]string{"1e400"}},
		{"not an object", `["pack_id"]`, nil},
		{"empty", ``, []string{"pack_id"}},
	}
	for _, c := range refused {
		t.Run(c.name, func(t *testing.T) {
			_, declareErr := DeclarePorts(json.RawMessage(c.raw), processorName)
			requireRefusal(t, declareErr, c.want...)
			_, buildErr := build(t, c.raw)
			requireRefusal(t, buildErr, c.want...)
		})
	}

	t.Run("the declarer reads no rules file", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "absent.json")
		raw := configJSON(t, map[string]any{"rules_files": []string{missing}})
		_, err := DeclarePorts(json.RawMessage(raw), processorName)
		require.NoError(t, err)
		_, err = build(t, raw)
		requireRefusal(t, err, missing)
	})

	// The ports the processor reports are what the declarer declares;
	// CreateComponent also refuses a disagreement.
	for raw, wantInputs := range map[string][]string{
		configJSON(t, nil): nil,
		configJSON(t, map[string]any{"ports": map[string]any{"outputs": []any{
			map[string]any{"name": "steering", "config": map[string]any{"kind": "nats", "subject": "boids.steering"}},
		}}}): nil,
		configJSON(t, map[string]any{"ports": map[string]any{
			"inputs":  []any{natsInput("zone_events", "boids.zone.events"), jetStreamInput("zone_stream", nil)},
			"outputs": []any{natsInput("steering", "boids.steering")},
		}}): {"zone_events", "zone_stream"},
		entityPack(t, map[string]any{"debounce_delay_ms": 100, "startup_attempts": 3, "startup_interval_ms": 50}): {"entities"},
		entityPack(t, map[string]any{
			"ports":        inputs(natsInput("zone_events", "boids.zone.events"), entityPort("entities", nil)),
			"inline_rules": []any{rawRule(t, messageRule("on-messages", true)), rawRule(t, entityRule("on-entities", true))},
		}): {"zone_events", "entities"},
	} {
		declared, err := DeclarePorts(json.RawMessage(raw), processorName)
		require.NoError(t, err)
		p := mustBuild(t, raw)
		require.Equal(t, declared, component.PortConfigFrom(p.InputPorts(), p.OutputPorts()), raw)
		var names []string
		for _, port := range p.InputPorts() {
			names = append(names, port.Name)
		}
		require.Equal(t, wantInputs, names, raw)
	}
}

// TestDefaultPortsResolve: with no ports configured the processor declares
// one port, the graph_mutations output, a required request port on the
// graph-mutation subject family with its interface; it declares no input,
// as none is configured.
func TestDefaultPortsResolve(t *testing.T) {
	declared, err := DeclarePorts(json.RawMessage(configJSON(t, nil)), processorName)
	require.NoError(t, err)
	require.Empty(t, declared.Inputs)
	require.Len(t, declared.Outputs, 1)
	output := declared.Outputs[0]
	require.Equal(t, "graph_mutations", output.Name)
	require.True(t, output.Required)
	port, ok := output.Config.(component.NATSRequestPort)
	require.True(t, ok, "graph_mutations is %T, want a NATS request port", output.Config)
	require.Equal(t, graphmutation.SubjectFamily, port.Subject)
	require.NotNil(t, port.Interface)
	require.Equal(t, graphmutation.InterfaceType, port.Interface.Type)
	require.Equal(t, graphmutation.InterfaceVersion, port.Interface.Version)
	_, err = output.Resolve(component.DirectionOutput)
	require.NoError(t, err)
}

// Requirement: rule-processor/"Only what an input can feed is accepted". A
// nats and a jetstream input are admitted, each alone or together, and an
// enabled message rule loads beside them; an input of another kind is refused
// naming port and kind. An enabled message rule with no input, and an enabled
// entity rule with no entity input, with or without a message input, are
// refused naming the rule and its source. A message input needs a payload
// registry. A rule Load refuses is
// refused for that, even when enabled, and a pack of disabled rules needs no
// input.
func TestConstructionAdmitsMessageInputs(t *testing.T) {
	declareTestPredicates()
	nats, stream := natsInput("zone_events", "boids.zone.events"), jetStreamInput("zone_stream", nil)
	withRules := func(ports map[string]any, rules ...string) string {
		inline := make([]any, 0, len(rules))
		for _, rule := range rules {
			inline = append(inline, rawRule(t, rule))
		}
		fields := map[string]any{"inline_rules": inline}
		if ports != nil {
			fields["ports"] = ports
		}
		return configJSON(t, fields)
	}
	inputKinds := func(p *Processor) map[string]component.PortKind {
		kinds := map[string]component.PortKind{}
		for _, port := range p.InputPorts() {
			kinds[port.Name] = port.Config.Kind()
		}
		return kinds
	}

	for name, c := range map[string]struct {
		ports map[string]any
		want  map[string]component.PortKind
	}{
		"a nats input":      {inputs(nats), map[string]component.PortKind{"zone_events": component.PortKindNATS}},
		"a jetstream input": {inputs(stream), map[string]component.PortKind{"zone_stream": component.PortKindJetStream}},
		"a nats and a jetstream input": {inputs(nats, stream), map[string]component.PortKind{
			"zone_events": component.PortKindNATS, "zone_stream": component.PortKindJetStream}},
	} {
		t.Run(name+" feeds an enabled message rule", func(t *testing.T) {
			p := mustBuild(t, withRules(c.ports, messageRule("off", false), messageRule("on-messages", true)))
			require.Equal(t, c.want, inputKinds(p))
			ids, enabled := ruleIDs(p)
			require.Equal(t, []string{"off", "on-messages"}, ids)
			require.Equal(t, 1, enabled)
		})
	}

	for kind, config := range map[string]map[string]any{
		"nats-request": {"kind": "nats-request", "subject": "boids.zone.ask"},
		"timer":        {"kind": "timer", "interval": "1s"},
	} {
		t.Run("a "+kind+" input is refused", func(t *testing.T) {
			port := "in_" + strings.ReplaceAll(kind, "-", "_")
			_, err := build(t, withRules(inputs(nats, map[string]any{"name": port, "config": config})))
			requireRefusal(t, err, port, kind)
		})
	}

	t.Run("an enabled message rule with no input is refused", func(t *testing.T) {
		_, err := build(t, withRules(nil, messageRule("off", false), messageRule("on-messages", true)))
		requireRefusal(t, err, "on-messages", "inline_rules[1]", "no input")
	})

	for name, ports := range map[string]map[string]any{"with a message input": inputs(nats), "with no input": nil} {
		t.Run("an enabled entity rule is refused "+name, func(t *testing.T) {
			_, err := build(t, withRules(ports, messageRule("off", false), entityRule("on-entities", true)))
			requireRefusal(t, err, "on-entities", "inline_rules[1]", "no entity input")
		})
	}

	t.Run("a message input with no payload registry is refused", func(t *testing.T) {
		client, err := natsclient.NewClient("")
		require.NoError(t, err)
		register := func() *component.Registry {
			registry := component.NewRegistry()
			require.NoError(t, Register(registry))
			return registry
		}
		noPayloads := component.Dependencies{NATSClient: client}
		_, err = admitWith(t, register(), processorName, withRules(inputs(nats), messageRule("on-messages", true)), noPayloads)
		requireRefusal(t, err, "payload registry")
		// Without a message input nothing is decoded, so none is needed.
		_, err = admitWith(t, register(), processorName, withRules(nil, messageRule("off", false)), noPayloads)
		require.NoError(t, err)
	})

	t.Run("an enabled rule Load refuses is named for that", func(t *testing.T) {
		broken := `{"id": "broken", "type": "expression", "enabled": true,
		  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
		  "on_enter": [{"type": "no_such_type"}]}`
		_, err := build(t, withRules(nil, broken))
		requireRefusal(t, err, "broken", "no_such_type", "on_enter[0]")
		require.NotContains(t, err.Error(), "no input")
	})

	t.Run("only disabled rules", func(t *testing.T) {
		p := mustBuild(t, withRules(nil, messageRule("off-messages", false), entityRule("off-entities", false)))
		ids, enabled := ruleIDs(p)
		require.Equal(t, []string{"off-messages", "off-entities"}, ids)
		require.Zero(t, enabled)
		require.Empty(t, p.InputPorts())
		provider, ok := any(p).(component.DebugStatusProvider)
		require.True(t, ok, "the rule processor reports a debug status")
		status, err := json.Marshal(provider.DebugStatus())
		require.NoError(t, err)
		require.JSONEq(t, `{"rules_loaded": 2, "rules_enabled": 0}`, string(status))
	})
}

// Requirement: rule-processor/"Only what an input can feed is accepted",
// scenarios "An enabled entity rule" and "An entity input with no entity
// rule", and "The configuration is strict", scenario "An entity key with no
// entity input". The entity input, a kv-watch of every ENTITY_STATES key with
// no history, feeds enabled entity rules, alone, beside a message input, and
// for a pack whose entity rules are all disabled. Construction refuses, naming
// the rule, an enabled entity rule with no entity input; naming the port, an
// entity input when no rule has an entity pattern. The declarer refuses as
// construction does, naming the port, a kv-watch of another bucket, with a
// key filter or with history, and a second kv-watch input; naming the key,
// debounce_delay_ms, startup_attempts or startup_interval_ms with no entity
// input, or below 0.
func TestEntityInputAdmission(t *testing.T) {
	declareTestPredicates()
	nats := natsInput("zone_events", "boids.zone.events")
	pack := func(ports map[string]any, extra map[string]any, rules ...string) string {
		inline := make([]any, 0, len(rules))
		for _, rule := range rules {
			inline = append(inline, rawRule(t, rule))
		}
		fields := map[string]any{"inline_rules": inline}
		if ports != nil {
			fields["ports"] = ports
		}
		for key, value := range extra {
			fields[key] = value
		}
		return configJSON(t, fields)
	}
	refusedByBoth := func(t *testing.T, config string, want ...string) {
		t.Helper()
		_, err := DeclarePorts(json.RawMessage(config), processorName)
		requireRefusal(t, err, want...)
		_, err = build(t, config)
		requireRefusal(t, err, want...)
	}
	admittedByBoth := func(t *testing.T, config string) *Processor {
		t.Helper()
		declared, err := DeclarePorts(json.RawMessage(config), processorName)
		require.NoError(t, err)
		p := mustBuild(t, config)
		require.Equal(t, declared, component.PortConfigFrom(p.InputPorts(), p.OutputPorts()))
		return p
	}
	entities := entityPort("entities", nil)

	t.Run("an entity input feeds an enabled entity rule", func(t *testing.T) {
		p := admittedByBoth(t, pack(inputs(entities), nil, entityRule("on-entities", true)))
		require.Len(t, p.InputPorts(), 1)
		require.Equal(t, component.PortKindKVWatch, p.InputPorts()[0].Config.Kind())
		status, err := json.Marshal(p.DebugStatus())
		require.NoError(t, err)
		require.JSONEq(t, `{"rules_loaded": 1, "rules_enabled": 1}`, string(status))
	})
	t.Run("an entity input beside a message input", func(t *testing.T) {
		admittedByBoth(t, pack(inputs(nats, entities), nil, messageRule("on-messages", true), entityRule("on-entities", true)))
	})
	t.Run("an entity input whose entity rules are all disabled", func(t *testing.T) {
		admittedByBoth(t, pack(inputs(entities), nil, entityRule("off-entities", false)))
	})
	t.Run("the entity keys with an entity input", func(t *testing.T) {
		admittedByBoth(t, pack(inputs(entities), map[string]any{
			"debounce_delay_ms": 0, "startup_attempts": 3, "startup_interval_ms": 50,
		}, entityRule("on-entities", true)))
	})

	for name, ports := range map[string]map[string]any{"with a message input": inputs(nats), "with no input": nil} {
		t.Run("an enabled entity rule is refused "+name, func(t *testing.T) {
			_, err := build(t, pack(ports, nil, messageRule("off", false), entityRule("on-entities", true)))
			requireRefusal(t, err, "on-entities", "inline_rules[1]", "no entity input")
		})
	}
	for name, rules := range map[string][]string{
		"only message rules": {messageRule("on-messages", true)},
		"no rule":            nil,
	} {
		t.Run("an entity input with "+name+" is refused", func(t *testing.T) {
			_, err := build(t, pack(inputs(nats, entities), nil, rules...))
			requireRefusal(t, err, "entities", "entity pattern")
		})
	}

	for name, port := range map[string]map[string]any{
		"another bucket": entityPort("entities", map[string]any{"bucket": "RULE_STATE"}),
		"a key filter":   entityPort("entities", map[string]any{"keys": []string{testEntityPattern}}),
		"history":        entityPort("entities", map[string]any{"history": true}),
	} {
		t.Run("a kv-watch of "+name+" is refused", func(t *testing.T) {
			refusedByBoth(t, pack(inputs(port), nil, entityRule("on-entities", true)), "entities", "kv-watch")
		})
	}
	t.Run("a second kv-watch input is refused", func(t *testing.T) {
		refusedByBoth(t, pack(inputs(entities, entityPort("more_entities", nil)), nil, entityRule("on-entities", true)),
			"more_entities", "second")
	})

	for _, key := range []string{"debounce_delay_ms", "startup_attempts", "startup_interval_ms"} {
		t.Run(key+" with no entity input is refused", func(t *testing.T) {
			refusedByBoth(t, pack(inputs(nats), map[string]any{key: 1}, messageRule("on-messages", true)), key, "entity input")
			refusedByBoth(t, pack(nil, map[string]any{key: 0}), key, "entity input")
		})
		t.Run(key+" below 0 is refused", func(t *testing.T) {
			refusedByBoth(t, pack(inputs(entities), map[string]any{key: -1}, entityRule("on-entities", true)), key, "below 0")
		})
	}
}

// Requirement: rule-processor/"A JetStream input acknowledges each message
// explicitly" and "Live delivery helpers are limited per input" (the setting's
// bound). The ack policies none and all, and an unlimited max_ack_pending,
// are refused by the port declarer and by construction, naming the port and
// the policy or field; so is a max_live_deliveries below 1, naming the key.
// The explicit policy, an omitted one, a bounded max_ack_pending and a
// max_live_deliveries of 1 are admitted.
func TestJetStreamInputAckPolicy(t *testing.T) {
	declareTestPredicates()
	raw := func(port map[string]any, extra map[string]any) string {
		fields := map[string]any{"ports": inputs(port), "inline_rules": []any{rawRule(t, messageRule("on-messages", true))}}
		for key, value := range extra {
			fields[key] = value
		}
		return configJSON(t, fields)
	}
	refusedByBoth := func(t *testing.T, config string, want ...string) {
		t.Helper()
		_, err := DeclarePorts(json.RawMessage(config), processorName)
		requireRefusal(t, err, want...)
		_, err = build(t, config)
		requireRefusal(t, err, want...)
	}
	admittedByBoth := func(t *testing.T, config string) {
		t.Helper()
		_, err := DeclarePorts(json.RawMessage(config), processorName)
		require.NoError(t, err)
		mustBuild(t, config)
	}

	for _, policy := range []string{"none", "all"} {
		t.Run("ack policy "+policy+" is refused", func(t *testing.T) {
			refusedByBoth(t, raw(jetStreamInput("zone_stream", map[string]any{"ack_policy": policy}), nil),
				"zone_stream", `"`+policy+`"`, "ack policy")
		})
	}
	t.Run("an unlimited max_ack_pending is refused", func(t *testing.T) {
		refusedByBoth(t, raw(jetStreamInput("zone_stream", map[string]any{"max_ack_pending": -1}), nil),
			"zone_stream", "max_ack_pending")
	})
	for _, value := range []int{0, -1} {
		t.Run(fmt.Sprintf("max_live_deliveries %d is refused", value), func(t *testing.T) {
			refusedByBoth(t, raw(jetStreamInput("zone_stream", nil), map[string]any{"max_live_deliveries": value}),
				"max_live_deliveries")
		})
	}

	t.Run("explicit, omitted, bounded and a limit of one are admitted", func(t *testing.T) {
		admittedByBoth(t, raw(jetStreamInput("zone_stream", map[string]any{"ack_policy": "explicit"}), nil))
		admittedByBoth(t, raw(jetStreamInput("zone_stream", map[string]any{"max_ack_pending": 8}),
			map[string]any{"max_live_deliveries": 1}))
		p := mustBuild(t, raw(jetStreamInput("zone_stream", nil), nil))
		require.Len(t, p.InputPorts(), 1)
		consumer, err := component.GetConsumerConfig(p.InputPorts()[0])
		require.NoError(t, err)
		require.Equal(t, "explicit", consumer.AckPolicy, "an omitted ack policy is explicit")
	})
}

// Requirement: rule-processor/"Construction loads every rule or refuses",
// scenario "A broken rule in a file". A file holding an array gives each
// element the source <path>[<i>], one holding an object the path itself, and
// inline rules inline_rules[<i>]; files load in order, then inline rules; a
// rule Load refuses fails construction naming rule, source, position and
// cause, and nothing is skipped.
func TestConstructionLoadsOrRefuses(t *testing.T) {
	declareTestPredicates()

	t.Run("array, object and inline rules load in order", func(t *testing.T) {
		array := writeFile(t, "array.json", "\n  ["+messageRule("a0", false)+", "+entityRule("a1", false)+"]")
		object := writeFile(t, "object.json", entityRule("o", false))
		p := mustBuild(t, configJSON(t, map[string]any{
			"rules_files":  []string{array, object},
			"inline_rules": []any{rawRule(t, messageRule("i0", false))},
		}))
		ids, enabled := ruleIDs(p)
		require.Equal(t, []string{"a0", "a1", "o", "i0"}, ids)
		require.Zero(t, enabled)
	})

	unknownType := ruleWithAction("second", `{"type": "no_such_type"}`)
	// The pack's projection contracts are worked out before any rule loads,
	// and their refusal names the source too.
	noContract := ruleWithAction("broken", `{"type": "reconcile_predicates"}`)
	refused := []struct {
		name string
		raw  func(t *testing.T) (raw string, want []string)
	}{
		{"a broken rule in an array file", func(t *testing.T) (string, []string) {
			path := writeFile(t, "rules.json", "["+messageRule("first", false)+", "+unknownType+"]")
			return configJSON(t, map[string]any{"rules_files": []string{path}}),
				[]string{`"second"`, path + "[1]", "on_enter[0]", "no_such_type"}
		}},
		{"a broken rule in an object file", func(t *testing.T) (string, []string) {
			path := writeFile(t, "rule.json", unknownType)
			return configJSON(t, map[string]any{"rules_files": []string{path}}),
				[]string{`"second"`, "(source " + path + ")", "on_enter[0]"}
		}},
		{"a broken inline rule", func(t *testing.T) (string, []string) {
			return configJSON(t, map[string]any{"inline_rules": []any{
					rawRule(t, messageRule("first", false)), rawRule(t, unknownType),
				}}),
				[]string{`"second"`, "inline_rules[1]", "on_enter[0]"}
		}},
		{"a malformed reconcile action in an inline rule", func(t *testing.T) (string, []string) {
			return configJSON(t, map[string]any{"inline_rules": []any{
					rawRule(t, messageRule("first", false)), rawRule(t, noContract),
				}}),
				[]string{`rule "broken" (source inline_rules[1]): on_enter[0]: `, "no projection_contract"}
		}},
		{"a malformed reconcile action in an array file", func(t *testing.T) (string, []string) {
			path := writeFile(t, "rules.json", "["+messageRule("first", false)+", "+noContract+"]")
			return configJSON(t, map[string]any{"rules_files": []string{path}}),
				[]string{`rule "broken" (source ` + path + `[1]): on_enter[0]: `, "no projection_contract"}
		}},
		{"a reconcile action on an undeclared predicate", func(t *testing.T) (string, []string) {
			return configJSON(t, map[string]any{"inline_rules": []any{
					rawRule(t, ruleWithAction("undeclared", `{"type": "reconcile_predicates", "projection_contract": "c",
					  "projection_group": "g", "predicate": "`+undeclaredPredicate+`"}`)),
				}}),
				[]string{`rule "undeclared" (source inline_rules[0]): on_enter[0]: `, undeclaredPredicate, "not declared"}
		}},
		{"an inline rule with an unknown key", func(t *testing.T) (string, []string) {
			return configJSON(t, map[string]any{"inline_rules": []any{
					rawRule(t, messageRule("first", false)),
					rawRule(t, `{"id": "typo", "type": "expression", "enabld": false}`),
				}}),
				[]string{`"typo"`, "inline_rules[1]", "enabld"}
		}},
		{"an array element with an unknown key", func(t *testing.T) (string, []string) {
			path := writeFile(t, "rules.json", `[{"id": "typo", "type": "expression", "enabld": false}]`)
			return configJSON(t, map[string]any{"rules_files": []string{path}}),
				[]string{`"typo"`, path + "[0]", "enabld"}
		}},
		{"a file that is not JSON", func(t *testing.T) (string, []string) {
			path := writeFile(t, "rules.json", `[{"id": "x"`)
			return configJSON(t, map[string]any{"rules_files": []string{path}}), []string{path}
		}},
		{"a file that does not exist", func(t *testing.T) (string, []string) {
			path := filepath.Join(t.TempDir(), "absent.json")
			return configJSON(t, map[string]any{"rules_files": []string{path}}), []string{path}
		}},
		{"a rule ID given twice", func(t *testing.T) (string, []string) {
			path := writeFile(t, "rules.json", messageRule("twice", false))
			return configJSON(t, map[string]any{
				"rules_files":  []string{path},
				"inline_rules": []any{rawRule(t, entityRule("twice", false))},
			}), []string{"twice"}
		}},
	}
	for _, c := range refused {
		t.Run(c.name, func(t *testing.T) {
			raw, want := c.raw(t)
			_, err := build(t, raw)
			requireRefusal(t, err, want...)
		})
	}
}

// Requirement: rule-processor/"The configuration is strict" (projection
// contracts). With projection_contracts absent the pack's contracts are
// derived from its reconcile actions, disabled rules included; an empty
// array declares none, so the same action is refused as uncovered; a
// declaration covering it is held as given.
func TestConstructionProjectionContracts(t *testing.T) {
	declareTestPredicates()
	contracts := reconcileTestContracts()
	reconcile := ruleWithAction("reconciles", `{"type": "reconcile_predicates", "projection_contract": "`+
		reconcileContract+`", "projection_group": "`+reconcileGroup+`", "predicate": "`+reconcilePredicate+`"}`)
	rules := []any{rawRule(t, reconcile)}

	derived := mustBuild(t, configJSON(t, map[string]any{"inline_rules": rules}))
	require.Len(t, derived.contracts, 1)
	require.Equal(t, reconcileContract, derived.contracts[0].Name)
	require.Equal(t, testEntityPattern, derived.contracts[0].EntityPattern)
	require.Equal(t, []string{reconcilePredicate}, derived.contracts[0].Groups[0].Predicates)

	_, err := build(t, configJSON(t, map[string]any{"inline_rules": rules, "projection_contracts": []any{}}))
	requireRefusal(t, err, `rule "reconciles" (source inline_rules[0]): on_enter[0]: `, reconcileContract)

	declared := mustBuild(t, configJSON(t, map[string]any{"inline_rules": rules, "projection_contracts": contracts}))
	require.Equal(t, contracts, declared.contracts)

	none := mustBuild(t, configJSON(t, nil))
	require.Empty(t, none.contracts)
}

// TestConstructionRefusesNoNATSClient: the factory RegisterWith registers
// refuses a dependency set with no NATS client, which Start would need. Boot
// admission refuses one before any factory runs, so the factory is called
// here as admission would call it.
func TestConstructionRefusesNoNATSClient(t *testing.T) {
	_, err := newFactory(Extensions{})(json.RawMessage(configJSON(t, nil)), component.Dependencies{})
	requireRefusal(t, err, "NATS client")
}

// Requirement: rule-processor/"The rule processor is registered by one call",
// scenario "A product type reuses a built-in name". RegisterWith registers the
// factory with the product's types: a rule using one loads, and through
// Register it is refused. The registration keeps its own copy of the map. A
// name the handler set refuses fails registration, naming it, and registers
// nothing. With a lifecycle manager, a lifecycle action loads.
func TestRegisterWith(t *testing.T) {
	declareTestPredicates()
	product := map[string]ActionHandler{"publish_agent": productHandler{}}
	withProduct := func(r *component.Registry) error {
		return RegisterWith(r, Extensions{Handlers: product})
	}
	usesProduct := configJSON(t, map[string]any{"inline_rules": []any{
		rawRule(t, ruleWithAction("agent", `{"type": "publish_agent"}`)),
	}})
	p, err := buildWith(t, withProduct, usesProduct)
	require.NoError(t, err)
	ids, _ := ruleIDs(p)
	require.Equal(t, []string{"agent"}, ids)

	_, err = build(t, usesProduct)
	requireRefusal(t, err, "agent", "publish_agent")

	t.Run("the registration keeps its own copy", func(t *testing.T) {
		mine := map[string]ActionHandler{"publish_agent": productHandler{}}
		registry := component.NewRegistry()
		require.NoError(t, RegisterWith(registry, Extensions{Handlers: mine}))
		delete(mine, "publish_agent")
		mine["added_later"] = productHandler{}

		_, err := admit(t, registry, "first", usesProduct)
		require.NoError(t, err, "a change to the caller's map after RegisterWith reached the registered set")
		_, err = admit(t, registry, "second", configJSON(t, map[string]any{"inline_rules": []any{
			rawRule(t, ruleWithAction("later", `{"type": "added_later"}`)),
		}}))
		requireRefusal(t, err, "later", "added_later")
	})

	for name, handlers := range map[string]map[string]ActionHandler{
		ActionTypePublish: {ActionTypePublish: productHandler{}},
		"nil handler":     {"nil_handler": nil},
		"empty name":      {"": productHandler{}},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			registry := component.NewRegistry()
			err := RegisterWith(registry, Extensions{Handlers: handlers})
			want := map[string]string{ActionTypePublish: `"publish"`, "nil handler": "nil_handler", "empty name": "empty"}[name]
			requireRefusal(t, err, want)
			require.Empty(t, registry.ListFactories())
		})
	}

	t.Run("refuses a typed nil manager", func(t *testing.T) {
		registry := component.NewRegistry()
		var manager *fakeLifecycleManager
		err := RegisterWith(registry, Extensions{LifecycleManager: manager})
		requireRefusal(t, err, "lifecycle manager", "nil")
		require.Empty(t, registry.ListFactories())
	})

	t.Run("a manager turns lifecycle actions on", func(t *testing.T) {
		withManager := func(r *component.Registry) error {
			return RegisterWith(r, Extensions{LifecycleManager: &fakeLifecycleManager{}})
		}
		p, err := buildWith(t, withManager, configJSON(t, map[string]any{"inline_rules": []any{
			rawRule(t, ruleWithAction("moves", lifecycleTransitionAction)),
		}}))
		require.NoError(t, err)
		ids, _ := ruleIDs(p)
		require.Equal(t, []string{"moves"}, ids)
	})
}

// lifecycleTransitionAction moves a participant to the next phase.
const lifecycleTransitionAction = `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying"}`

// Requirement: rule-processor/"The rule processor is registered by one call",
// scenario "A lifecycle rule with no manager".
func TestLifecycleRuleNeedsManager(t *testing.T) {
	declareTestPredicates()
	_, err := build(t, configJSON(t, map[string]any{"inline_rules": []any{
		rawRule(t, ruleWithAction("moves", lifecycleTransitionAction)),
	}}))
	requireRefusal(t, err, `"moves"`, "inline_rules[0]", noLifecycleManagerText)
}

// TestConstructionTripleWrites: a triple action loads only with graph
// integration on, as only then does the processor write the graph.
func TestConstructionTripleWrites(t *testing.T) {
	declareTestPredicates()
	rules := []any{rawRule(t, ruleWithAction("writes", `{"type": "add_triple", "subject": "$entity.id",
	  "predicate": "`+declaredPredicate+`", "object": "true"}`))}

	_, err := build(t, configJSON(t, map[string]any{"inline_rules": rules}))
	requireRefusal(t, err, "writes", noTripleWritesText)

	p := mustBuild(t, configJSON(t, map[string]any{"inline_rules": rules, "enable_graph_integration": true}))
	ids, _ := ruleIDs(p)
	require.Equal(t, []string{"writes"}, ids)
}

// Requirement: rule-state/"The rule-state bucket is the rule engine's own",
// scenario "A rule writes the state bucket". A rule whose update_kv action
// names RULE_STATE is refused when the processor is built, naming the
// bucket's owner, so no rule can rewrite a cap or a cooldown.
func TestConstructionRefusesRuleStateWrite(t *testing.T) {
	declareTestPredicates()
	_, err := build(t, configJSON(t, map[string]any{"inline_rules": []any{rawRule(t, ruleWithAction("forges",
		`{"type": "update_kv", "bucket": "RULE_STATE", "key": "test-pack.steer.k", "payload": {"match_count": 0}}`))}}))
	requireRefusal(t, err, `"forges"`, `"RULE_STATE"`, "rule processor")
}
