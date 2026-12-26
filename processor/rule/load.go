package rule

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	cronlib "github.com/robfig/cron/v3"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semengine/processor/rule/expression"
	"github.com/c360studio/semengine/vocabulary"
)

// The rule types a definition may name.
const (
	ruleTypeExpression = "expression"
	ruleTypeCron       = "cron"
)

// Rule is a definition that Load has checked: every condition and every
// action `when` passed the field check and compiled, and every action passed
// its handler's check.
type Rule struct {
	// def is the definition with its conditions compiled. Its action lists
	// are empty: the checked actions are in the lists below.
	def Definition

	// cooldown is def.Cooldown parsed, 0 for none.
	cooldown time.Duration

	// schedule is a cron rule's def.Schedule parsed, so the timer is built
	// from it without parsing again; nil for an expression rule.
	schedule cronlib.Schedule

	// deadline is def.Deadline parsed, 0 for none.
	deadline time.Duration

	onEnter    []loadedAction
	onExit     []loadedAction
	whileTrue  []loadedAction
	onRecovery []loadedAction
	actions    []loadedAction
	onDeadline []loadedAction

	// unreadableReported holds the payload types this rule has reported it
	// cannot read (reportUnreadable). Messages are matched concurrently.
	unreadableReported sync.Map
	// unkeyedReported is set once this rule has reported being evaluated
	// for an unkeyed message (reportUnkeyed).
	unkeyedReported atomic.Bool
}

// loadedAction is a checked action, its `when` compiled, with the key its
// firing count is kept under.
type loadedAction struct {
	Action
	key string
}

