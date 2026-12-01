package rule

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// The reasons of semengine_rule_message_failures_total, each set where the
// processor decides it, never read from an error's text.
const (
	// reasonTransient: every failure was a classified transient one before
	// any action, so the message is delivered again.
	reasonTransient = "transient"
	// reasonExhausted: the same, on the consumer's last allowed delivery.
	reasonExhausted = "exhausted"
	// reasonDecode: the message did not decode or failed validation.
	reasonDecode = "decode"
	// reasonConflict: a save met a record another writer changed.
	reasonConflict = "conflict"
	// reasonInvalid: a rule failed before any action, not transiently.
	reasonInvalid = "invalid"
	// reasonSave: a rule's save failed after its actions ran.
	reasonSave = "save"
	// reasonPanic: a rule's evaluation panicked.
	reasonPanic = "panic"
	// reasonPartial: a rule failed transiently and an action ran in the
	// same message.
	reasonPartial = "partial"
	// reasonInterrupted: the delivery was left unsettled and the processor
	// stopped taking input.
	reasonInterrupted = "interrupted"
	// reasonSettle: the acknowledgement, retry or termination call failed.
	reasonSettle = "settle"
	// reasonNotification: a rule-event notification was not sent. The
	// message is settled by its rules all the same.
	reasonNotification = "notification"
	// reasonDamaged: an entity's stored value did not decode, so none of
	// its rules was evaluated. Entity path only.
	reasonDamaged = "damaged"
)

// verdict is how one message is settled, decided from its rules' outcomes.
type verdict struct {
	decision natsclient.DeliveryDecision
	// reason is the failure reason; empty for an Ack.
	reason string
	// rule is the rule the reason is about; empty for an Ack.
	rule string
	// cause is that rule's error; nil for an Ack.
	cause error
}

// decide settles a message from its rules' outcomes, in load order.
//
// A rule whose evaluation returned no error leaves the message to be
// acknowledged, failed actions included: they were reported, counted and
// saved. A rule that failed otherwise terminates it, the first such rule in
// load order naming the reason: panic, conflict (checked before the class),
// save when its own actions ran, else invalid. Only when every failure is a
// classified transient one before any action is a retry possible: none when
// any rule of the message attempted an action (partial), none on the last
// allowed delivery (exhausted), else a retry (transient). A terminal outcome
// therefore wins over a retry whatever the rule order, and the processor's
// own decision never delivers a message again once an action was attempted.
func decide(outcomes []ruleOutcome, lastDelivery bool) verdict {
	var transient *ruleOutcome
	attempted := false
	for i := range outcomes {
		o := &outcomes[i]
		attempted = attempted || o.step.fired.attempted()
		if o.err == nil {
			continue
		}
		reason := ""
		switch {
		case o.panicked:
			reason = reasonPanic
		case errors.Is(o.err, errs.ErrRevisionMismatch):
			reason = reasonConflict
		case o.step.fired.attempted():
			reason = reasonSave
		case errs.IsTransient(o.err):
			if transient == nil {
				transient = o
			}
			continue
		default:
			reason = reasonInvalid
		}
		return verdict{decision: natsclient.DeliveryDecisionTerminate, reason: reason, rule: o.rule.def.ID, cause: o.err}
	}
	if transient == nil {
		return verdict{decision: natsclient.DeliveryDecisionAck}
	}
	v := verdict{decision: natsclient.DeliveryDecisionTerminate, rule: transient.rule.def.ID, cause: transient.err}
	switch {
	case attempted:
		v.reason = reasonPartial
	case lastDelivery:
		v.reason = reasonExhausted
	default:
		v.decision, v.reason = natsclient.DeliveryDecisionRetry, reasonTransient
	}
	return v
}

// lastDelivery reports whether delivered, a message's delivery count, is the
// last the consumer allows; maxDeliver 0 or below allows any number.
func lastDelivery(delivered uint64, maxDeliver int) bool {
	return maxDeliver > 0 && delivered >= uint64(maxDeliver)
}

// recordFailure declares one message the processor did not take to an Ack:
// one Error line naming the pack, port, rule, key and reason, one count of
// the reason and one shell error. what says what happens to the message.
func (p *Processor) recordFailure(port string, v verdict, key, messageID, what string) {
	slog.Default().Error("rule processor: "+what,
		slog.String("pack_id", p.packID),
		slog.String("port", port),
		slog.String("reason", v.reason),
		slog.String("rule_id", v.rule),
		slog.String("key", key),
		slog.String("message_id", messageID),
		slog.Any("error", v.cause))
	p.metrics.failures.WithLabelValues(p.packID, v.reason).Inc()
	p.lifecycle.CountError()
}

// failureOutcome says, for the Error line, what a verdict does to a message.
func failureOutcome(v verdict, core bool) string {
	switch {
	case core:
		return fmt.Sprintf("core NATS message not fully handled (%s); core NATS has no redelivery, so it is not handled again", v.reason)
	case v.decision == natsclient.DeliveryDecisionRetry:
		return "message failed transiently before any action; delivered again after the retry delay"
	default:
		return fmt.Sprintf("message terminated (%s); it is not delivered again", v.reason)
	}
}
