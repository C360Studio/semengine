package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/types"
)

// inbound is a message read for its rules: decoded, validated, its rule
// fields read once and its key worked out.
type inbound struct {
	msg message.Message
	// fields are the fields the payload lets rules read; readable is false
	// when it declares none, so no rule can be evaluated for it.
	fields   map[string]any
	readable bool
	// key is the message's entity ID, empty when the message is unkeyed or
	// keyErr is set.
	key string
	// keyErr says why the message's entity_id is not an entity ID; each
	// rule's evaluation fails with it before any action.
	keyErr error
}

// ruleOutcome is one rule's evaluation of one message: what the record step
// did and the error the evaluation returned, nil for none. panicked says the
// evaluation panicked; err then holds what was recovered.
type ruleOutcome struct {
	rule     *Rule
	step     recorded
	err      error
	panicked bool
}

// readMessage decodes data through the payload registry, validates it, reads
// the fields its payload lets rules read and works out its key. Data that
// does not decode, and a message that fails validation, are refused,
// classified invalid: no rule can be evaluated for either.
func (p *Processor) readMessage(data []byte) (inbound, error) {
	msg, err := p.decoder.Decode(data)
	if err != nil {
		return inbound{}, errs.WrapInvalid(fmt.Errorf("decode the message: %w", err),
			processorName, "readMessage", "decode")
	}
	if err := msg.Validate(); err != nil {
		return inbound{}, errs.WrapInvalid(fmt.Errorf("message %s of type %s: %w", msg.ID(), msg.Type(), err),
			processorName, "readMessage", "validate")
	}
	fields, readable := ruleFields(msg)
	key, keyErr := messageKey(msg)
	return inbound{msg: msg, fields: fields, readable: readable, key: key, keyErr: keyErr}, nil
}

// messageKey returns the entity a message is about: the string entity_id of
// a core.json.v1 payload, which must be an entity ID, else an error saying
// why it is not. Any other message is unkeyed (""), a typed payload whose
// rule fields hold an entity_id included: its fields say what a rule may
// match on, not whose state the message changes.
func messageKey(msg message.Message) (string, error) {
	payload, ok := msg.Payload().(*message.GenericJSONPayload)
	if !ok || payload == nil {
		return "", nil
	}
	id, ok := payload.Data["entity_id"].(string)
	if !ok {
		return "", nil
	}
	if err := types.ValidateEntityID(id); err != nil {
		return "", fmt.Errorf("entity_id is not an entity ID: %w", err)
	}
	return id, nil
}

// evaluateMessage evaluates every message rule for in, in load order, with
// the executor and record store Start built, and returns each rule's outcome
// in that order. Which input the message came from does not matter: every
// enabled rule with no entity pattern sees every message.
//
// A payload no rule can read evaluates no rule and returns nothing: each rule
// reports it once for its payload type (reportUnreadable). A keyed message is
// evaluated over its record, read before the actions and saved after them
// (actionExecutor.evaluate). An unkeyed message is evaluated over a fresh
// record that is neither read nor saved (actionExecutor.evaluateUnkeyed), and
// each rule warns, the first time, that its gates and cap do not apply to it
// (reportUnkeyed). A message whose entity_id is not an entity ID fails each
// rule's evaluation, classified invalid, before any action, with nothing read
// or saved.
func (p *Processor) evaluateMessage(ctx context.Context, executor *actionExecutor, states *StateTracker,
	in inbound,
) []ruleOutcome {
	if !in.readable {
		for _, r := range p.messageRules {
			r.reportUnreadable(ctx, in.msg)
		}
		return nil
	}
	ev := evaluation{key: in.key, message: in.fields, now: time.Now()}
	outcomes := make([]ruleOutcome, 0, len(p.messageRules))
	for _, r := range p.messageRules {
		outcomes = append(outcomes, evaluateRule(ctx, executor, states, r, in, ev))
	}
	return outcomes
}

// evaluateRule is one rule's part of evaluateMessage. A panic in it, a
// product action's included, is recovered here and returned as the rule's
// outcome, so the rules after it are still evaluated and the message is
// settled for it.
func evaluateRule(ctx context.Context, executor *actionExecutor, states *StateTracker, r *Rule, in inbound,
	ev evaluation,
) (outcome ruleOutcome) {
	outcome.rule = r
	defer func() {
		if recovered := recover(); recovered != nil {
			outcome = ruleOutcome{rule: r, panicked: true,
				err: fmt.Errorf("rule %q: message %s: evaluation panicked: %v", r.def.ID, in.msg.ID(), recovered)}
		}
	}()
	switch {
	case in.keyErr != nil:
		outcome.err = errs.WrapInvalid(fmt.Errorf("rule %q: message %s: %w", r.def.ID, in.msg.ID(), in.keyErr),
			processorName, "evaluateMessage", "message key")
	case in.key == "":
		r.reportUnkeyed(ctx, in.msg)
		outcome.step, outcome.err = executor.evaluateUnkeyed(ctx, r, ev)
	default:
		outcome.step, outcome.err = executor.evaluate(ctx, states, r, ev)
	}
	return outcome
}

// reportUnkeyed logs at Warn, the first time this loaded rule is evaluated
// for an unkeyed message, that such a message has no record: its cooldown,
// fire_every_n_events and firing caps do not apply, and every match runs
// on_enter. One report per loaded rule says so without flooding the log; a
// rule loaded again reports again. When the message that triggers the report
// has an entity_id that is not a string, the line says so and names its JSON
// kind, so the operator looks at the value's type rather than for a missing
// field.
func (r *Rule) reportUnkeyed(ctx context.Context, msg message.Message) {
	if !r.unkeyedReported.CompareAndSwap(false, true) {
		return
	}
	cause := "rule evaluated a message with no entity_id"
	remedy := "send a core.json.v1 payload with an entity_id for per-entity state"
	if kind, present := entityIDKind(msg); present {
		cause = "rule evaluated a message whose entity_id is a JSON " + kind + ", not a string, so the message is unkeyed"
		remedy = "send the entity_id as a string holding an entity ID for per-entity state"
	}
	slog.Default().WarnContext(ctx,
		cause+": no record is read or saved for it, so its cooldown, "+
			"fire_every_n_events and firing caps do not apply and every match runs on_enter",
		slog.String("rule_id", r.def.ID),
		slog.String("payload_type", payloadTypeLabel(msg)),
		slog.String("remedy", remedy))
}

// entityIDKind returns the JSON kind of a core.json.v1 payload's entity_id
// that is present and not a string, and whether there is one.
func entityIDKind(msg message.Message) (string, bool) {
	payload, ok := msg.Payload().(*message.GenericJSONPayload)
	if !ok || payload == nil {
		return "", false
	}
	value, present := payload.Data["entity_id"]
	if !present {
		return "", false
	}
	switch value.(type) {
	case string:
		return "", false
	case nil:
		return "null", true
	case bool:
		return "boolean", true
	case json.Number, float64, int, int64:
		return "number", true
	case map[string]any:
		return "object", true
	case []any:
		return "array", true
	default:
		return fmt.Sprintf("%T", value), true
	}
}
