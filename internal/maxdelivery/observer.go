package maxdelivery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/internal/lifecycleguard"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// observerConsumerName is the one durable every observer binds. Observers on several
// connections share it, so the server hands each notice to one of them, and the durable keeps
// what has been acknowledged across restarts.
const observerConsumerName = "semengine-max-delivery-observer"

// Observer binds the durable consumer on MAX_DELIVERY_EVENTS and counts and logs each notice in
// it. It never creates the stream: config.StreamsManager.EnsureStreams does, before Start. An
// Observer starts once; Stop ends its delivery and keeps the durable.
type Observer struct {
	client    *natsclient.Client
	handler   *handler
	lifecycle lifecycleguard.Guard
	// handle and drainIssued are written by start and cleanup, which the guard never runs at
	// the same time and runs cleanup only after start has returned, so they need no lock.
	handle      jetstream.ConsumeContext
	drainIssued bool
}

// New builds an observer on client. It registers the observer's counters on registry through
// metric.RegisterOrGet, so observers sharing a registry share their counters; with a nil
// registry they are registered nowhere and the error-level log records on logger are the signal.
// A nil client or logger is refused as invalid input.
func New(client *natsclient.Client, registry *metric.MetricsRegistry, logger *slog.Logger) (*Observer, error) {
	if client == nil {
		return nil, errs.WrapInvalid(errors.New("nil NATS client"), "MaxDeliveryObserver", "New", "missing NATS client")
	}
	if logger == nil {
		return nil, errs.WrapInvalid(errors.New("nil logger"), "MaxDeliveryObserver", "New", "missing logger")
	}
	h, err := newHandler(registry, logger)
	if err != nil {
		return nil, fmt.Errorf("register max-delivery observer metrics: %w", err)
	}
	return &Observer{client: client, handler: h}, nil
}

// Start binds the durable on MAX_DELIVERY_EVENTS under ctx and returns once delivery has begun;
// each notice is then handled under a context the client owns, so ending ctx afterwards stops
// nothing. It fails, holding nothing, when the stream stays missing (an error matching
// natsclient.ErrStreamNotVisible), when the client is not connected, when this connection
// already runs an observer (invalid input), or when the server refuses the consumer. A second
// Start is refused.
func (o *Observer) Start(ctx context.Context) error {
	return o.lifecycle.Start(ctx, o.start, o.cleanup)
}

// start is Start's work, run by the lifecycle guard; a failure is rolled back through cleanup.
func (o *Observer) start(ctx context.Context) error {
	handle, err := o.client.ConsumeInternalStreamWithConfig(ctx, observerConsumerConfig(), o.handler.handle)
	if err != nil {
		return fmt.Errorf("start max-delivery observer: %w", err)
	}
	o.handle = handle
	return nil
}

// Stop ends delivery and returns nil once no handler of the observer is running and the
// connection's claim on the durable is released, so another observer can start on the same
// connection. It keeps the durable and what it has acknowledged. If ctx ends first it returns
// that context's error, and a later Stop finishes the job.
func (o *Observer) Stop(ctx context.Context) error {
	return o.lifecycle.Stop(ctx)
}

// cleanup is the one cleanup the lifecycle guard runs for a failed Start and for every Stop. The
// drain is issued once; a later cleanup waits on the same drain. The handle's Closed() is not the
// wait: it can close while a handler still runs, and WaitConsumerHandlers returns only once every
// handler has returned and the claim is released (ADR-112).
func (o *Observer) cleanup(ctx context.Context) error {
	if o.handle == nil {
		return nil
	}
	if !o.drainIssued {
		o.handle.Drain()
		o.drainIssued = true
	}
	return o.client.WaitConsumerHandlers(ctx, o.handle)
}

// observerConsumerConfig is the durable every observer binds: every stored notice, explicit
// acknowledgement, and no delivery limit, since a limit would park the observer's own notices.
// The stream is never created here.
func observerConsumerConfig() natsclient.StreamConsumerConfig {
	return natsclient.StreamConsumerConfig{
		StreamName:    captureStreamName,
		ConsumerName:  observerConsumerName,
		FilterSubject: advisorySubjectPrefix + ".>",
		DeliverPolicy: "all",
		AckPolicy:     "explicit",
		MaxDeliver:    0,
		AutoCreate:    false,
	}
}
