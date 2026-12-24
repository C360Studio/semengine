package rule

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/pkg/errs"
)

// processorName names the rule processor once: its registration and its
// refusals.
const processorName = "rule-processor"

// Extensions are what a product adds to the rule processor when it registers
// it: its own action types and its lifecycle manager.
type Extensions struct {
	// Handlers are the product's action types, by name, beside the built-in
	// ones. A name may not be empty or a built-in type's, and no handler may
	// be nil.
	Handlers map[string]ActionHandler
	// LifecycleManager moves lifecycle participants for the
	// lifecycle_transition, lifecycle_complete and lifecycle_fail actions.
	// Without one, a rule holding such an action is refused when the
	// processor is built.
	LifecycleManager LifecycleManager
}

// Register registers the rule processor with the built-in action types and
// no lifecycle manager. It is RegisterWith with no extensions.
func Register(registry *component.Registry) error {
	return RegisterWith(registry, Extensions{})
}

// RegisterWith registers the rule processor with the product's extensions.
// It keeps its own copy of ext.Handlers, so a later change to the map changes
// nothing registered, and refuses, classified invalid and naming the type, a
// handler NewHandlers refuses, registering nothing; it refuses a manager that
// is a nil pointer the same way. The manager, when given, must exist before
// registration: the processor's rules are checked against it when the
// processor is built.
func RegisterWith(registry *component.Registry, ext Extensions) error {
	// A nil pointer in the interface would turn lifecycle actions on with no
	// manager to run them.
	if ext.LifecycleManager != nil && isNilValue(ext.LifecycleManager) {
		return errs.WrapInvalid(fmt.Errorf("the lifecycle manager is a nil %T; give a manager or none", ext.LifecycleManager),
			processorName, "RegisterWith", "lifecycle manager")
	}
	product := maps.Clone(ext.Handlers)
	if _, err := NewHandlers(product, HandlerConfig{}); err != nil {
		return errs.WrapInvalid(err, processorName, "RegisterWith", "product action handlers")
	}
	return registry.Register(component.Registration{
		Name:        processorName,
		Type:        "processor",
		Protocol:    "rule",
		Domain:      "semantic",
		Description: "Rule processor: loads and checks a rule pack",
		Version:     "1.0.0",
		Schema:      schema,
		Factory:     newFactory(Extensions{Handlers: product, LifecycleManager: ext.LifecycleManager}),
		Ports:       DeclarePorts,
	})
}

// DeclarePorts is the rule processor's component.PortDeclarer: the ports the
// processor built from rawConfig reports. It refuses what the raw
// configuration alone shows is wrong, as construction does (what
// component.ValidateFactoryConfig refuses, data after the object included, an
// unknown key, a missing or invalid pack_id, a projection_contracts of null, a
// max_live_deliveries below 1, an input port that is not a nats or jetstream
// input, a jetstream input acknowledging none or all or with an unlimited
// max_ack_pending), and reads no rules file.
func DeclarePorts(rawConfig json.RawMessage, _ string) (component.PortConfig, error) {
	_, ports, err := resolveConfig(rawConfig)
	if err != nil {
		return component.PortConfig{}, err
	}
	return component.PortConfigFrom(ports.inputs, ports.outputs), nil
}

// isNilValue reports whether v, a non-nil interface value, holds a nil
// pointer, map, slice, function or channel.
func isNilValue(v any) bool {
	value := reflect.ValueOf(v)
	switch value.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return value.IsNil()
	}
	return false
}

// newFactory is the rule processor's factory, building with ext, whose
// handlers RegisterWith has already copied and checked.
func newFactory(ext Extensions) component.Factory {
	return func(rawConfig json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
		if deps.NATSClient == nil {
			return nil, errs.WrapInvalid(errors.New("no NATS client"), processorName, "create", "dependencies")
		}
		cfg, ports, err := resolveConfig(rawConfig)
		if err != nil {
			return nil, err
		}
		return newProcessor(cfg, ports, deps, ext)
	}
}
