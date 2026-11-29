package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/lifecycle"
)

// noLifecycleManagerText says why a lifecycle action is refused with
// lifecycle actions off, at load and at fire alike.
const noLifecycleManagerText = "the rule processor has no lifecycle manager"

// lifecycleBody is what a lifecycle action's body holds; each type reads its
// own keys of it, and Check refuses the others.
type lifecycleBody struct {
	Workflow string         `json:"workflow"`
	Phase    string         `json:"phase"`
	Reason   string         `json:"reason"`
	Set      map[string]any `json:"set"`
}

// runLifecycle runs a lifecycle action on the execution context's entity,
// through the rule processor's lifecycle manager. It fills the workflow, the
// phase, the reason, each string value of set and each string value of a
// typed set entry before it calls the manager, so a token left unfilled
// calls nothing. With no workflow named, the manager's lookup of the entity
// names it. A transition checks each set key with AssertRuleWritable first,
// then moves the phase and applies set in one TransitionWith update, with
// source rule and the filled reason.
func runLifecycle(ctx context.Context, actionType string, a Action, ec *ExecutionContext, out *ruleOutputs) error {
	refuse := func(cause string) error { return errs.Classified(errs.ErrorInvalid, errors.New(cause)) }
	manager := out.lifecycle
	if manager == nil {
		return refuse(noLifecycleManagerText)
	}
	// Numbers decode as json.Number, so a set value keeps its digits until
	// the field it is assigned to says how many it can hold.
	var body lifecycleBody
	decoder := json.NewDecoder(bytes.NewReader(a.Body))
	decoder.UseNumber()
	if err := decoder.Decode(&body); err != nil {
		return errs.Classified(errs.ErrorInvalid, err)
	}
	if ec.EntityID == "" {
		return refuse("the execution context names no entity to move")
	}
	workflow, err := fillTrimmed(ctx, ec, "workflow", body.Workflow)
	if err != nil {
		return err
	}
	phase, err := fillTrimmed(ctx, ec, "phase", body.Phase)
	if err != nil {
		return err
	}
	reason, err := fillTrimmed(ctx, ec, "reason", body.Reason)
	if err != nil {
		return err
	}
	set, err := fillSet(ctx, ec, body.Set)
	if err != nil {
		return err
	}
	switch {
	case actionType == ActionTypeLifecycleTransition && phase == "":
		return refuse("the action has no phase to move to")
	case actionType == ActionTypeLifecycleFail && reason == "":
		return refuse("the action has no reason to fail with")
	case body.Workflow != "" && workflow == "":
		return refuse(fmt.Sprintf("workflow %q filled to nothing", body.Workflow))
	}
	if workflow == "" {
		p, err := manager.LookupByEntityID(ctx, ec.EntityID)
		if err != nil {
			return fmt.Errorf("find the workflow of %s (name it in the action when the entity has none): %w",
				ec.EntityID, err)
		}
		workflow = p.Workflow()
	}

	target := fmt.Sprintf("workflow %q, entity %s", workflow, ec.EntityID)
	switch actionType {
	case ActionTypeLifecycleTransition:
		var mutator func(lifecycle.Participant) error
		if len(set) > 0 {
			keys := sortedKeys(set)
			for _, key := range keys {
				if err := manager.AssertRuleWritable(workflow, key); err != nil {
					return fmt.Errorf("%s: set %q: %w", target, key, err)
				}
			}
			mutator = func(p lifecycle.Participant) error { return applyLifecycleSet(p, keys, set) }
		}
		err = manager.TransitionWith(ctx, workflow, ec.EntityID, phase, lifecycle.TransitionSourceRule, reason, mutator)
	case ActionTypeLifecycleComplete:
		err = manager.Complete(ctx, workflow, ec.EntityID)
	case ActionTypeLifecycleFail:
		err = manager.Fail(ctx, workflow, ec.EntityID, reason)
	default:
		return refuse(fmt.Sprintf("%s is not a lifecycle action type", actionType))
	}
	if err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	return nil
}

// fillTrimmed fills template as fill does and trims the space around the
// result: a workflow, a phase or a reason is a name or a sentence, never its
// padding.
func fillTrimmed(ctx context.Context, ec *ExecutionContext, field, template string) (string, error) {
	filled, err := fill(ctx, ec, field, template)
	return strings.TrimSpace(filled), err
}

// fillSet returns a copy of set with each string value filled, and in each
// typed entry ({"op": ..., "value": ...}) its string value; an op and any
// other value stay as written. Keys are filled in sorted order, so the field
// an error names is the same on every run.
func fillSet(ctx context.Context, ec *ExecutionContext, set map[string]any) (map[string]any, error) {
	if len(set) == 0 {
		return nil, nil
	}
	filled := make(map[string]any, len(set))
	for _, key := range sortedKeys(set) {
		switch value := set[key].(type) {
		case string:
			text, err := fill(ctx, ec, "set."+key, value)
			if err != nil {
				return nil, err
			}
			filled[key] = text
		case map[string]any:
			entry := maps.Clone(value)
			if text, ok := value["value"].(string); ok {
				filledText, err := fill(ctx, ec, "set."+key+".value", text)
				if err != nil {
					return nil, err
				}
				entry["value"] = filledText
			}
			filled[key] = entry
		default:
			filled[key] = value
		}
	}
	return filled, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// applyLifecycleSet applies set to the participant p, a pointer to a struct,
// in the order of keys. A key names a field by its JSON name; its value is one
// of:
//
//   - a literal string, number or bool: assigned to the field.
//   - {"op": "set", "value": v}: the same as the literal v.
//   - {"op": "increment"} or {"op": "decrement"}: the numeric field plus or
//     minus one; an unsigned field stops at zero.
//
// A field p does not have, an unknown op or a value the field cannot hold
// fails, and the manager then applies nothing.
func applyLifecycleSet(p lifecycle.Participant, keys []string, set map[string]any) error {
	rv := reflect.ValueOf(p)
	if rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return setError("participant must be a pointer to a struct, got %T", p)
	}
	fields := jsonFieldIndex(rv.Type())
	for _, name := range keys {
		index, ok := fields[name]
		if !ok {
			return setError("field %q is not declared on participant type %s", name, rv.Type())
		}
		target := rv.FieldByIndex(index)
		if !target.CanSet() {
			return setError("field %q is not settable", name)
		}
		if err := applySetEntry(target, name, set[name]); err != nil {
			return err
		}
	}
	return nil
}

