package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sync"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
)

var (
	_ component.Discoverable        = (*Processor)(nil)
	_ component.DebugStatusProvider = (*Processor)(nil)
)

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

	// client is the NATS connection Start acquires RULE_STATE and sends the
	// actions' outputs over; the component manager owns it.
	client *natsclient.Client
	// packID names the rule pack: its records' key prefix and its binding.
	packID string
	// lifecycleManager is the manager the product registered, nil for none;
	// the handler set has lifecycle actions on exactly when it is set.
	lifecycleManager LifecycleManager
	// status is what DebugStatus reports, fixed at construction.
	status debugStatus
	// metrics are the processor's collectors; registry is the metrics
	// registry they were registered on, which Start hands the executor, nil
	// for none.
	metrics  processorMetrics
	registry *metric.MetricsRegistry

	// lifecycle is the lifecycle state, Health and DataFlow (component.Lifecycle, ADR-108).
	lifecycle component.Lifecycle

	// mu guards the binding and what Start built. It is never held during
	// I/O.
	mu sync.Mutex
	// reconciler is the pack's predicate reconciler, set once by
	// SetPredicateReconciler; nil until then.
	reconciler projection.PredicateReconciler
	// bindingRead is set when Start reads the reconciler to build the
	// executor, after which SetPredicateReconciler is refused, so the executor
	// keeps the reconciler it was built with.
	bindingRead bool
	// executor runs the pack's actions, and states holds its records. Start
	// sets both once everything is built; Stop drops them.
	executor *actionExecutor
	states   *StateTracker
}

// debugStatus is the rule processor's debug status: how many rules it loaded,
// disabled ones included, and how many of them are enabled.
type debugStatus struct {
	RulesLoaded  int `json:"rules_loaded"`
	RulesEnabled int `json:"rules_enabled"`
}

// sourcedDefinition is a decoded rule with where it came from.
type sourcedDefinition struct {
	def    Definition
	source string
}

