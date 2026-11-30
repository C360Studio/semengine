package rule

import (
	"context"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// natsPublisher sends a publish action's message over the rule processor's
// NATS client. A subject an output port of kind jetstream declares is
// published to its stream, and the publish waits for the stream's
// acknowledgement; any other subject is published as a core NATS message,
// which nothing acknowledges. A failed publish is classified transient. Each
// message sent counts once on published. Safe for concurrent use: it changes
// nothing after construction.
type natsPublisher struct {
	client *natsclient.Client
	// streamSubjects are the subjects the jetstream output ports declare,
	// matched exactly.
	streamSubjects map[string]struct{}
	published      prometheus.Counter
}

var _ publisher = (*natsPublisher)(nil)

// newNATSPublisher builds the publisher over client for the processor's output
// ports, counting each message sent on published. It refuses, classified
// invalid, a port whose facts cannot be read, rather than send that port's
// subject as a core message.
func newNATSPublisher(client *natsclient.Client, outputs []component.Port, published prometheus.Counter) (*natsPublisher, error) {
	streamSubjects := map[string]struct{}{}
	for _, port := range outputs {
		facts, err := port.Facts()
		if err != nil {
			return nil, errs.WrapInvalid(fmt.Errorf("output port %q: %w", port.Name, err), processorName, "Start", "publisher")
		}
		if facts.Kind() != component.PortKindJetStream {
			continue
		}
		for _, subject := range facts.NATSSubjects() {
			streamSubjects[subject] = struct{}{}
		}
	}
	return &natsPublisher{client: client, streamSubjects: streamSubjects, published: published}, nil
}

// Publish sends data to subject: to its stream, acknowledged, when a jetstream
// output port declares the subject, else as a core NATS message.
func (p *natsPublisher) Publish(ctx context.Context, subject string, data []byte) error {
	var err error
	if _, ok := p.streamSubjects[subject]; ok {
		_, err = p.client.PublishToStreamWithAck(ctx, subject, data)
	} else {
		err = p.client.Publish(ctx, subject, data)
	}
	if err != nil {
		return errs.WrapTransient(err, processorName, "Publish", "publish to "+subject)
	}
	p.published.Inc()
	return nil
}
