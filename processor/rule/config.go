package rule

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semengine/pkg/rulepack"
)

// config is the rule processor's configuration. It is decoded strictly from
// the component's raw configuration, so a key it does not define is refused,
// naming the key, rather than dropped.
type config struct {
	// PackID names the rule pack. Two packs on one deployment need distinct
	// IDs; replicas of one pack share it.
	PackID string `json:"pack_id" schema:"required,type:string,category:basic,description:Required stable rule-pack identity; one NATS KV token of letters digits and _ = -"`

	// Ports are the processor's ports; absent, it has the graph_mutations
	// output only. Its inputs are nats and jetstream ports, which every
	// enabled message rule reads, and at most one entity input, a kv-watch of
	// every ENTITY_STATES key, which feeds the enabled entity rules.
	Ports *component.PortConfig `json:"ports" schema:"type:ports,category:basic,description:Input ports: nats or jetstream inputs whose messages every enabled message rule reads and at most one kv-watch of every ENTITY_STATES key with no history for the entity rules; output ports for rule actions"`

	// RulesFiles are paths of JSON files, each holding one rule object or an
	// array of them, read once at construction.
	RulesFiles []string `json:"rules_files" schema:"type:array,category:basic,description:Paths to JSON rule files; each holds one rule object or an array of rules"`

	// InlineRules are rule objects written in the configuration, each decoded
	// on its own so that a refusal names its position.
	InlineRules []json.RawMessage `json:"inline_rules" schema:"type:array,category:basic,description:Rule objects written in the configuration"`

	// EnableGraphIntegration lets the pack's actions write triples.
	EnableGraphIntegration bool `json:"enable_graph_integration" schema:"type:bool,default:false,category:basic,description:Let rule actions write triples to the graph"`

	// ProjectionContracts, when present, are the pack's projection contracts
	// and must cover every reconcile_predicates action; absent, they are
	// derived from those actions. An empty array declares none.
	ProjectionContracts []projection.Contract `json:"projection_contracts" schema:"type:array,category:advanced,description:Optional explicit local projection contract; omit to derive minimal reconcile groups and statically provable entity scope from the rules' actions. Birth predicates indexing profile and message type are explicit-only"`

	// MaxLiveDeliveries bounds, for each jetstream input, the deliveries the
	// processor holds at once, redeliveries included. Nil when not given; a
	// given value below 1 is refused.
	MaxLiveDeliveries *int `json:"max_live_deliveries" schema:"type:int,min:1,category:advanced,description:Most deliveries each jetstream input holds at once (redeliveries included); omit for twice the input's max_ack_pending (taken as 1000 when that is omitted)"`

	// The keys below apply to the entity input only, and are refused
	// without one.

	// DebounceDelayMs, above 0, folds an entity's live writes within the
	// window into one evaluation of its current state.
	//
	// shortcut: admitted and not yet read, so no write is folded, until
	// entity rules are evaluated and debounce folds their live writes.
	DebounceDelayMs int `json:"debounce_delay_ms" schema:"type:int,min:0,default:0,category:advanced,description:Entity input only: fold an entity's live writes within this many milliseconds into one evaluation of its current state (0 evaluates each write)"`
	// StartupAttempts and StartupIntervalMs bound Start's wait for
	// ENTITY_STATES, which graph-ingest creates; 0 takes 30 and 500, the
	// wait of every other reader of the bucket.
	StartupAttempts   int `json:"startup_attempts" schema:"type:int,min:0,default:30,category:advanced,description:Entity input only: how many times Start looks for ENTITY_STATES before it fails"`
	StartupIntervalMs int `json:"startup_interval_ms" schema:"type:int,min:0,default:500,category:advanced,description:Entity input only: milliseconds between Start's looks for ENTITY_STATES"`
}

// The wait for ENTITY_STATES a configuration that gives none takes, the same
// as every other reader of the bucket.
const (
	defaultStartupAttempts   = 30
	defaultStartupIntervalMs = 500
)

// entityInputKeys are the configuration keys of the entity input, refused
// when the processor has none.
var entityInputKeys = []string{"debounce_delay_ms", "startup_attempts", "startup_interval_ms"}

// configKeys are the keys config declares, read from its JSON tags.
var configKeys = jsonKeys(reflect.TypeOf(config{}))

// defaultPorts are the ports of a configuration that gives none: the
// graph_mutations output, through which reconcile actions write.
func defaultPorts() *component.PortConfig {
	return &component.PortConfig{
		Outputs: []component.PortDefinition{{
			Name: "graph_mutations",
			Config: component.NATSRequestPort{
				Subject: graphmutation.SubjectFamily,
				Interface: &component.InterfaceContract{
					Type: graphmutation.InterfaceType, Version: graphmutation.InterfaceVersion,
				},
			},
			Required: true,
		}},
	}
}

