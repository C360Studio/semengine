package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

var (
	_ component.Discoverable        = (*Processor)(nil)
	_ component.DebugStatusProvider = (*Processor)(nil)
)

// Processor is the rule processor component. It is built from its
// configuration by the factory Register or RegisterWith registers, which
// reads and checks every rule of the pack, disabled ones included, so a pack
// holding a rule that cannot run never boots. ApplyRules replaces the rule
// set while it runs; everything else is fixed at construction.
type Processor struct {
	// inputs are the input ports, the nats and jetstream ports the processor
	// reads messages from and the entity input, in the order given, and
	// outputs the ports its actions send on, fixed at construction.
	inputs  []component.Port
	outputs []component.Port
	// entityPort names the entity input, empty when the processor has none.
	// startupAttempts and startupInterval bound Start's wait for
	// ENTITY_STATES when it has one, zero taking the follower's default, and
	// then how long it asks graph-ingest for an answer (graphIngestWait);
	// debounceDelay, above 0, is the window
	// an entity's live writes are folded in.
	entityPort      string
	startupAttempts int
	startupInterval time.Duration
	debounceDelay   time.Duration
	// decoder decodes a message input's messages through the product's
	// payload registry; nil when the processor has no message input.
	decoder *message.Decoder
	// maxLiveDeliveries is the max_live_deliveries setting, nil when not
	// given: each jetstream input then takes its own default.
	maxLiveDeliveries *int

	// contracts are the pack's projection contracts, given in the
	// configuration or derived from its rules, worked out once.
	contracts []projection.Contract
	// handlers is the action handler set every rule is loaded with, built
	// at construction.
	handlers Handlers
	// boot are the pack's file and inline rules as construction decoded
	// them, in order: the baseline the config manager overlays stored rules
	// on.
	boot []sourcedDefinition
	// set is the live rule set: the one construction loaded, then the last
	// one ApplyRules accepted. A delivery reads it once, when admitted.
	set atomic.Pointer[ruleSet]
	// applyMu orders applies with Start's last step and with Stop; it is
	// never held during I/O. closed, which it guards, is set once Stop has
	// begun, after which an apply is refused.
	applyMu sync.Mutex
	closed  bool

	// client is the NATS connection Start acquires RULE_STATE and sends the
	// actions' outputs over; the component manager owns it.
	client *natsclient.Client
	// packID names the rule pack: its records' key prefix and its binding.
	packID string
	// lifecycleManager is the manager the product registered, nil for none;
	// the handler set has lifecycle actions on exactly when it is set.
	lifecycleManager LifecycleManager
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
	// sets both once they are built; Stop drops them.
	executor *actionExecutor
	states   *StateTracker
	// run is the message path Start started: its run context's cancel, its
	// lanes, inputs and delivery helpers. Set by Start before any input is
	// bound; a Stop that has joined all of it drops it.
	run *runState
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

// newProcessor builds the processor from cfg, whose ports resolveConfig
// resolved, over deps' NATS client, which it does not use until Start. With a
// message input it needs deps' payload registry to decode messages, and
// refuses construction without one. It reads each rules file once, decodes
// every rule, works out the pack's projection contracts, builds the handler
// set and loads every rule, disabled ones included; the first refusal fails
// construction. Only once every rule has loaded does it refuse an enabled
// rule no input feeds, so a broken rule is named for what is wrong with it:
// an enabled rule on entities when there is no entity input, and an enabled
// rule on messages when there is no message input; and an entity input when
// no rule, enabled or not, has an entity pattern. An enabled cron rule is fed
// by the processor's timer and needs no input. Its collectors
// are registered on deps' metrics registry, or nowhere when it is nil; a
// registration the registry refuses fails construction.
func newProcessor(cfg config, ports resolvedPorts, deps component.Dependencies, ext Extensions) (*Processor, error) {
	var decoder *message.Decoder
	if ports.hasMessageInput() {
		if deps.PayloadRegistry == nil {
			return nil, errs.WrapInvalid(errors.New(
				"the processor has a message input and no payload registry to decode its messages; give the component one"),
				processorName, "create", "payload registry")
		}
		decoder = message.NewDecoder(deps.PayloadRegistry)
	}
	defs, err := readDefinitions(cfg)
	if err != nil {
		return nil, err
	}
	contracts, err := projectionContracts(defs, cfg.ProjectionContracts)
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
	set, err := loadSet(defs, handlers, ports.entity, ports.hasMessageInput(), "create")
	if err != nil {
		return nil, err
	}
	if ports.entity != "" && !slices.ContainsFunc(defs, func(d sourcedDefinition) bool { return d.def.Entity.Pattern != "" }) {
		return nil, errs.WrapInvalid(fmt.Errorf(
			"input port %q is the entity input and no rule has an entity pattern: give a rule an entity.pattern, or remove the port",
			ports.entity), processorName, "create", "entity input")
	}
	metrics, err := newProcessorMetrics(deps.MetricsRegistry, cfg.PackID)
	if err != nil {
		return nil, errs.Wrap(err, processorName, "create", "metrics")
	}
	p := &Processor{inputs: ports.inputs, outputs: ports.outputs, decoder: decoder,
		entityPort: ports.entity, startupAttempts: cfg.StartupAttempts,
		startupInterval:   time.Duration(cfg.StartupIntervalMs) * time.Millisecond,
		debounceDelay:     time.Duration(cfg.DebounceDelayMs) * time.Millisecond,
		maxLiveDeliveries: cfg.MaxLiveDeliveries, contracts: contracts, handlers: handlers, boot: defs,
		client: deps.NATSClient, packID: cfg.PackID, lifecycleManager: ext.LifecycleManager,
		metrics: metrics, registry: deps.MetricsRegistry}
	p.set.Store(set)
	return p, nil
}

// fedRules returns the enabled rules, in order, split into the message rules
// (the expression rules with no entity pattern), the entity rules and the
// cron rules, or refuses, as op, naming the rule and its source, an enabled
// expression rule no input feeds: one on entities when entityPort is empty,
// and one on messages when messageInput is not set. A cron rule is fed by
// the timer and needs no input. rules[i] is defs[i] loaded.
func fedRules(defs []sourcedDefinition, rules []*Rule, entityPort string, messageInput bool, op string,
) (messageRules, entityRules, cronRules []*Rule, err error) {
	for i, r := range rules {
		if !r.def.Enabled {
			continue
		}
		if r.def.Type == ruleTypeCron {
			cronRules = append(cronRules, r)
			continue
		}
		onEntities := r.def.Entity.Pattern != ""
		var cause string
		switch {
		case onEntities && entityPort == "":
			cause = "the rule is enabled and runs on entities, and no entity input feeds it: give the processor a kv-watch input of every " +
				graph.BucketEntityStates + " key, or disable the rule"
		case onEntities:
			entityRules = append(entityRules, r)
			continue
		case !messageInput:
			cause = "the rule is enabled and runs on messages, and no input feeds it: give the processor a nats or jetstream input port, or disable the rule"
		default:
			messageRules = append(messageRules, r)
			continue
		}
		return nil, nil, nil, errs.WrapInvalid(fmt.Errorf("rule %q (source %s): %s", r.def.ID, defs[i].source, cause),
			processorName, op, "enabled rule")
	}
	return messageRules, entityRules, cronRules, nil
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

// hasMessageInput says whether the processor has an input other than the
// entity input: it has a decoder exactly then.
func (p *Processor) hasMessageInput() bool { return p.decoder != nil }

// entityRulesFor returns the live set's enabled entity rules whose pattern
// matches key, in order. A key that is not an entity ID matches no pattern.
func (p *Processor) entityRulesFor(key string) []*Rule {
	var matched []*Rule
	for _, r := range p.set.Load().entityRules {
		if inside, err := semtypes.MatchEntityIDPattern(r.def.Entity.Pattern, key); err == nil && inside {
			matched = append(matched, r)
		}
	}
	return matched
}

// InputPorts returns the input ports, the entity input included, fixed at
// construction.
func (p *Processor) InputPorts() []component.Port { return slices.Clone(p.inputs) }

// OutputPorts returns the output ports, fixed at construction.
func (p *Processor) OutputPorts() []component.Port { return slices.Clone(p.outputs) }

// Health reports the shell's verdict (component.Lifecycle.Health): degraded,
// naming the input, once a delivery was interrupted and the processor stopped
// taking input, until it is restarted; and degraded while the entity input's
// follower names a stuck state (follower.Follower.Stuck): a lost feed,
// damaged entities, or a failed status read.
func (p *Processor) Health() component.HealthStatus {
	p.mu.Lock()
	run := p.run
	p.mu.Unlock()
	return p.lifecycle.Health(run.stuck()...)
}

// DataFlow reports the shell's counts (component.Lifecycle.DataFlow).
func (p *Processor) DataFlow() component.FlowMetrics { return p.lifecycle.DataFlow() }

// DebugStatus reports how many rules the live set holds, disabled ones
// included, and how many are enabled, as the JSON object
// {"rules_loaded": n, "rules_enabled": m}. It reads the published set, so it
// never waits for Start, Stop or an apply.
func (p *Processor) DebugStatus() any { return p.set.Load().status }

// Initialize marks the processor initialized; it does no I/O.
func (p *Processor) Initialize() error { return p.lifecycle.Initialize() }

// Start refuses as component.Lifecycle does: before Initialize, with a nil or
// ended context, and on a second call, the processor starting once. It then
// refuses, before any I/O and naming the pack, a pack whose projection
// contracts were never given a predicate reconciler. It acquires RULE_STATE as
// its owner and builds the publisher, the KV writer, the triple writer when
// graph integration is on, and the executor, once, its firing counters on the
// processor's metrics registry, and the rule-event sender when an output port
// is named rule_events. An error acquiring the bucket fails Start,
// which then holds nothing. With an entity input it then opens the
// ENTITY_STATES follower, waiting startup_attempts times startup_interval_ms
// for the bucket; a bucket still absent fails Start, classified transient,
// holding nothing. When an enabled rule can write the graph (canWriteGraph)
// it then waits until graph-ingest answers requests (awaitGraphIngest), so that
// no rule fires while its write would be refused. After as long again without
// an answer it stops asking, counts the start, logs a Warn and goes on. ctx
// ending during the wait fails Start, classified transient, holding nothing.
// Neither ends a request held by a write the server is not reading, which can
// make the wait longer (ADR-112). The live set is read once for this. When
// graph-ingest does not take a request later, a restart of it or a first
// graph-writing rule applied before it answers, the request waits as long and is
// sent again (graphRetry). It then creates the run context, the keyed pool on it,
// and binds every message input: a core subscription for each nats input,
// the pack's durable consumer for each jetstream input, whose stream must
// exist. A failure there fails Start, and the cleanup stops and joins what
// was bound. It then runs the follower under a child of the run context.
// With enabled cron rules in the live set it then reads each one's record
// under ctx and reports the ticks missed since its last handled tick
// (reportMissedTicks): a missing record is a first start, and any other
// failed read or decode fails Start naming the rule, and the cleanup stops
// what was started. Last it starts the rules (startRules): the cron timer,
// one entry per enabled cron rule of the live set, each rule's next-tick
// series set, and the pack's active-rules series set to the live set's
// enabled rules, cron rules included. From then on an accepted ApplyRules
// switches both; Stop removes them.
//
// ctx bounds Start only: the inputs' work runs under the run context, which
// only Stop ends, so ending ctx after Start returned stops nothing (ADR-113).
func (p *Processor) Start(ctx context.Context) error {
	return p.lifecycle.Start(ctx, p.start, p.cleanup)
}

// start builds what the processor runs actions with, then starts the message
// path. A failure before the message path leaves nothing to release; once the
// run state is set, the cleanup releases it.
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
	retry := &graphRetry{packID: p.packID, limit: graphIngestWait(p.startupAttempts, p.startupInterval)}
	deps := executorDeps{publisher: publisher, kv: kv, registry: p.registry, packID: p.packID, retry: retry}
	// Each optional writer is assigned only where it was built: an interface
	// holding a nil pointer would pass the executor's checks and fail at the
	// first write.
	if p.handlers.tripleWrites {
		triples, err := newTripleWriter(p.client)
		if err != nil {
			return errs.Wrap(err, processorName, "Start", "triple writer")
		}
		triples.retry = retry
		deps.triples = triples
	}
	if len(p.contracts) > 0 {
		deps.reconciler = reconciler
	}
	if p.lifecycleManager != nil {
		deps.lifecycle = p.lifecycleManager
	}
	if p.entityPort != "" {
		deps.deadlines = &natsDeadlines{client: p.client, packID: p.packID,
			armed: p.metrics.deadlines.WithLabelValues(p.packID, deadlineArmed)}
	}
	executor, err := newActionExecutor(p.handlers, deps)
	if err != nil {
		return errs.Wrap(err, processorName, "Start", "action executor")
	}
	states := NewStateTracker(p.client.NewKVStore(bucket), p.packID)
	var entity *entityInput
	if p.entityPort != "" {
		if entity, err = p.openEntityInput(ctx); err != nil {
			return err
		}
	}
	if err := p.awaitGraphIngest(ctx, retry); err != nil {
		return err
	}
	// The run context: Start's values without its cancellation, ended only
	// by the cleanup, once everything running under it has been joined.
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	events := newRuleEvents(p.outputs, publisher, p.packID, p.metrics.ruleEvents)
	run, err := newRunState(runCtx, cancel, p, executor, states, events, entity)
	if err != nil {
		cancel()
		return errs.Wrap(err, processorName, "Start", "keyed pool")
	}
	retry.inputStopped = run.inputStopped
	p.mu.Lock()
	p.executor, p.states, p.run = executor, states, run
	p.mu.Unlock()
	if err := p.bindInputs(ctx, runCtx, run); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return errs.WrapTransient(err, processorName, "Start", "context ended during startup")
	}
	run.follow(runCtx)
	if err := p.reportMissedTicks(ctx, states, p.set.Load().cronRules); err != nil {
		return err
	}
	p.startRules(runCtx, run, run.runTick)
	return nil
}

