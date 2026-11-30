package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semengine/processor/rule/expression"
)

// The built-in action types. A product adds its own through NewHandlers.
const (
	// ActionTypePublish publishes the rule envelope to a NATS subject.
	ActionTypePublish = "publish"
	// ActionTypeAddTriple adds a rule statement to an existing entity.
	ActionTypeAddTriple = "add_triple"
	// ActionTypeRemoveTriple clears the rule statements of a predicate,
	// leaving other writers' statements.
	ActionTypeRemoveTriple = "remove_triple"
	// ActionTypeUpdateTriple makes one statement the rule statement of a
	// predicate, leaving other writers' statements.
	ActionTypeUpdateTriple = "update_triple"
	// ActionTypeReconcilePredicates replaces, or clears, the selected
	// predicate through the rule pack's bound projection target, which
	// reconciles the whole named group and leaves predicates outside it
	// alone. An empty object clears the group.
	ActionTypeReconcilePredicates = "reconcile_predicates"
	// ActionTypeUpdateKV writes JSON to a named KV bucket, optionally merging
	// it into the stored document.
	ActionTypeUpdateKV = "update_kv"
	// ActionTypeLifecycleTransition moves a lifecycle-managed entity to a new
	// phase, with optional set operations in the same update.
	ActionTypeLifecycleTransition = "lifecycle_transition"
	// ActionTypeLifecycleComplete moves a lifecycle-managed entity to the
	// first terminal phase reachable from its current phase.
	ActionTypeLifecycleComplete = "lifecycle_complete"
	// ActionTypeLifecycleFail moves a lifecycle-managed entity to its declared
	// failed phase, carrying the reason.
	ActionTypeLifecycleFail = "lifecycle_fail"
)

// builtinActionTypes lists every built-in type, for NewHandlers.
var builtinActionTypes = []string{
	ActionTypePublish,
	ActionTypeAddTriple,
	ActionTypeRemoveTriple,
	ActionTypeUpdateTriple,
	ActionTypeReconcilePredicates,
	ActionTypeUpdateKV,
	ActionTypeLifecycleTransition,
	ActionTypeLifecycleComplete,
	ActionTypeLifecycleFail,
}

// Action is one action of a rule. Body is the action: the JSON object as
// written, kept byte for byte by the decode and written back by MarshalJSON.
// Type, When, ID and MaxIterations are read-only copies of the four keys the
// engine reads, filled by the decode from Body; every other key in Body
// belongs to the handler of the action's type. Build an Action by decoding
// its JSON, never as a Go literal: changing a copied field changes nothing
// the action does, and loading refuses an action whose fields differ from
// its Body.
type Action struct {
	// Type is the `type` key: the name of the handler that checks and runs
	// the action.
	Type string

	// When is the `when` key: an optional guard. All its conditions must
	// match for the action to run; an action without one always runs. A
	// field resolves as in the rule's own conditions: `$state.<field>` and
	// `$prev.<field>` read the rule's match state, `$message.<path>` the
	// inbound message, and a bare name the entity's triples first, then the
	// message. As in the rule's conditions, Load refuses a bare name that is
	// not a declared predicate, or is a rule-opaque one.
	When []expression.ConditionExpression

	// ID is the `id` key: an optional firing-cap key. Without it the key is a
	// hash of the rule ID and the whole Body, so any edit to the action
	// starts a fresh count. Set it to keep a count across edits, or to share
	// one count between actions.
	ID string

	// MaxIterations is the `max_iterations` key: the firing cap, the most
	// times the rule processor that runs rules may fire the action for one
	// rule and entity match. Absent (nil) means defaultActionMaxIterations,
	// 0 means no cap. Load refuses a negative value.
	MaxIterations *int

	// Body is the action's JSON object as written.
	Body json.RawMessage
}

// actionCore holds the four keys the engine reads from an action's body.
type actionCore struct {
	Type          string                           `json:"type"`
	When          []expression.ConditionExpression `json:"when"`
	ID            string                           `json:"id"`
	MaxIterations *int                             `json:"max_iterations"`
}

// UnmarshalJSON keeps data as the action's Body and fills the four core
// fields from it. A key repeated in any object of the body is refused, naming
// the key and its object's path. A key in a `when` condition that a condition
// does not declare, or declares with another case, is refused, naming
// `when[<i>]`; any other key is left to the handler of the action's type.
func (a *Action) UnmarshalJSON(data []byte) error {
	decoded, err := decodeAction(data)
	if err != nil {
		return err
	}
	*a = decoded
	return nil
}

// MarshalJSON writes the action's Body. It refuses an action with no Body,
// which was not built by decoding.
func (a Action) MarshalJSON() ([]byte, error) {
	if len(a.Body) == 0 {
		return nil, errors.New("action has no body: build an action by decoding its JSON")
	}
	return a.Body, nil
}