// resolveConfig decodes raw and resolves its input and output ports. It
// refuses a key config does not define, data after the configuration object,
// a missing or invalid pack_id, a projection_contracts of null, a
// max_live_deliveries below 1, an input port messageInput or checkEntityInput
// refuses, a second entity input, and an entity key below 0 or given with no
// entity input, all classified invalid. It reads no file: it is the one
// derivation the port declarer and construction share, and reading the rules
// files is construction's alone.
func resolveConfig(raw json.RawMessage) (config, resolvedPorts, error) {
	refuse := func(err error, action string) (config, resolvedPorts, error) {
		return config{}, resolvedPorts{}, errs.WrapInvalid(err, processorName, "config", action)
	}
	var cfg config
	if err := component.SafeUnmarshal(raw, &cfg); err != nil {
		return refuse(err, "decode")
	}
	var keys map[string]json.RawMessage
	if len(raw) > 0 {
		// encoding/json keeps the last of two equal keys, so a repeated key
		// would let one silently override the other.
		if err := checkNoDuplicateKeys(raw, "config"); err != nil {
			return refuse(err, "decode")
		}
		if err := json.Unmarshal(raw, &keys); err != nil {
			return refuse(err, "decode")
		}
		// encoding/json matches a key without regard to case, so "PACK_ID"
		// would pass the strict decode as pack_id; a key is the processor's
		// only as config spells it.
		if err := checkExactKeys(keys, configKeys); err != nil {
			return refuse(err, "decode")
		}
		// A null decodes as an absent key would, but absent means "derive
		// the contracts" and null more likely means a template left a value
		// out.
		if value, present := keys["projection_contracts"]; present && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return refuse(errors.New("projection_contracts is null; give an array, or leave the key out to derive the contracts"),
				"projection contracts")
		}
		// Likewise absent means "the default limit", and null more likely a
		// value a template left out.
		if value, present := keys["max_live_deliveries"]; present && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return refuse(errors.New("max_live_deliveries is null; give a whole number of at least 1, or leave the key out"),
				"max_live_deliveries")
		}
	}
	if err := rulepack.ValidateID(cfg.PackID); err != nil {
		return refuse(err, "pack_id")
	}
	if cfg.MaxLiveDeliveries != nil && *cfg.MaxLiveDeliveries < 1 {
		return refuse(fmt.Errorf("max_live_deliveries %d is below 1; give at least 1, or leave the key out",
			*cfg.MaxLiveDeliveries), "max_live_deliveries")
	}
	if cfg.Ports == nil {
		cfg.Ports = defaultPorts()
	}
	var ports resolvedPorts
	for _, definition := range cfg.Ports.Inputs {
		port, err := definition.Resolve(component.DirectionInput)
		if err != nil {
			return refuse(err, "input port")
		}
		if port.Config.Kind() == component.PortKindKVWatch {
			if ports.entity != "" {
				return refuse(fmt.Errorf("input port %q is a second kv-watch input; the rule processor follows ENTITY_STATES through one, %q",
					port.Name, ports.entity), "input port")
			}
			if err := checkEntityInput(port); err != nil {
				return refuse(err, "input port")
			}
			ports.entity = port.Name
		} else if err := messageInput(cfg.PackID, port); err != nil {
			return refuse(err, "input port")
		}
		ports.inputs = append(ports.inputs, port)
	}
	values := map[string]int{"debounce_delay_ms": cfg.DebounceDelayMs, "startup_attempts": cfg.StartupAttempts,
		"startup_interval_ms": cfg.StartupIntervalMs}
	for _, key := range entityInputKeys {
		if _, present := keys[key]; !present {
			continue
		}
		if ports.entity == "" {
			return refuse(fmt.Errorf("%s applies to the entity input, and the processor has no entity input: give it a kv-watch input of every %s key, or leave %s out",
				key, graph.BucketEntityStates, key), key)
		}
		if values[key] < 0 {
			return refuse(fmt.Errorf("%s %d is below 0; give 0 or more, or leave it out", key, values[key]), key)
		}
	}
	for _, definition := range cfg.Ports.Outputs {
		port, err := definition.Resolve(component.DirectionOutput)
		if err != nil {
			return refuse(err, "output port")
		}
		ports.outputs = append(ports.outputs, port)
	}
	return cfg, ports, nil
}

// resolvedPorts are a configuration's ports, resolved, in the order given.
// entity names the entity input among inputs, empty when there is none.
type resolvedPorts struct {
	inputs, outputs []component.Port
	entity          string
}

// hasMessageInput says whether an input other than the entity input is
// among the ports.
func (r resolvedPorts) hasMessageInput() bool {
	if r.entity != "" {
		return len(r.inputs) > 1
	}
	return len(r.inputs) > 0
}

