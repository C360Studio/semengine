package rule

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/natsclient"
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
// under instance. The NATS client is never connected: construction opens no
// connection.
func admit(t *testing.T, registry *component.Registry, instance, raw string) (*Processor, error) {
	t.Helper()
	client, err := natsclient.NewClient("")
	require.NoError(t, err)
	built, err := registry.CreateComponent(instance, types.ComponentConfig{
		Type: "processor", Name: processorName, Enabled: true, Config: json.RawMessage(raw),
	}, component.Dependencies{NATSClient: client}, nil)
	if err != nil {
		return nil, err
	}
	return built.(*Processor), nil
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
	for _, r := range p.rules {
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

// Requirement: rule-processor/"The configuration is strict", scenario "A dead
// key". Four keys that nothing would read, the keys of an entity input the
// processor does not have, and a misspelling are each refused by construction
// and by the port declarer, naming the key; the same configuration without
// the key builds, so each refusal is the key's.
func TestConfigRefusesUnknownKeys(t *testing.T) {
	mustBuild(t, configJSON(t, nil))
	_, err := DeclarePorts(json.RawMessage(configJSON(t, nil)), processorName)
	require.NoError(t, err)

	for key, value := range map[string]any{
		"message_cache":         map[string]any{"enabled": true},
		"buffer_window_size":    "10m",
		"alert_cooldown_period": "2m",
		"consumer":              map[string]any{"enabled": true},
		"entity_watch_buckets":  map[string]any{"ENTITY_STATES": []string{testEntityPattern}},
		"debounce_delay_ms":     100,
		"startup_attempts":      30,
		"startup_interval_ms":   500,
		"rule_files":            []string{"rules.json"},
	} {
		t.Run(key, func(t *testing.T) {
			raw := configJSON(t, map[string]any{key: value})
			_, err := build(t, raw)
			requireRefusal(t, err, key)
			_, err = DeclarePorts(json.RawMessage(raw), processorName)
			requireRefusal(t, err, key)
		})
	}
}

// Requirement: rule-processor/"The port declarer refuses what the raw
// configuration shows", scenario "The declarer and construction agree". Each
// configuration the raw text alone shows is wrong is refused by both, naming
// the same key or port; a rules file that does not exist is construction's
// to find, as the declarer reads no file; and an accepted configuration's
// declared ports are the constructed processor's.
func TestDeclarePortsMatchesConstruction(t *testing.T) {
	natsInput := map[string]any{"inputs": []any{
		map[string]any{"name": "zone_events", "config": map[string]any{"kind": "nats", "subject": "boids.zone.events"}},
	}}
	refused := []struct {
		name string
		raw  string
		want []string
	}{
		{"unknown key", configJSON(t, map[string]any{"rules": map[string]any{}}), []string{`"rules"`}},
		{"a key in another case", `{"pack_id": "p", "Enable_Graph_Integration": true}`, []string{`"Enable_Graph_Integration"`}},
		{"null projection_contracts in another case", `{"pack_id": "p", "Projection_Contracts": null}`, []string{`"Projection_Contracts"`}},
		{"a repeated key", `{"pack_id": "p", "enable_graph_integration": true, "pack_id": "q"}`, []string{`duplicate key "pack_id"`}},
		{"a repeated key in a port", `{"pack_id": "p", "ports": {"outputs": [{"name": "a", "name": "b",
		  "config": {"kind": "nats", "subject": "s"}}]}}`, []string{`duplicate key "name"`}},
		{"input port", configJSON(t, map[string]any{"ports": natsInput}), []string{"zone_events", "nats"}},
		{"no pack_id", `{"rules_files": []}`, []string{"pack_id"}},
		{"empty pack_id", `{"pack_id": ""}`, []string{"pack_id"}},
		{"pack_id of two tokens", `{"pack_id": "a.b"}`, []string{"pack_id", "a.b"}},
		{"pack_id too long", `{"pack_id": "` + strings.Repeat("p", 247) + `"}`, []string{"pack_id", "247"}},
		{"null projection_contracts", `{"pack_id": "p", "projection_contracts": null}`, []string{"projection_contracts", "null"}},
		{"data after the object", `{"pack_id": "p"} {"pack_id": "q"}`, []string{"after"}},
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
	for _, raw := range []string{
		configJSON(t, nil),
		configJSON(t, map[string]any{"ports": map[string]any{"outputs": []any{
			map[string]any{"name": "steering", "config": map[string]any{"kind": "nats", "subject": "boids.steering"}},
		}}}),
	} {
		declared, err := DeclarePorts(json.RawMessage(raw), processorName)
		require.NoError(t, err)
		p := mustBuild(t, raw)
		require.Equal(t, declared, component.PortConfigFrom(p.InputPorts(), p.OutputPorts()), raw)
		require.Empty(t, p.InputPorts())
	}
}

// TestDefaultPortsResolve: with no ports configured the processor declares
// one port, the graph_mutations output, a required request port on the
// graph-mutation subject family with its interface; it declares no input,
// as it reads none yet.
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

// Requirement: rule-processor/"Nothing is accepted that cannot run",
// scenarios "An enabled message rule" and "Only disabled rules". While the
// processor reads no input, an input port of each kind is refused naming the
// port and the kind, and an enabled rule on messages or on entities is refused
// naming the rule and its source and saying no input feeds it; disabled ones
// load. A rule Load refuses is refused for that, even when enabled.
func TestConstructionRefusesWhatCannotRun(t *testing.T) {
	declareTestPredicates()
	for kind, config := range map[string]map[string]any{
		"nats":      {"kind": "nats", "subject": "boids.zone.events"},
		"jetstream": {"kind": "jetstream", "subjects": []string{"events.>"}, "stream_name": "EVENTS"},
		"kv-watch":  {"kind": "kv-watch", "bucket": "ENTITY_STATES"},
	} {
		t.Run("input port "+kind, func(t *testing.T) {
			raw := configJSON(t, map[string]any{"ports": map[string]any{"inputs": []any{
				map[string]any{"name": "in_" + strings.ReplaceAll(kind, "-", "_"), "config": config},
			}}})
			_, err := build(t, raw)
			requireRefusal(t, err, "in_"+strings.ReplaceAll(kind, "-", "_"), kind, "input")
		})
	}

	for name, rule := range map[string]string{
		"enabled message rule": messageRule("on-messages", true),
		"enabled entity rule":  entityRule("on-entities", true),
	} {
		t.Run(name, func(t *testing.T) {
			raw := configJSON(t, map[string]any{"inline_rules": []any{
				rawRule(t, messageRule("off", false)), rawRule(t, rule),
			}})
			_, err := build(t, raw)
			id := map[string]string{"enabled message rule": "on-messages", "enabled entity rule": "on-entities"}[name]
			requireRefusal(t, err, id, "inline_rules[1]", "no input")
		})
	}

	t.Run("an enabled rule Load refuses is named for that", func(t *testing.T) {
		broken := `{"id": "broken", "type": "expression", "enabled": true,
		  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
		  "on_enter": [{"type": "no_such_type"}]}`
		_, err := build(t, configJSON(t, map[string]any{"inline_rules": []any{rawRule(t, broken)}}))
		requireRefusal(t, err, "broken", "no_such_type", "on_enter[0]")
		require.NotContains(t, err.Error(), "no input")
	})

	t.Run("only disabled rules", func(t *testing.T) {
		p := mustBuild(t, configJSON(t, map[string]any{"inline_rules": []any{
			rawRule(t, messageRule("off-messages", false)), rawRule(t, entityRule("off-entities", false)),
		}}))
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