// Load checks def and returns the rule ready to run, or refuses it. source
// names where def came from (a rules file's path, `inline_rules[<index>]`,
// `rules.<pack_id>.<id>`). handlers must be a set NewHandlers built; each
// action is checked by its type's handler in it.
//
// A cron rule's schedule is parsed here, once, and kept on the rule.
//
// A disabled rule is checked the same way, so a broken rule cannot wait,
// disabled, until someone enables it. Load reads def and never changes it:
// the rule it returns holds its own compiled copies, so one definition can be
// loaded any number of times.
//
// A refusal is classified invalid and names the rule ID, the source, the
// position (such as `on_enter[1].when[0]`) and the cause.
func Load(def Definition, source string, handlers Handlers) (*Rule, error) {
	refuse := func(position string, err error) (*Rule, error) {
		return nil, errs.Classified(errs.ErrorInvalid,
			fmt.Errorf("rule %q (source %s): %s: %w", def.ID, source, position, err))
	}
	if handlers.byType == nil {
		return refuse("handlers", errors.New("the handler set was not built by NewHandlers"))
	}
	// The rule ID is one token of the configuration bucket's
	// `rules.<pack_id>.<id>` keys, so it must be a single KV literal token.
	if err := natsclient.ValidateKVLiteralToken(def.ID); err != nil {
		return refuse("id", fmt.Errorf(
			"a rule ID must be one KV literal token (ASCII letters, digits, '-', '/', '_', '='; no '.'): %w", err))
	}

	var schedule cronlib.Schedule
	switch def.Type {
	case ruleTypeExpression:
		if position, err := checkExpressionRule(def); err != nil {
			return refuse(position, err)
		}
	case ruleTypeCron:
		if position, err := checkCronRule(def); err != nil {
			return refuse(position, err)
		}
		parsed, err := parseSchedule(def.Schedule)
		if err != nil {
			return refuse("schedule", err)
		}
		schedule = parsed
	default:
		return refuse("type", fmt.Errorf("rule type %q is not %q or %q", def.Type, ruleTypeExpression, ruleTypeCron))
	}

	// Every rule type is checked, as cron calls fire with the cooldown too.
	var cooldown time.Duration
	if def.Cooldown != "" {
		parsed, err := time.ParseDuration(def.Cooldown)
		if err != nil {
			return refuse("cooldown", fmt.Errorf("cooldown %q is not a duration: %w", def.Cooldown, err))
		}
		// A negative window holds nothing, so the cooldown would quietly be
		// off.
		if parsed < 0 {
			return refuse("cooldown", fmt.Errorf("cooldown %q is negative; give 0 or more", def.Cooldown))
		}
		cooldown = parsed
	}
	if def.FireEveryNEvents < 0 {
		return refuse("fire_every_n_events", fmt.Errorf("must be 0 or more, got %d", def.FireEveryNEvents))
	}
	if def.RerunOnRecovery && len(def.OnEnter) == 0 && len(def.OnRecovery) == 0 {
		return refuse("rerun_on_recovery", errors.New(
			"is true but neither on_enter nor on_recovery has an action to re-run"))
	}
	if def.Entity.Pattern != "" {
		if err := semtypes.ValidateEntityIDPattern(def.Entity.Pattern); err != nil {
			return refuse("entity.pattern", fmt.Errorf(
				"%q is not a six-position entity ID pattern (each position a literal segment or *): %w",
				def.Entity.Pattern, err))
		}
	}

	conditions := append([]expression.ConditionExpression(nil), def.Conditions...)
	for i := range conditions {
		position := fmt.Sprintf("conditions[%d]", i)
		if err := checkConditionField(conditions[i].Field); err != nil {
			return refuse(position, err)
		}
		// Only an action's guard is given $state. fields (checkGuardState).
		if strings.HasPrefix(conditions[i].Field, "$state.") {
			return refuse(position, fmt.Errorf(
				"the field %q is never filled for a rule condition; only an action's when reads %s and %s",
				conditions[i].Field, stateIterationField, stateMaxIterationsField))
		}
		if err := checkLifecycleField(conditions[i].Field, handlers.lifecycleActions); err != nil {
			return refuse(position, err)
		}
		if err := expression.Compile(conditions[i : i+1]); err != nil {
			return refuse(position, err)
		}
	}

	deadline, position, err := checkDeadline(def, cooldown)
	if err != nil {
		return refuse(position, err)
	}

	rule := &Rule{def: def, cooldown: cooldown, schedule: schedule, deadline: deadline}
	rule.def.Conditions = conditions
	rule.def.OnEnter, rule.def.OnExit, rule.def.WhileTrue, rule.def.OnRecovery, rule.def.Actions = nil, nil, nil, nil, nil
	rule.def.OnDeadline = nil
	for _, list := range []struct {
		label string
		in    []Action
		out   *[]loadedAction
	}{
		{"on_enter", def.OnEnter, &rule.onEnter},
		{"on_exit", def.OnExit, &rule.onExit},
		{"while_true", def.WhileTrue, &rule.whileTrue},
		{"on_recovery", def.OnRecovery, &rule.onRecovery},
		{"actions", def.Actions, &rule.actions},
		{"on_deadline", def.OnDeadline, &rule.onDeadline},
	} {
		for i, a := range list.in {
			position := fmt.Sprintf("%s[%d]", list.label, i)
			loaded, at, err := loadAction(def, a, handlers)
			if err != nil {
				return refuse(position+at, err)
			}
			*list.out = append(*list.out, loaded)
		}
	}
	return rule, nil
}

// The bounds of a rule's deadline. The timer's stream keeps a message for a
// day longer than the longest deadline (deadlineStreamMaxAge).
const (
	minDeadline = time.Second
	maxDeadline = 720 * time.Hour
)

// checkDeadline checks a rule's deadline and on_deadline list and returns the
// deadline parsed, 0 for none, or the position of a refusal with its cause.
// A deadline counts from an entry the rule records, so it is refused where
// entries are not recorded every time: on a cron rule, which has no entry; on
// a message rule, whose records follow messages, not an entity's state; and
// beside a cooldown or an every-N count, either of which can leave an entry
// unrecorded.
func checkDeadline(def Definition, cooldown time.Duration) (time.Duration, string, error) {
	if def.Deadline == "" && len(def.OnDeadline) == 0 {
		return 0, "", nil
	}
	field := "deadline"
	if def.Deadline == "" {
		field = "on_deadline"
	}
	switch {
	case def.Type == ruleTypeCron:
		return 0, field, errors.New("a cron rule has no entry for a deadline to count from")
	case def.Entity.Pattern == "":
		return 0, field, errors.New("only a rule on entities (with an entity pattern) can have a deadline")
	case def.Deadline == "":
		return 0, field, errors.New("on_deadline has no deadline to wait for; give a deadline")
	case len(def.OnDeadline) == 0:
		return 0, field, errors.New("a deadline needs at least one on_deadline action")
	case cooldown > 0:
		return 0, field, errors.New("a deadline cannot be combined with a cooldown, which can leave an entry unrecorded")
	case def.FireEveryNEvents > 1:
		return 0, field, errors.New(
			"a deadline cannot be combined with fire_every_n_events above 1, which can leave an entry unrecorded")
	}
	deadline, err := time.ParseDuration(def.Deadline)
	if err != nil {
		return 0, field, fmt.Errorf("deadline %q is not a duration: %w", def.Deadline, err)
	}
	if deadline < minDeadline || deadline > maxDeadline {
		return 0, field, fmt.Errorf("deadline %q is outside %s to %s", def.Deadline, minDeadline, maxDeadline)
	}
	return deadline, "", nil
}

