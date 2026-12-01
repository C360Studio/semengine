package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semengine/processor/rule/expression"
)

// The outcomes of semengine_rule_reloads_total.
const (
	reloadApplied = "applied"
	reloadRefused = "refused"
)

// ruleSet is one accepted rule set, published whole: every rule in order,
// disabled ones included, and the enabled ones split by what feeds them.
// Nothing changes a ruleSet once it is published.
type ruleSet struct {
	// defs are the set's definitions as given, rules[i] being defs[i]
	// loaded; Rules returns copies of them, as a loaded rule keeps its
	// actions apart from its definition.
	defs []Definition
	// rules are every rule of the set in order: at construction the rules
	// files in order, each file's rules in order, then the inline rules; after
	// an apply, the order given. Disabled rules are held but are never given
	// to an input.
	rules []*Rule
	// messageRules are the enabled expression rules with no entity pattern,
	// in order: the rules every message of every input is evaluated for.
	messageRules []*Rule
	// entityRules are the enabled rules with an entity pattern, in order:
	// the rules the entity input feeds.
	entityRules []*Rule
	// cronRules are the enabled cron rules, in order: the timer's entries.
	cronRules []*Rule
	// status is what DebugStatus reports for the set.
	status debugStatus
}

// loadSet loads every rule of defs with handlers, disabled ones included,
// and splits the enabled ones by what feeds them (fedRules), for a processor
// whose entity input is entityPort, empty for none, and which has a message
// input when messageInput is set. The first refusal fails it, naming the rule
// and its source, as op.
func loadSet(defs []sourcedDefinition, handlers Handlers, entityPort string, messageInput bool, op string,
) (*ruleSet, error) {
	given := make([]Definition, 0, len(defs))
	rules := make([]*Rule, 0, len(defs))
	for _, d := range defs {
		r, err := Load(d.def, d.source, handlers)
		if err != nil {
			return nil, errs.WrapInvalid(err, processorName, op, "load rule")
		}
		given, rules = append(given, d.def), append(rules, r)
	}
	messageRules, entityRules, cronRules, err := fedRules(defs, rules, entityPort, messageInput, op)
	if err != nil {
		return nil, err
	}
	return &ruleSet{defs: given, rules: rules, messageRules: messageRules, entityRules: entityRules, cronRules: cronRules,
		status: debugStatus{RulesLoaded: len(rules), RulesEnabled: len(messageRules) + len(entityRules) + len(cronRules)},
	}, nil
}

// Rules returns a copy of the live rule set's definitions in order, disabled
// ones included: the set construction loaded, or the last set ApplyRules
// accepted. Changing a returned definition, an action body included, changes
// nothing the processor runs.
func (p *Processor) Rules() []Definition {
	set := p.set.Load()
	defs := make([]Definition, len(set.defs))
	for i, def := range set.defs {
		defs[i] = cloneDefinition(def)
	}
	return defs
}

