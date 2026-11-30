package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// natsPublisher sends a publish action's message over the rule processor's
// NATS client. A subject that a subject an output port of kind jetstream
// declares matches under NATS wildcard rules (`*` one token, a final `>` one
// or more) is published to its stream, and the publish waits for the stream's
// acknowledgement; it never falls back to a core message, so a missing or
// full stream fails the publish. Any other subject is published as a core
// NATS message, which nothing acknowledges. A failed publish is classified
// transient. Each message sent counts once on published. Safe for concurrent
// use: it changes nothing after construction.
type natsPublisher struct {
	client *natsclient.Client
	// streamSubjects are the subjects the jetstream output ports declare,
	// wildcards included.
	streamSubjects []string
	published      prometheus.Counter
}

var _ publisher = (*natsPublisher)(nil)

// newNATSPublisher builds the publisher over client for the processor's output
// ports, counting each message sent on published. It refuses, classified
// invalid, a port whose facts cannot be read, rather than send that port's
// subject as a core message.
func newNATSPublisher(client *natsclient.Client, outputs []component.Port, published prometheus.Counter) (*natsPublisher, error) {
	var streamSubjects []string
	for _, port := range outputs {
		facts, err := port.Facts()
		if err != nil {
			return nil, errs.WrapInvalid(fmt.Errorf("output port %q: %w", port.Name, err), processorName, "Start", "publisher")
		}
		if facts.Kind() != component.PortKindJetStream {
			continue
		}
		streamSubjects = append(streamSubjects, facts.NATSSubjects()...)
	}
	return &natsPublisher{client: client, streamSubjects: streamSubjects, published: published}, nil
}

// Publish sends data to subject, counting it on published.
func (p *natsPublisher) Publish(ctx context.Context, subject string, data []byte) error {
	return p.send(ctx, subject, data, p.published)
}

// send sends data to subject: to its stream, acknowledged, when a jetstream
// output port's subject matches it, else as a core NATS message. A message
// sent counts once on sent.
func (p *natsPublisher) send(ctx context.Context, subject string, data []byte, sent prometheus.Counter) error {
	var err error
	if p.toStream(subject) {
		_, err = p.client.PublishToStreamWithAck(ctx, subject, data)
	} else {
		err = p.client.Publish(ctx, subject, data)
	}
	if err != nil {
		return errs.WrapTransient(err, processorName, "Publish", "publish to "+subject)
	}
	sent.Inc()
	return nil
}

// toStream reports whether a jetstream output port's subject matches
// subject.
func (p *natsPublisher) toStream(subject string) bool {
	for _, declared := range p.streamSubjects {
		if subjectMatches(declared, subject) {
			return true
		}
	}
	return false
}

// subjectMatches reports whether subject matches declared token by token,
// as NATS matches a subscription: a whole-token `*` in declared stands for
// one token and a final whole-token `>` for one or more; every other token,
// one holding `*` or `>` beside other text included, matches only itself.
func subjectMatches(declared, subject string) bool {
	want, got := strings.Split(declared, "."), strings.Split(subject, ".")
	for i, token := range want {
		if token == ">" && i == len(want)-1 {
			return len(got) > i
		}
		if i == len(got) || (token != "*" && token != got[i]) {
			return false
		}
	}
	return len(want) == len(got)
}

// ruleEventsPort is the name of the output port a firing is announced on.
const ruleEventsPort = "rule_events"

// ruleEvents sends the rule-event notification: one JSON object per rule
// evaluation that attempted an action, through the publisher, so a jetstream
// port is acknowledged. Safe for concurrent use: after construction only
// failLogged changes, atomically.
type ruleEvents struct {
	publisher *natsPublisher
	packID    string
	sent      prometheus.Counter
	// subject is the port's one subject; refusal says why a notification
	// cannot be sent on the port, nil when it can.
	subject string
	refusal error
	// failLogged is set once a failed notification has been logged: later
	// failures are counted, not logged, so a port that cannot take them does
	// not flood the log until the processor is restarted.
	failLogged atomic.Bool
}

// ruleEvent is the notification's wire form.
type ruleEvent struct {
	RuleID    string    `json:"rule_id"`
	PackID    string    `json:"pack_id"`
	EntityID  string    `json:"entity_id"`
	EventType string    `json:"event_type"`
	Timestamp time.Time `json:"timestamp"`
}

// newRuleEvents returns the sender for the rule_events output port among
// outputs, counting each notification sent on sent, or nil when there is no
// such port. A port that does not declare exactly one subject is kept with
// its refusal, which each send returns, so every firing declares it.
func newRuleEvents(outputs []component.Port, publisher *natsPublisher, packID string, sent prometheus.Counter,
) *ruleEvents {
	for _, port := range outputs {
		if port.Name != ruleEventsPort {
			continue
		}
		events := &ruleEvents{publisher: publisher, packID: packID, sent: sent}
		facts, err := port.Facts()
		switch {
		case err != nil:
			events.refusal = fmt.Errorf("output port %q: %w", port.Name, err)
		case len(facts.NATSSubjects()) != 1:
			events.refusal = fmt.Errorf("output port %q declares %d subjects; a rule-event notification needs one",
				port.Name, len(facts.NATSSubjects()))
		default:
			events.subject = facts.NATSSubjects()[0]
		}
		return events
	}
	return nil
}

// send announces that rule ruleID attempted an action for key, empty for an
// unkeyed message, at now.
func (e *ruleEvents) send(ctx context.Context, ruleID, key string, now time.Time) error {
	if e.refusal != nil {
		return errs.WrapInvalid(e.refusal, processorName, "notify", "rule_events port")
	}
	data, err := json.Marshal(ruleEvent{RuleID: ruleID, PackID: e.packID, EntityID: key, EventType: "triggered",
		Timestamp: now.UTC()})
	if err != nil {
		return errs.WrapInvalid(fmt.Errorf("encode the rule-event notification: %w", err), processorName, "notify", "encode")
	}
	return e.publisher.send(ctx, e.subject, data, e.sent)
}