// decodeAction is the one reading of an action's body: it returns the action
// whose core fields are what body says, with a copy of body as its Body.
// Core keys, and the keys of each `when` condition, are matched exactly as
// written.
func decodeAction(body []byte) (Action, error) {
	if err := checkNoDuplicateKeys(body, "action"); err != nil {
		return Action{}, err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		return Action{}, fmt.Errorf("action: %w", err)
	}
	if keys == nil {
		return Action{}, errors.New("action: must be a JSON object, not null")
	}
	var core actionCore
	for _, field := range []struct {
		key string
		dst any
	}{
		{"type", &core.Type},
		{"id", &core.ID},
		{"max_iterations", &core.MaxIterations},
	} {
		raw, ok := keys[field.key]
		if !ok {
			continue
		}
		if err := json.Unmarshal(raw, field.dst); err != nil {
			return Action{}, fmt.Errorf("action key %q: %w", field.key, err)
		}
	}
	if raw, ok := keys["when"]; ok {
		var conds []json.RawMessage
		if err := json.Unmarshal(raw, &conds); err != nil {
			return Action{}, fmt.Errorf("action key %q: %w", "when", err)
		}
		for i, condRaw := range conds {
			var cond expression.ConditionExpression
			decoder := json.NewDecoder(bytes.NewReader(condRaw))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&cond); err != nil {
				return Action{}, fmt.Errorf("when[%d]: %w", i, err)
			}
			if err := checkObjectKeys(condRaw, conditionKeys); err != nil {
				return Action{}, fmt.Errorf("when[%d]: %w", i, err)
			}
			core.When = append(core.When, cond)
		}
	}
	return Action{
		Type:          core.Type,
		When:          core.When,
		ID:            core.ID,
		MaxIterations: core.MaxIterations,
		Body:          append(json.RawMessage(nil), body...),
	}, nil
}

// ActionHandler checks and runs the actions of one type. Check runs when a
// rule loads: it reads only the action, never a dependency, and does no I/O;
// it refuses a body the type cannot run. Run runs the action when its rule
// fires, with the execution context of that evaluation, and changes the world
// only through out, which publishes and adds triples for it (see Outputs). An
// error Run returns reaches the rule processor wrapped, naming the rule and
// the type, so errors.Is and errors.As still find it: a *DenyVerdict, or an
// error classified transient, keeps its meaning.
type ActionHandler interface {
	Check(a Action) error
	Run(ctx context.Context, a Action, ec *ExecutionContext, out Outputs) error
}

// HandlerConfig holds the settings a handler set is built with. Its zero
// value writes no triples and moves no lifecycle participant.
type HandlerConfig struct {
	// TripleWrites lets the set's actions write the graph. Off, Load refuses
	// every add_triple, remove_triple and update_triple action, and a product
	// handler's Outputs.AddTriple fails when it runs.
	TripleWrites bool
	// LifecycleActions lets the set's lifecycle_transition, lifecycle_complete
	// and lifecycle_fail actions move participants through the rule
	// processor's lifecycle manager. On, the executor needs that manager; off,
	// Load refuses every such action, saying the rule processor has no
	// lifecycle manager, and the executor refuses a manager.
	LifecycleActions bool
}

// Handlers is the set of action types a rule may use, with the handler for
// each, whether its actions may write triples or move lifecycle participants,
// and the projection targets its reconcile actions may name. NewHandlers is
// the only exported way to build one; a zero Handlers is not a set.
type Handlers struct {
	byType           map[string]ActionHandler
	tripleWrites     bool
	lifecycleActions bool
	// targets is nil when the set holds no projection contracts, as every
	// set NewHandlers builds.
	targets *projectionTargetIndex
}

// NewHandlers builds the handler set: the built-in types plus the product's,
// with the settings in cfg. It refuses a product type named exactly as a
// built-in one, an empty name and a nil handler, classified invalid and
// naming the type. Later changes to product do not change the set. The set
// holds no projection contracts, so Load refuses every reconcile_predicates
// action: only the rule processor, which owns its pack's contracts, builds a
// set that holds them.
func NewHandlers(product map[string]ActionHandler, cfg HandlerConfig) (Handlers, error) {
	return newHandlers(product, cfg, nil)
}

// newHandlers builds the handler set as NewHandlers does, holding the
// projection contracts given: the rule processor builds its set with its
// pack's. A non-empty set of contracts must pass projection.ValidateContracts;
// the set keeps its own copy, so a later change to contracts changes nothing
// it checks. No contracts, nil or empty, gives a set that refuses every
// reconcile action.
func newHandlers(product map[string]ActionHandler, cfg HandlerConfig, contracts []projection.Contract) (Handlers, error) {
	targets, err := buildProjectionTargetIndex(contracts)
	if err != nil {
		return Handlers{}, err
	}
	byType := make(map[string]ActionHandler, len(builtinActionTypes)+len(product))
	for _, name := range builtinActionTypes {
		byType[name] = builtinHandler{
			actionType: name, tripleWrites: cfg.TripleWrites, lifecycleActions: cfg.LifecycleActions, targets: targets,
		}
	}
	names := make([]string, 0, len(product))
	for name := range product {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		handler := product[name]
		switch {
		case name == "":
			return Handlers{}, errs.Classified(errs.ErrorInvalid,
				errors.New("action handler: a type name must not be empty"))
		case handler == nil:
			return Handlers{}, errs.Classified(errs.ErrorInvalid,
				fmt.Errorf("action handler %q: the handler is nil", name))
		}
		if _, builtin := byType[name]; builtin {
			return Handlers{}, errs.Classified(errs.ErrorInvalid,
				fmt.Errorf("action handler %q: the name is a built-in action type", name))
		}
		byType[name] = handler
	}
	return Handlers{
		byType: byType, tripleWrites: cfg.TripleWrites, lifecycleActions: cfg.LifecycleActions, targets: targets,
	}, nil
}