// checkEntityInput refuses a kv-watch input other than the entity input: a watch
// of every ENTITY_STATES key, latest values only, which the processor
// follows. A watch of another bucket, a key filter or history would declare
// a feed nothing reads; the enabled entity rules' patterns choose the keys.
func checkEntityInput(port component.Port) error {
	watch, ok := port.Config.(component.KVWatchPort)
	if !ok || watch.Bucket != graph.BucketEntityStates || len(watch.Keys) > 0 || watch.History {
		return fmt.Errorf("input port %q: the entity input is a kv-watch of every %s key with no history; the enabled entity rules' patterns choose the entities",
			port.Name, graph.BucketEntityStates)
	}
	return nil
}

// messageInput refuses an input port the processor cannot read messages
// from. A nats or jetstream input declares one subject, its consumer's or
// subscription's; a nats input is then admitted. A jetstream input is admitted when the
// pack's consumer can be named for it and each of its messages can be settled
// on its own with the server bounding the messages awaiting acknowledgement:
// a port name that cannot be part of a consumer name, the declared ack
// policies none and all, and a declared max_ack_pending of -1 (unlimited),
// are refused, and an omitted policy is left to the consumer configuration,
// which makes it explicit. Any other kind is refused, naming port and kind.
//
// It reads the port's declaration, not its consumer configuration: only the
// code that creates a consumer reads that, so every consumer is built in one
// place the consumer-policy guard checks.
func messageInput(packID string, port component.Port) error {
	kind := port.Config.Kind()
	if kind != component.PortKindNATS && kind != component.PortKindJetStream {
		return fmt.Errorf("input port %q (kind %s): the rule processor reads messages from nats and jetstream inputs only",
			port.Name, kind)
	}
	facts, err := port.Facts()
	if err != nil {
		return fmt.Errorf("input port %q: %w", port.Name, err)
	}
	if subjects := facts.NATSSubjects(); len(subjects) != 1 {
		return fmt.Errorf("input port %q declares %d subjects; the rule processor reads one subject per input",
			port.Name, len(subjects))
	}
	switch kind {
	case component.PortKindNATS:
		return nil
	default:
		if err := checkConsumerName(packID, port.Name); err != nil {
			return fmt.Errorf("input port %q: %w", port.Name, err)
		}
		stream, ok := facts.Stream()
		if !ok {
			return fmt.Errorf("input port %q (kind %s) declares no stream", port.Name, kind)
		}
		if policy := stream.AckPolicy(); policy == "none" || policy == "all" {
			return fmt.Errorf("input port %q: ack policy %q cannot settle each message on its own; give \"explicit\", or leave ack_policy out",
				port.Name, policy)
		}
		if pending := stream.MaxAckPending(); pending < 0 {
			return fmt.Errorf("input port %q: max_ack_pending %d leaves unacknowledged messages unbounded; give a positive bound, or leave it out",
				port.Name, pending)
		}
		return nil
	}
}

// maxConsumerNameBytes is the longest consumer name the server accepts
// (JSMaxNameLen, nats-server v2.15.3 server/jetstream_api.go:425; read, not
// probed).
const maxConsumerNameBytes = 255

// checkConsumerName refuses a port name the pack's consumer cannot be named
// with: one that is empty or holds a character nats.go refuses in a consumer
// name (white space, '.', '*', '>', '/', '\'; validateConsumerName,
// jetstream/consumer.go at nats.go v1.55.0, read, not probed), one that holds
// '-', or one making the name longer than the server accepts.
//
// A pack ID may hold '-', so the port name must not: the consumer name's
// last '-'-separated part is then the port name and the rest the pack ID,
// and no two packs' inputs share a consumer, whichever process runs them.
// Pack a-b's port c and pack a's port b-c would both be rule-a-b-c, and each
// pack would read only the messages the other did not take.
func checkConsumerName(packID, port string) error {
	if port == "" || strings.ContainsAny(port, " \t\r\n\f.*>/\\") {
		return fmt.Errorf("the name cannot be part of the consumer name %q: give a port name without white space, '.', '*', '>', '/' or '\\'",
			consumerName(packID, port))
	}
	if strings.Contains(port, "-") {
		return fmt.Errorf("the name holds '-', so the consumer name %q could be another pack's too (the port name is its last '-'-separated part): give a port name without '-', such as %q",
			consumerName(packID, port), strings.ReplaceAll(port, "-", "_"))
	}
	if name := consumerName(packID, port); len(name) > maxConsumerNameBytes {
		return fmt.Errorf("the consumer name %q is %d bytes, more than the server's %d: give a shorter port name",
			name, len(name), maxConsumerNameBytes)
	}
	return nil
}