// checkExpressionRule checks what only an expression rule needs: at least
// one condition, each with a field and a known operator and reading only what
// the rule's path has, and a logic of `and` or `or`. It returns the position
// of a refusal with its cause.
func checkExpressionRule(def Definition) (string, error) {
	if len(def.Conditions) == 0 {
		return "conditions", errors.New("an expression rule needs at least one condition")
	}
	operators := expression.RegisteredOperators()
	for i, cond := range def.Conditions {
		position := fmt.Sprintf("conditions[%d]", i)
		switch _, known := operators[cond.Operator]; {
		case cond.Field == "":
			return position, errors.New("the condition has no field")
		case cond.Operator == "":
			return position, errors.New("the condition has no operator")
		case !known:
			return position, fmt.Errorf("unknown operator %q", cond.Operator)
		}
		if err := checkConditionPath(def.Entity.Pattern != "", cond); err != nil {
			return position, err
		}
	}
	if def.Logic != "" && def.Logic != "and" && def.Logic != "or" {
		return "logic", fmt.Errorf("logic %q is not \"and\" or \"or\"", def.Logic)
	}
	// Only a cron rule is fired by a schedule and runs `actions`; on an
	// expression rule neither would ever be read.
	if def.Schedule != "" {
		return "schedule", errors.New("an expression rule is never fired on a schedule; only a cron rule has one")
	}
	if len(def.Actions) > 0 {
		return "actions", errors.New(
			"an expression rule's actions would never run; use on_enter, on_exit, while_true or on_recovery")
	}
	return "", nil
}

// cronParser is the one parser of a cron rule's schedule: five fields
// (minute, hour, day of month, month, day of week) or a descriptor, @every
// included, with an optional TZ= or CRON_TZ= zone prefix. A schedule with no
// prefix runs in the processor's local time zone.
var cronParser = cronlib.NewParser(
	cronlib.Minute | cronlib.Hour | cronlib.Dom | cronlib.Month | cronlib.Dow | cronlib.Descriptor,
)

// parseSchedule parses a cron rule's schedule once, at load, so that the timer
// is built from a schedule known to be good.
func parseSchedule(spec string) (cronlib.Schedule, error) {
	// robfig/cron v3.0.1's parser slices the zone name up to the first space
	// and panics when there is none, so a prefix with nothing after it is
	// refused here. TestLoadCronRule's "a zone prefix with no schedule after
	// it" panics in the parser without this check.
	if (strings.HasPrefix(spec, "TZ=") || strings.HasPrefix(spec, "CRON_TZ=")) && !strings.Contains(spec, " ") {
		return nil, fmt.Errorf("schedule %q names a zone and no schedule after it", spec)
	}
	schedule, err := cronParser.Parse(spec)
	if err != nil {
		return nil, fmt.Errorf("schedule %q is refused (give five fields or a descriptor, with an optional zone prefix): %w",
			spec, err)
	}
	return schedule, nil
}

// checkCronRule checks what a cron rule needs and refuses what a tick would
// never read: a tick has no entity, no message and no match, so it has no use
// for conditions, transition lists or the fields that steer them. It returns
// the position of a refusal with its cause.
func checkCronRule(def Definition) (string, error) {
	if strings.TrimSpace(def.Schedule) == "" {
		return "schedule", errors.New("a cron rule needs a schedule")
	}
	if len(def.Actions) == 0 {
		return "actions", errors.New("a cron rule needs at least one action")
	}
	unused := func(field string) (string, error) {
		return field, fmt.Errorf("a cron rule has no use for %s: a tick has no entity, no message and no match", field)
	}
	switch {
	case len(def.Conditions) > 0:
		return unused("conditions")
	case len(def.OnEnter) > 0:
		return unused("on_enter")
	case len(def.OnExit) > 0:
		return unused("on_exit")
	case len(def.WhileTrue) > 0:
		return unused("while_true")
	case len(def.OnRecovery) > 0:
		return unused("on_recovery")
	case def.RerunOnRecovery:
		return unused("rerun_on_recovery")
	case def.MaxIterations != 0:
		return unused("max_iterations")
	case def.Entity.Pattern != "":
		return unused("entity.pattern")
	}
	// An absent logic decodes as "and"; anything else would combine
	// conditions a cron rule does not have.
	if def.Logic != "" && def.Logic != "and" {
		return "logic", fmt.Errorf("a cron rule has no conditions to combine, so logic %q has no use", def.Logic)
	}
	return "", nil
}