func setError(format string, args ...any) error {
	return errs.Classified(errs.ErrorInvalid, fmt.Errorf("lifecycle set: "+format, args...))
}

func applySetEntry(target reflect.Value, name string, raw any) error {
	entry, typed := raw.(map[string]any)
	op, hasOp := entry["op"].(string)
	if !typed || !hasOp {
		return assignLiteral(target, name, raw)
	}
	switch op {
	case "set":
		return assignLiteral(target, name, entry["value"])
	case "increment":
		return addToNumeric(target, name, 1)
	case "decrement":
		return addToNumeric(target, name, -1)
	default:
		return setError("field %q: unsupported op %q (supported: set, increment, decrement)", name, op)
	}
}

func assignLiteral(target reflect.Value, name string, raw any) error {
	if raw == nil {
		target.SetZero()
		return nil
	}
	if numericKind(target) {
		if number, ok := numberText(raw); ok {
			return assignNumber(target, name, number)
		}
	}
	if number, ok := raw.(json.Number); ok {
		// A field that is not numeric takes a number as a float64, as JSON
		// decoding gives one.
		f, err := number.Float64()
		if err != nil {
			return setError("field %q: %s is not a number a field can hold", name, number)
		}
		raw = f
	}
	src := reflect.ValueOf(raw)
	if src.Type().AssignableTo(target.Type()) {
		target.Set(src)
		return nil
	}
	return setError("field %q: cannot assign %v to %v", name, src.Type(), target.Type())
}

// numberText returns raw's digits when raw is a number.
func numberText(raw any) (string, bool) {
	if number, ok := raw.(json.Number); ok {
		return string(number), true
	}
	if numericKind(reflect.ValueOf(raw)) {
		return fmt.Sprint(raw), true
	}
	return "", false
}

// assignNumber assigns the number written as text to the numeric field
// target. An integer field drops a fraction's fractional part; a value past
// the field's range fails and leaves the field as it was.
func assignNumber(target reflect.Value, name, text string) error {
	refuse := func() error { return setError("field %q: %s does not fit a %v field", name, text, target.Type()) }
	switch target.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i, err := strconv.ParseInt(text, 10, 64)
		if errors.Is(err, strconv.ErrRange) {
			return refuse()
		}
		if err != nil {
			// Not an integer as written, such as 2.7 or 1e3.
			f, ferr := strconv.ParseFloat(text, 64)
			// 2^63 is exactly a float64; every int64 is below it.
			if ferr != nil || math.IsNaN(f) || math.Trunc(f) >= 1<<63 || math.Trunc(f) < -(1<<63) {
				return refuse()
			}
			i = int64(math.Trunc(f))
		}
		if target.OverflowInt(i) {
			return refuse()
		}
		target.SetInt(i)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u, err := strconv.ParseUint(text, 10, 64)
		if errors.Is(err, strconv.ErrRange) {
			return refuse()
		}
		if err != nil {
			// Not an unsigned integer as written, such as 2.7, 1e3 or -1.
			f, ferr := strconv.ParseFloat(text, 64)
			// 2^64 is exactly a float64; every uint64 is below it.
			if ferr != nil || math.IsNaN(f) || f < 0 || math.Trunc(f) >= 1<<64 {
				return refuse()
			}
			u = uint64(math.Trunc(f))
		}
		if target.OverflowUint(u) {
			return refuse()
		}
		target.SetUint(u)
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(text, target.Type().Bits())
		if err != nil {
			return refuse()
		}
		target.SetFloat(f)
	default:
		return refuse()
	}
	return nil
}

func addToNumeric(target reflect.Value, name string, delta int64) error {
	refuse := func() error {
		return setError("field %q: %v %+d does not fit a %v field", name, target.Interface(), delta, target.Type())
	}
	switch target.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		current := target.Int()
		next := current + delta
		if (delta > 0 && next < current) || (delta < 0 && next > current) || target.OverflowInt(next) {
			return refuse()
		}
		target.SetInt(next)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		current := target.Uint()
		if delta < 0 {
			// Stop at zero rather than wrap round.
			if uint64(-delta) > current {
				target.SetUint(0)
				return nil
			}
			target.SetUint(current - uint64(-delta))
			return nil
		}
		next := current + uint64(delta)
		if next < current || target.OverflowUint(next) {
			return refuse()
		}
		target.SetUint(next)
	case reflect.Float32, reflect.Float64:
		target.SetFloat(target.Float() + float64(delta))
	default:
		return setError("field %q: increment and decrement need a numeric field, got %v", name, target.Kind())
	}
	return nil
}

func numericKind(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

// jsonFieldIndex maps each exported field of t to its index, by its JSON name:
// the name its json tag gives, or the Go name when the tag gives none. A field
// tagged "-" is left out. It reads t as pkg/lifecycle names fields for
// operator patches, kept here so pkg/lifecycle exports nothing more.
func jsonFieldIndex(t reflect.Type) map[string][]int {
	index := make(map[string][]int)
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		index[name] = field.Index
	}
	return index
}