// Stop is component.Lifecycle's Stop. Any Stop with a non-nil ctx, one
// before Start included, first refuses every later ApplyRules. It then stops
// the cron timer, so it admits no tick, then stops the entity input's watch and joins its
// follower, stops every input taking messages, lets each admitted cron tick
// and accepted message finish its rules, actions, save and settlement, joins
// the consumers' handlers, the delivery helpers, the timer's tick callbacks
// and the lanes, then ends the run context and returns nil; a repeated Stop
// is a no-op. If ctx
// ends first it returns that error, leaves the run context live and keeps
// what it holds, and a later Stop takes up the same waits.
func (p *Processor) Stop(ctx context.Context) error {
	// Every Stop the shell accepts closes activation, one before Start
	// included, which the shell takes without running the cleanup.
	if ctx != nil {
		p.closeRules()
	}
	return p.lifecycle.Stop(ctx)
}

// cleanup refuses every later apply, drains the message path, then removes
// the pack's active-rules and next-tick series and drops what start built. A drain that ctx cuts short keeps
// everything for the next Stop.
func (p *Processor) cleanup(ctx context.Context) error {
	p.closeRules()
	p.mu.Lock()
	run := p.run
	p.mu.Unlock()
	if run != nil {
		if err := run.drain(ctx); err != nil {
			return errs.Wrap(err, processorName, "Stop", "drain the message path")
		}
		run.removeNextTicks()
	}
	p.metrics.activeRules.DeleteLabelValues(p.packID)
	p.mu.Lock()
	p.executor, p.states, p.run = nil, nil, nil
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
// was built with. The processor can make one call of the reconciler again for the
// same action, after a revision mismatch or while graph-ingest does not take
// requests, so a call must be safe to repeat (projection.PredicateReconciler).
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