// cronGuardAbsent are the prefixes a cron action's `when` may not read: a tick
// fills no entity, no message, no previous value and no match state.
var cronGuardAbsent = []string{"$entity.", "$message.", "$prev.", "$state."}

// checkCronGuard refuses a cron action's `when` condition whose field starts
// with, or whose string value holds, a prefix a tick never fills: the guard
// would quietly read nothing.
func checkCronGuard(cond expression.ConditionExpression) error {
	for _, absent := range cronGuardAbsent {
		if strings.HasPrefix(cond.Field, absent) {
			return fmt.Errorf("a cron tick has no entity, message or match state, so the field %q can never be filled",
				cond.Field)
		}
		if value, ok := cond.Value.(string); ok && strings.Contains(value, absent) {
			return fmt.Errorf("a cron tick has no entity, message or match state, so the value %q can never be filled",
				value)
		}
	}
	return nil
}

// checkConditionPath refuses a condition that reads what the rule's path
// never has: a rule with no entity pattern runs on messages and has no
// entity, one with a pattern runs on entities and has no message. Such a
// field or value would never be filled, so the condition would quietly read
// nothing.
func checkConditionPath(onEntities bool, cond expression.ConditionExpression) error {
	absent, path, missing := "$entity.", "messages", "entity"
	if onEntities {
		absent, path, missing = "$message.", "entities", "message"
	}
	if strings.HasPrefix(cond.Field, absent) {
		return fmt.Errorf("the rule runs on %s, which have no %s, so the field %q can never be filled", path, missing, cond.Field)
	}
	if value, ok := cond.Value.(string); ok && strings.Contains(value, absent) {
		return fmt.Errorf("the rule runs on %s, which have no %s, so the value %q can never be filled", path, missing, value)
	}
	return nil
}

// checkConditionField refuses a condition, of the rule or of an action's
// `when`, on a predicate that is not declared, or that is rule-opaque: such a
// predicate holds an agent's private content and no rule may match on it
// (ADR-036). A field starting with `$` reads the message or the rule's state,
// not a predicate.
func checkConditionField(field string) error {
	if field == "" || strings.HasPrefix(field, "$") {
		return nil
	}
	if err := vocabulary.RequireDeclaredPredicate(field); err != nil {
		return fmt.Errorf("field: %w; a message or state field needs an explicit $message. or $state. prefix", err)
	}
	if vocabulary.IsRuleOpaque(field) {
		return fmt.Errorf("field %q is a rule-opaque predicate, which no rule condition or action guard may match", field)
	}
	return nil
}

