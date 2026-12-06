package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"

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
	// keyErr says why the message's key is not an entity ID; each rule's
	// evaluation fails with it before any action.
	keyErr error
}

// ruleOutcome is one rule's evaluation of one message: what the record step
// did and the error the evaluation returned, nil for none. panicked says the
// evaluation panicked; err then holds what was recovered, and step is empty.
// attempted says an action's handler was called, the one that panicked
// included, and is kept when the evaluation panicked.
type ruleOutcome struct {
	rule      *Rule
	step      recorded
	err       error
	panicked  bool
	attempted bool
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

// messageKey returns the entity whose rule state a message changes: the
// string entity_id of a core.json.v1 payload, or what a message.RuleKeyed
// payload's RuleEntityID returns. Either must be an entity ID, else an error
// says why it is not; an empty RuleEntityID is one. Any other message is
// unkeyed (""), a typed payload whose rule fields hold an entity_id, or which
// has an EntityID method, included: its fields say what a rule may match on,
// and its EntityID which entity its facts describe, not whose rule state the
// message changes.
func messageKey(msg message.Message) (string, error) {
	switch payload := msg.Payload().(type) {
	case *message.GenericJSONPayload:
		if payload == nil {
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
	case message.RuleKeyed:
		id := payload.RuleEntityID()
		if err := types.ValidateEntityID(id); err != nil {
			return "", fmt.Errorf("RuleEntityID %q is not an entity ID: %w", id, err)
		}
		return id, nil
	default:
		return "", nil
	}
}

// evaluateMessage evaluates every message rule of the live set, read once
// when it begins, for in, in order, with the executor and record store Start
// built, and returns each rule's outcome in that order. Which input the message came from does not matter: every
// enabled expression rule with no entity pattern sees every message, and no
// cron rule does.
//
// A payload no rule can read, and whose key is not refused, evaluates no rule
// and returns nothing: each rule counts it and reports it once for its
// payload type (reportUnreadable). A keyed message is
// evaluated over its record, read before the actions and saved after them
// (actionExecutor.evaluate). An unkeyed message is evaluated over a fresh
// record that is neither read nor saved (actionExecutor.evaluateUnkeyed), and
// each rule warns, the first time, that nothing carries from one such
// message to the next (reportUnkeyed). A message whose key is not an entity ID fails each
// rule's evaluation, classified invalid, before any action, with nothing read
// or saved.
func (p *Processor) evaluateMessage(ctx context.Context, executor *actionExecutor, states *StateTracker,
	in inbound,
) []ruleOutcome {
	// The live set is read once, so an apply during the evaluation changes
	// none of its rules.
	rules := p.set.Load().messageRules
	// A refused offered key fails each rule even when the payload declares
	// no fields, so the message is terminated as invalid rather than
	// acknowledged as unreadable.
	if !in.readable && in.keyErr == nil {
		payloadType := payloadTypeLabel(in.msg)
		for _, r := range rules {
			p.metrics.unreadable.WithLabelValues(p.packID, r.def.ID, payloadType).Inc()
			r.reportUnreadable(ctx, payloadType)
		}
		return nil
	}
	ev := evaluation{key: in.key, message: in.fields, now: time.Now()}
	outcomes := make([]ruleOutcome, 0, len(rules))
	for _, r := range rules {
		outcomes = append(outcomes, evaluateRule(ctx, executor, states, r, in, ev))
	}
	return outcomes
}

// evaluateRule is one rule's part of evaluateMessage. A panic in it, a
// product action's included, is recovered here and returned as the rule's
// outcome, so the rules after it are still evaluated and the message is
// settled for it. Whether an action's handler was called before the panic
// is kept, as that action may have had its effect.
func evaluateRule(ctx context.Context, executor *actionExecutor, states *StateTracker, r *Rule, in inbound,
	ev evaluation,
) (outcome ruleOutcome) {
	outcome.rule = r
	var attempted bool
	ev.attempted = &attempted
	defer func() {
		if recovered := recover(); recovered != nil {
			outcome = ruleOutcome{rule: r, panicked: true,
				err: fmt.Errorf("rule %q: message %s: evaluation panicked: %v", r.def.ID, in.msg.ID(), recovered)}
		}
		outcome.attempted = attempted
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

// announceFirings counts each rule whose evaluation for key attempted an
// action, one that then panicked included, and, with a rule_events port,
// sends that firing's notification. A notification that is not sent is
// counted in failures (reason notification), the first one of the run also
// logged at Error with source, which names the message or entity revision
// evaluated, and changes nothing else: the message or entity update is
// settled by its rules' outcomes all the same.
func (r *runState) announceFirings(ctx context.Context, key string, source slog.Attr, outcomes []ruleOutcome,
	failures *prometheus.CounterVec,
) {
	p := r.p
	now := time.Now()
	for _, o := range outcomes {
		if !o.attempted {
			continue
		}
		p.metrics.firings.WithLabelValues(p.packID, o.rule.def.ID).Inc()
		if r.events == nil {
			continue
		}
		if err := r.events.send(ctx, o.rule.def.ID, key, now); err != nil {
			failures.WithLabelValues(p.packID, reasonNotification).Inc()
			if !r.events.failLogged.CompareAndSwap(false, true) {
				continue
			}
			slog.Default().Error("rule processor: rule-event notification not sent; the work is settled by its rules all the same; "+
				"later failures are counted, not logged, until the processor is restarted",
				slog.String("pack_id", p.packID),
				slog.String("reason", reasonNotification),
				slog.String("rule_id", o.rule.def.ID),
				slog.String("key", key),
				source,
				slog.Any("error", err))
		}
	}
}

// reportUnreadable logs at Warn, once for this loaded rule and payloadType,
// that the rule cannot read the payload. The fact does not change between
// messages, so one report per pair keeps a busy subject from flooding the
// log; a rule loaded again reports again, as its definition may be the fix.
// The set is bounded by the registered payload types.
func (r *Rule) reportUnreadable(ctx context.Context, payloadType string) {
	if _, reported := r.unreadableReported.LoadOrStore(payloadType, struct{}{}); reported {
		return
	}
	slog.Default().WarnContext(ctx,
		"rule cannot read this payload type: its message conditions never hold and the rule never fires on it",
		slog.String("rule_id", r.def.ID),
		slog.String("payload_type", payloadType),
		slog.String("remedy", "implement message.RuleReadable on the payload type"))
}

// ruleFields returns the fields a message's payload lets rules read: those
// its message.RuleReadable implementation declares, which a
// message.GenericJSONPayload answers with its data map. It is the one reading
// of a payload for rules: whatever gives a rule a payload's fields reads them
// here, so all of it sees the same fields. Nothing reads the payload's
// structure.
//
// The bool tells two answers apart. (nil or empty, true): readable, with
// nothing to match on, so a condition over it is false in the ordinary way.
// (nil, false): the payload declares no fields at all, so no message
// condition can ever hold for it, which the caller reports.
func ruleFields(msg message.Message) (map[string]any, bool) {
	if msg == nil {
		return nil, false
	}
	payload := msg.Payload()
	if payload == nil {
		return nil, false
	}
	if readable, ok := payload.(message.RuleReadable); ok {
		return readable.RuleFields(), true
	}
	return nil, false
}

// payloadTypeLabel names a message's payload in the unreadable report and
// counter and keys the report's once-per-type set. The registered message
// type is the name a rule author recognises and is bounded by the payload
// registry; a message with no valid type, built by hand or decoded in part,
// falls back to the payload's Go type.
func payloadTypeLabel(msg message.Message) string {
	if msg == nil {
		return "none"
	}
	if msgType := msg.Type(); msgType.IsValid() {
		return msgType.String()
	}
	if payload := msg.Payload(); payload != nil {
		return fmt.Sprintf("%T", payload)
	}
	return "none"
}

// reportUnkeyed logs at Warn, the first time this loaded rule is evaluated
// for an unkeyed message, that such a message has no record, so each match
// is an entry: on_enter runs every time and on_exit never,
// fire_every_n_events above 1 never fires, a cooldown never holds and no
// firing cap binds. One report per loaded rule says so without flooding the log; a
// rule loaded again reports again. When the message that triggers the report
// has an entity_id that is not a string, the line says so and names its JSON
// kind, so the operator looks at the value's type rather than for a missing
// field.
func (r *Rule) reportUnkeyed(ctx context.Context, msg message.Message) {
	if !r.unkeyedReported.CompareAndSwap(false, true) {
		return
	}
	cause := "rule evaluated a message with no entity_id"
	remedy := "send a core.json.v1 payload with an entity_id, or implement message.RuleKeyed on the payload type, for per-entity state"
	if kind, present := entityIDKind(msg); present {
		cause = "rule evaluated a message whose entity_id is a JSON " + kind + ", not a string, so the message is unkeyed"
		remedy = "send the entity_id as a string holding an entity ID for per-entity state"
	}
	slog.Default().WarnContext(ctx,
		cause+": no record is read or saved for it, so each match is an entry: on_enter runs every time and on_exit never, "+
			"fire_every_n_events above 1 never fires, a cooldown never holds and no firing cap binds",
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
