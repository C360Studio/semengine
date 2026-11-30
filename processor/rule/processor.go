package rule

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
)

var _ component.Discoverable = (*Processor)(nil)

// Processor is the rule processor component. It is built from its
// configuration by the factory Register or RegisterWith registers, which
// reads and checks every rule of the pack, disabled ones included, so a pack
// holding a rule that cannot run never boots.
type Processor struct {
	outputs []component.Port

	// contracts are the pack's projection contracts, given in the
	// configuration or derived from its rules, worked out once.
	contracts []projection.Contract
	// handlers is the action handler set every rule was loaded with.
	handlers Handlers
	// rules are every rule of the pack in load order: the rules files in
	// order, each file's rules in order, then the inline rules. Disabled
	// rules are held but are never given to an input.
	rules []*Rule

	// lifecycle is the lifecycle state, Health and DataFlow (component.Lifecycle, ADR-108).
	lifecycle component.Lifecycle
}

// sourcedDefinition is a decoded rule with where it came from.
type sourcedDefinition struct {
	def    Definition
	source string
}

// newProcessor builds the processor from cfg, whose output ports are
// outputs. It reads each rules file once, decodes every rule, works out the
// pack's projection contracts, builds the handler set and loads every rule,
// disabled ones included; the first refusal fails construction. Only once
// every rule has loaded does it refuse an enabled rule, which no input feeds
// yet, so a broken rule is named for what is wrong with it.
func newProcessor(cfg config, outputs []component.Port, ext Extensions) (*Processor, error) {
	defs, err := readDefinitions(cfg)
	if err != nil {
		return nil, err
	}
	plain := make([]Definition, len(defs))
	for i, d := range defs {
		plain[i] = d.def
	}
	contracts, err := projectionContracts(plain, cfg.ProjectionContracts)
	if err != nil {
		return nil, errs.WrapInvalid(err, processorName, "create", "projection contracts")
	}
	handlers, err := newHandlers(ext.Handlers, HandlerConfig{
		TripleWrites:     cfg.EnableGraphIntegration,
		LifecycleActions: ext.LifecycleManager != nil,
	}, contracts)
	if err != nil {
		return nil, errs.WrapInvalid(err, processorName, "create", "action handlers")
	}
	rules := make([]*Rule, 0, len(defs))
	for _, d := range defs {
		r, err := Load(d.def, d.source, handlers)
		if err != nil {
			return nil, errs.WrapInvalid(err, processorName, "create", "load rule")
		}
		rules = append(rules, r)
	}
	// shortcut: every enabled rule is refused, until the processor reads messages and watches entities
	for _, d := range defs {
		if d.def.Enabled {
			return nil, errs.WrapInvalid(fmt.Errorf(
				"rule %q (source %s): the rule is enabled, and no input feeds it: the rule processor reads no input yet; disable the rule",
				d.def.ID, d.source), processorName, "create", "enabled rule")
		}
	}
	return &Processor{outputs: outputs, contracts: contracts, handlers: handlers, rules: rules}, nil
}

// readDefinitions decodes the pack's rules: each rules file's, read once and
// in order, then the inline rules. A file whose first non-space byte is `[`
// holds an array, each element with the source `<path>[<i>]`; any other holds
// one rule object, with the path as its source. An inline rule's source is
// `inline_rules[<i>]`.
func readDefinitions(cfg config) ([]sourcedDefinition, error) {
	refuse := func(err error) ([]sourcedDefinition, error) {
		return nil, errs.WrapInvalid(err, processorName, "create", "read rules")
	}
	var defs []sourcedDefinition
	decode := func(data []byte, source string) error {
		def, err := DecodeDefinition(data, source)
		if err != nil {
			return err
		}
		defs = append(defs, sourcedDefinition{def: def, source: source})
		return nil
	}
	for _, path := range cfg.RulesFiles {
		data, err := os.ReadFile(path)
		if err != nil {
			return refuse(fmt.Errorf("rules file %s: %w", path, err))
		}
		if !bytes.HasPrefix(bytes.TrimLeft(data, " \t\r\n"), []byte("[")) {
			if err := decode(data, path); err != nil {
				return refuse(err)
			}
			continue
		}
		var elements []json.RawMessage
		if err := json.Unmarshal(data, &elements); err != nil {
			return refuse(fmt.Errorf("rules file %s: not a JSON array of rules: %w", path, err))
		}
		for i, element := range elements {
			if err := decode(element, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return refuse(err)
			}
		}
	}
	for i, element := range cfg.InlineRules {
		if err := decode(element, fmt.Sprintf("inline_rules[%d]", i)); err != nil {
			return refuse(err)
		}
	}
	return defs, nil
}

// InputPorts returns no port: the processor reads no input yet.
func (p *Processor) InputPorts() []component.Port { return nil }

// OutputPorts returns the output ports, fixed at construction.
func (p *Processor) OutputPorts() []component.Port { return slices.Clone(p.outputs) }

// Health reports the shell's verdict (component.Lifecycle.Health).
func (p *Processor) Health() component.HealthStatus { return p.lifecycle.Health() }

// DataFlow reports the shell's counts (component.Lifecycle.DataFlow).
func (p *Processor) DataFlow() component.FlowMetrics { return p.lifecycle.DataFlow() }