// newProcessor builds the processor from cfg, whose output ports are
// outputs, over client, which it does not use until Start. It reads each rules file once, decodes every rule, works out the
// pack's projection contracts, builds the handler set and loads every rule,
// disabled ones included; the first refusal fails construction. Only once
// every rule has loaded does it refuse an enabled rule, which no input feeds
// yet, so a broken rule is named for what is wrong with it. Its collectors
// are registered on registry, or nowhere when it is nil; a registration the
// registry refuses fails construction.
func newProcessor(cfg config, outputs []component.Port, client *natsclient.Client, registry *metric.MetricsRegistry,
	ext Extensions,
) (*Processor, error) {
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
	status := debugStatus{RulesLoaded: len(rules)}
	for _, r := range rules {
		if r.def.Enabled {
			status.RulesEnabled++
		}
	}
	metrics, err := newProcessorMetrics(registry)
	if err != nil {
		return nil, errs.Wrap(err, processorName, "create", "metrics")
	}
	return &Processor{outputs: outputs, contracts: contracts, handlers: handlers, rules: rules,
		client: client, packID: cfg.PackID, lifecycleManager: ext.LifecycleManager,
		status: status, metrics: metrics, registry: registry}, nil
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

// DebugStatus reports how many rules the processor loaded, disabled ones
// included, and how many are enabled, as the JSON object
// {"rules_loaded": n, "rules_enabled": m}. Both are fixed at construction, so
// it never waits for Start or Stop.
func (p *Processor) DebugStatus() any { return p.status }

// Initialize marks the processor initialized; it does no I/O.
func (p *Processor) Initialize() error { return p.lifecycle.Initialize() }

// Start refuses as component.Lifecycle does: before Initialize, with a nil or
// ended context, and on a second call, the processor starting once. It then
// refuses, before any I/O and naming the pack, a pack whose projection
// contracts were never given a predicate reconciler. It acquires RULE_STATE as
// its owner and builds the publisher, the KV writer, the triple writer when
// graph integration is on, and the executor, once, its firing counters on the
// processor's metrics registry. An error acquiring the bucket fails Start,
// which then holds nothing. Once all is built, the pack's active-rules series
// is set to its enabled rules; Stop removes it.
//
// A started processor holds no subscription, no goroutine and no run
// context: it reads no input yet, so nothing runs between Start and Stop, and
// ending Start's context stops nothing.
func (p *Processor) Start(ctx context.Context) error {
	return p.lifecycle.Start(ctx, p.start, p.cleanup)
}

// start builds what the processor runs actions with. It holds what it built
// only once all of it is built, so a failure leaves nothing to release.
func (p *Processor) start(ctx context.Context) error {
	p.mu.Lock()
	p.bindingRead = true
	reconciler := p.reconciler
	p.mu.Unlock()
	if len(p.contracts) > 0 && reconciler == nil {
		return errs.WrapInvalid(fmt.Errorf(
			"rule pack %q has projection contracts and no predicate reconciler: the composition root calls service.ConfigureRulePackMutations before starting",
			p.packID), processorName, "Start", "predicate reconciler")
	}
	bucket, err := kvcatalog.EnsureCatalogBucket(ctx, p.client, graph.BucketRuleState)
	if err != nil {
		return errs.Wrap(err, processorName, "Start", "acquire "+graph.BucketRuleState)
	}
	publisher, err := newNATSPublisher(p.client, p.outputs, p.metrics.published)
	if err != nil {
		return err
	}
	kv, err := newNATSKVWriter(p.client)
	if err != nil {
		return errs.Wrap(err, processorName, "Start", "KV writer")
	}
	deps := executorDeps{publisher: publisher, kv: kv, registry: p.registry}
	// Each optional writer is assigned only where it was built: an interface
	// holding a nil pointer would pass the executor's checks and fail at the
	// first write.
	if p.handlers.tripleWrites {
		triples, err := newTripleWriter(p.client)
		if err != nil {
			return errs.Wrap(err, processorName, "Start", "triple writer")
		}
		deps.triples = triples
	}
	if len(p.contracts) > 0 {
		deps.reconciler = reconciler
	}
	if p.lifecycleManager != nil {
		deps.lifecycle = p.lifecycleManager
	}
	executor, err := newActionExecutor(p.handlers, deps)
	if err != nil {
		return errs.Wrap(err, processorName, "Start", "action executor")
	}
	states := NewStateTracker(p.client.NewKVStore(bucket), p.packID)
	p.mu.Lock()
	p.executor, p.states = executor, states
	p.mu.Unlock()
	p.metrics.activeRules.WithLabelValues(p.packID).Set(float64(p.status.RulesEnabled))
	return nil
}

// Stop is component.Lifecycle's Stop: it returns nil once the processor has
// released what Start built; a repeated Stop is a no-op.
func (p *Processor) Stop(ctx context.Context) error { return p.lifecycle.Stop(ctx) }

// cleanup removes the pack's active-rules series and drops what start built.
// Nothing runs, so there is nothing to wait for, and it cannot fail.
func (p *Processor) cleanup(context.Context) error {
	p.metrics.activeRules.DeleteLabelValues(p.packID)
	p.mu.Lock()
	p.executor, p.states = nil, nil
	p.mu.Unlock()
	return nil
}

// ProjectionBindings returns the pack ID and a copy of the pack's projection
// contracts, worked out at construction.
func (p *Processor) ProjectionBindings() (packID string, contracts []projection.Contract) {
	if len(p.contracts) == 0 {
		return p.packID, nil
	}
	contracts = make([]projection.Contract, len(p.contracts))
	for i, contract := range p.contracts {
		contracts[i] = contract.Clone()
	}
	return p.packID, contracts
}

// PreflightProjectionMutations returns nil: construction read and checked
// every rule and worked out the contracts, so nothing is left to check.
func (p *Processor) PreflightProjectionMutations() error { return nil }

// SetPredicateReconciler hands the pack the reconciler its reconcile actions
// write through. It refuses, classified invalid and naming the pack, a nil
// reconciler, a pack with no projection contracts, a second call, and a call
// once Start has read the binding, so the executor keeps the reconciler it
// was built with.
func (p *Processor) SetPredicateReconciler(reconciler projection.PredicateReconciler) error {
	refuse := func(cause string) error {
		return errs.WrapInvalid(fmt.Errorf("rule pack %q: %s", p.packID, cause),
			processorName, "SetPredicateReconciler", "bind")
	}
	if reconciler == nil || isNilValue(reconciler) {
		return refuse("the predicate reconciler is nil")
	}
	if len(p.contracts) == 0 {
		return refuse("the pack has no projection contracts")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.bindingRead:
		return refuse("the processor has started; its executor keeps the reconciler it was built with")
	case p.reconciler != nil:
		return refuse("the predicate reconciler is already set")
	}
	p.reconciler = reconciler
	return nil
}
