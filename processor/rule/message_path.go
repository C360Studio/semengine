package rule

import (
	"context"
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
// did and the error the evaluation returned, nil for none.
type ruleOutcome struct {
	rule *Rule
	step recorded
	err  error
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
		outcome := ruleOutcome{rule: r}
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
		outcomes = append(outcomes, outcome)
	}
	return outcomes
}

// reportUnkeyed logs at Warn, the first time this loaded rule is evaluated
// for an unkeyed message, that such a message has no record: its cooldown,
// fire_every_n_events and firing caps do not apply, and every match runs
// on_enter. One report per loaded rule says so without flooding the log; a
// rule loaded again reports again.
func (r *Rule) reportUnkeyed(ctx context.Context, msg message.Message) {
	if !r.unkeyedReported.CompareAndSwap(false, true) {
		return
	}
	slog.Default().WarnContext(ctx,
		"rule evaluated a message with no entity_id: no record is read or saved for it, so its cooldown, "+
			"fire_every_n_events and firing caps do not apply and every match runs on_enter",
		slog.String("rule_id", r.def.ID),
		slog.String("payload_type", payloadTypeLabel(msg)),
		slog.String("remedy", "send a core.json.v1 payload with an entity_id for per-entity state"))
}