// ApplyRules makes defs, in order, the processor's live rule set, whole, or
// refuses it and changes nothing: the live set, the cron timer's entries and
// the status stay as they were. Each definition is copied through its JSON
// form, so a later change to it changes nothing the processor runs; one with
// an action not built by decoding is refused. The set is checked as
// construction checks the pack, with the handler set built then: each rule's
// Load, an ID given twice, and an enabled rule no input feeds (one on
// entities with no entity input, one on messages with no message input) are
// refused, naming the rule and its source, `apply[<i>]`. A projection
// obligation the bindings fixed at construction do not cover is refused too,
// and removing a binding's last use does not unbind it. ApplyRules does no
// I/O. It is accepted before Start, and the set Start starts with is the last
// one accepted, and while the processor runs; it is refused once Stop has
// begun. Each call counts one applied or refused activation.
//
// Work already admitted keeps its rules: a message's evaluation, an entity
// update's job and a cron tick each take the live set once, when admitted. A
// rule added or enabled is evaluated from the next delivery on, and no entity
// is replayed. An apply reads, writes and deletes no record, so a rule's
// records, a cron rule's schedule record included, are used again under its
// ID after an edit, a removal or a re-add. A cron rule whose schedule is
// unchanged keeps its timer entry; one added, or whose schedule changed,
// gets a new entry and its next-tick series, the first enabled cron rule of a
// running pack starting the timer; a removed one's series is removed. While a
// tick of a rule ID is queued or running, another tick of that ID is skipped,
// across an edit or a removal and re-add too.
func (p *Processor) ApplyRules(defs []Definition) error {
	sourced := make([]sourcedDefinition, 0, len(defs))
	for i, def := range defs {
		source := fmt.Sprintf("apply[%d]", i)
		copied, err := copyDefinition(def, source)
		if err != nil {
			p.metrics.reloads.WithLabelValues(p.packID, reloadRefused).Inc()
			return errs.WrapInvalid(err, processorName, "ApplyRules", "copy rule")
		}
		sourced = append(sourced, sourcedDefinition{def: copied, source: source})
	}
	return p.activate(sourced)
}

// activate checks defs as ApplyRules does and, accepted, publishes them as
// the live set, switching the cron timer's entries and the active-rules
// series once Start has started the rules. It counts one applied or refused
// activation.
func (p *Processor) activate(defs []sourcedDefinition) error {
	set, err := p.checkSet(defs)
	p.applyMu.Lock()
	defer p.applyMu.Unlock()
	if err == nil && p.closed {
		err = errs.WrapInvalid(fmt.Errorf("rule pack %q has stopped and takes no new rule set", p.packID),
			processorName, "ApplyRules", "lifecycle")
	}
	if err != nil {
		p.metrics.reloads.WithLabelValues(p.packID, reloadRefused).Inc()
		return err
	}
	p.set.Store(set)
	p.mu.Lock()
	run := p.run
	p.mu.Unlock()
	if run.cronStarted() {
		run.setCron(set.cronRules, time.Now())
		p.metrics.activeRules.WithLabelValues(p.packID).Set(float64(set.status.RulesEnabled))
	}
	p.metrics.reloads.WithLabelValues(p.packID, reloadApplied).Inc()
	return nil
}

// checkSet checks defs against the projection bindings fixed at
// construction, then loads them as construction does (loadSet).
func (p *Processor) checkSet(defs []sourcedDefinition) (*ruleSet, error) {
	// A pack built with no contracts is bound to none, so any reconcile
	// action is uncovered: an empty declared set, not a nil one, which would
	// derive new contracts.
	bound := p.contracts
	if bound == nil {
		bound = []projection.Contract{}
	}
	if _, err := projectionContracts(defs, bound); err != nil {
		return nil, errs.WrapInvalid(err, processorName, "ApplyRules", "projection contracts")
	}
	return loadSet(defs, p.handlers, p.entityPort, p.hasMessageInput(), "ApplyRules")
}

// startRules is Start's last step: it starts the cron timer with the live
// set's cron rules, each admitted tick running work, and sets the pack's
// active-rules series. From then on an accepted apply switches both.
func (p *Processor) startRules(runCtx context.Context, run *runState, work func(context.Context, *Rule, time.Time)) {
	p.applyMu.Lock()
	defer p.applyMu.Unlock()
	set := p.set.Load()
	run.startCron(runCtx, work, set.cronRules, time.Now())
	p.metrics.activeRules.WithLabelValues(p.packID).Set(float64(set.status.RulesEnabled))
}

// closeRules refuses every later apply; Stop calls it before draining.
func (p *Processor) closeRules() {
	p.applyMu.Lock()
	p.closed = true
	p.applyMu.Unlock()
}