// loadAction checks one action of def and returns it with its `when`
// compiled and its firing-cap key. An expression rule's `when` is checked
// against the rule's path as its conditions are, and a cron rule's against
// what a tick fills (checkCronGuard). On a refusal it returns the
// position inside the action (such as `.when[0]`), empty for the action
// itself, and the cause.
func loadAction(def Definition, a Action, handlers Handlers) (loadedAction, string, error) {
	notDecoded := func(cause string) (loadedAction, string, error) {
		return loadedAction{}, "", fmt.Errorf("%s: build the action by decoding its JSON", cause)
	}
	if len(a.Body) == 0 {
		return notDecoded("the action has no body")
	}
	// The body is the action. The decode reads the four core keys from it,
	// and its result replaces a, so the rule holds its own copies.
	decoded, err := decodeAction(a.Body)
	if err != nil {
		return notDecoded(err.Error())
	}
	differs, err := differingCore(a, decoded)
	if err != nil {
		return loadedAction{}, "", err
	}
	if differs != "" {
		return notDecoded(fmt.Sprintf("the action's %q differs from its body", differs))
	}

	if decoded.MaxIterations != nil && *decoded.MaxIterations < 0 {
		return loadedAction{}, "", fmt.Errorf("max_iterations must be 0 or more (0 means no cap), got %d",
			*decoded.MaxIterations)
	}
	handler, ok := handlers.byType[decoded.Type]
	if !ok {
		return loadedAction{}, "", fmt.Errorf("action type %q is not in the handler set", decoded.Type)
	}
	if err := handler.Check(decoded); err != nil {
		return loadedAction{}, "", err
	}
	for i := range decoded.When {
		if err := checkConditionField(decoded.When[i].Field); err != nil {
			return loadedAction{}, fmt.Sprintf(".when[%d]", i), err
		}
		if err := checkGuardState(decoded.When[i].Field); err != nil {
			return loadedAction{}, fmt.Sprintf(".when[%d]", i), err
		}
		if err := checkLifecycleField(decoded.When[i].Field, handlers.lifecycleActions); err != nil {
			return loadedAction{}, fmt.Sprintf(".when[%d]", i), err
		}
		switch def.Type {
		case ruleTypeExpression:
			if err := checkConditionPath(def.Entity.Pattern != "", decoded.When[i]); err != nil {
				return loadedAction{}, fmt.Sprintf(".when[%d]", i), err
			}
		case ruleTypeCron:
			if err := checkCronGuard(decoded.When[i]); err != nil {
				return loadedAction{}, fmt.Sprintf(".when[%d]", i), err
			}
		}
		if err := expression.Compile(decoded.When[i : i+1]); err != nil {
			return loadedAction{}, fmt.Sprintf(".when[%d]", i), err
		}
	}
	key, err := capKey(def.ID, decoded)
	if err != nil {
		return loadedAction{}, "", err
	}
	return loadedAction{Action: decoded, key: key}, "", nil
}

// The two $state. fields a guard is given, from the record the actions get.
const (
	stateIterationField     = "$state.iteration"
	stateMaxIterationsField = "$state.max_iterations"
)

// checkGuardState refuses a `when` field under $state. other than the two a
// guard is given: any other is never filled, so the guard would quietly never
// hold.
func checkGuardState(field string) error {
	if !strings.HasPrefix(field, "$state.") || field == stateIterationField || field == stateMaxIterationsField {
		return nil
	}
	return fmt.Errorf("the field %q is never filled for a guard, which reads only %s and %s",
		field, stateIterationField, stateMaxIterationsField)
}

// checkLifecycleField refuses a condition or guard field under
// $entity.lifecycle. that would never be filled: any field with lifecycle
// actions off, as the rule processor then has no lifecycle manager to read it
// from, and any but the three populateLifecycleStateFields fills.
func checkLifecycleField(field string, lifecycleActions bool) error {
	if !strings.HasPrefix(field, lifecyclePrefix) {
		return nil
	}
	if !lifecycleActions {
		return fmt.Errorf("the field %q is never filled: %s (the handler set was built with lifecycle actions off)",
			field, noLifecycleManagerText)
	}
	switch field {
	case lifecyclePhaseField, lifecycleTerminalField, lifecycleWorkflowField:
		return nil
	}
	return fmt.Errorf("the field %q is never filled; a lifecycle field is one of %s, %s and %s",
		field, lifecyclePhaseField, lifecycleTerminalField, lifecycleWorkflowField)
}

// differingCore returns the key of the first of a's four core fields that
// does not say what decoded's does, or "" when all four agree. Each is
// compared in marshalled form, so a regex compiled on a condition, which
// marshalling leaves out, does not count, and an absent guard (null) differs
// from an empty one ([]).
func differingCore(a, decoded Action) (string, error) {
	for _, field := range []struct {
		key       string
		got, want any
	}{
		{"type", a.Type, decoded.Type},
		{"when", a.When, decoded.When},
		{"id", a.ID, decoded.ID},
		{"max_iterations", a.MaxIterations, decoded.MaxIterations},
	} {
		got, err := json.Marshal(field.got)
		if err != nil {
			return "", fmt.Errorf("action field %q: %w", field.key, err)
		}
		want, err := json.Marshal(field.want)
		if err != nil {
			return "", fmt.Errorf("action body key %q: %w", field.key, err)
		}
		if string(got) != string(want) {
			return field.key, nil
		}
	}
	return "", nil
}