// copyDefinition is def copied through its JSON form, as source. An action's
// JSON form is its body alone, so an action whose type, guard, cap key or cap
// says other than its body is refused first, naming the rule, the action and
// the key, rather than having the change dropped.
func copyDefinition(def Definition, source string) (Definition, error) {
	refuse := func(err error) (Definition, error) {
		return Definition{}, errs.Classified(errs.ErrorInvalid, fmt.Errorf("rule %q (source %s): %w", def.ID, source, err))
	}
	for list, actions := range [][]Action{def.OnEnter, def.OnExit, def.WhileTrue, def.OnRecovery, def.Actions} {
		for position, a := range actions {
			if key := actionDisagrees(a); key != "" {
				return refuse(fmt.Errorf("%s[%d]: its %q differs from its body: change an action by changing its JSON "+
					"and decoding it", actionListOrder[list], position, key))
			}
		}
	}
	data, err := json.Marshal(def)
	if err != nil {
		return refuse(err)
	}
	return DecodeDefinition(data, source)
}

// actionDisagrees returns the key of the first core field of a that differs
// from what its body says, or "" when they agree. An action with no body, or
// a body that does not decode, is left to json.Marshal and DecodeDefinition
// to refuse.
func actionDisagrees(a Action) string {
	if len(a.Body) == 0 {
		return ""
	}
	body, err := decodeAction(a.Body)
	if err != nil {
		return ""
	}
	switch {
	case a.Type != body.Type:
		return "type"
	case !sameConditions(a.When, body.When):
		return "when"
	case a.ID != body.ID:
		return "id"
	case (a.MaxIterations == nil) != (body.MaxIterations == nil) ||
		a.MaxIterations != nil && *a.MaxIterations != *body.MaxIterations:
		return "max_iterations"
	}
	return ""
}

// sameConditions says whether a and b say the same conditions, field by
// field, the compiled form aside.
func sameConditions(a, b []expression.ConditionExpression) bool {
	return slices.EqualFunc(a, b, func(x, y expression.ConditionExpression) bool {
		return x.Field == y.Field && x.Operator == y.Operator && x.Required == y.Required &&
			reflect.DeepEqual(x.Value, y.Value) && reflect.DeepEqual(x.From, y.From)
	})
}

// cloneDefinition is a deep copy of def, a decoded definition, whose
// condition values and metadata hold only what JSON decodes to.
func cloneDefinition(def Definition) Definition {
	def.Conditions = cloneConditions(def.Conditions)
	if def.Metadata != nil {
		def.Metadata = cloneJSONValue(def.Metadata).(map[string]any)
	}
	for _, list := range []*[]Action{&def.OnEnter, &def.OnExit, &def.WhileTrue, &def.OnRecovery, &def.Actions} {
		if *list == nil {
			continue
		}
		actions := make([]Action, len(*list))
		for i, a := range *list {
			a.When = cloneConditions(a.When)
			if a.MaxIterations != nil {
				limit := *a.MaxIterations
				a.MaxIterations = &limit
			}
			a.Body = bytes.Clone(a.Body)
			actions[i] = a
		}
		*list = actions
	}
	return def
}

// cloneConditions is a deep copy of conditions.
func cloneConditions(conditions []expression.ConditionExpression) []expression.ConditionExpression {
	if conditions == nil {
		return nil
	}
	cloned := make([]expression.ConditionExpression, len(conditions))
	for i, c := range conditions {
		c.Value, c.From = cloneJSONValue(c.Value), cloneJSONValue(c.From)
		cloned[i] = c
	}
	return cloned
}

// cloneJSONValue is a deep copy of v, a value JSON decodes to: its objects
// and arrays are copied, and every other value is immutable.
func cloneJSONValue(v any) any {
	switch v := v.(type) {
	case map[string]any:
		cloned := maps.Clone(v)
		for k, element := range cloned {
			cloned[k] = cloneJSONValue(element)
		}
		return cloned
	case []any:
		cloned := make([]any, len(v))
		for i, element := range v {
			cloned[i] = cloneJSONValue(element)
		}
		return cloned
	default:
		return v
	}
}
