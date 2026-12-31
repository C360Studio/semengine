package natsclient

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"runtime/debug"
	"sync"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/pkg/errs"
)

// ownedDelivery tracks the handler invocations of one subscription or consumer the client created,
// so that Close knows when they have all returned. nats.go v1.55.0 cannot tell it: a forced close
// does not wait for a running callback (nats.go:6284-6315), a drain gives up after its timeout with
// a callback running (:6437-6465, :6490-6491), and a consumer's Closed() closes at once for an
// invalid subscription (jetstream/pull.go:855-870).
//
// The native library delivers on one goroutine per subscription, so at most one invocation runs
// at a time. Once end has been recorded no invocation starts: a delivery handed over after that is
// refused (refuse).
type ownedDelivery struct {
	m     *Client
	attrs []any // what the refusal log names besides the subject

	mu      sync.Mutex
	running int
	ended   bool

	// done closes once the end is recorded and no invocation runs.
	done chan struct{}
}

func newOwnedDelivery(m *Client, attrs ...any) *ownedDelivery {
	return &ownedDelivery{m: m, attrs: attrs, done: make(chan struct{})}
}

// run runs fn as one handler invocation, unless the end has already been recorded, in which case
// the delivery is refused and fn never runs.
func (d *ownedDelivery) run(subject func() string, fn func()) {
	if !d.enter() {
		d.refuse(subject())
		return
	}
	defer d.exit()
	fn()
}

func (d *ownedDelivery) enter() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ended {
		return false
	}
	d.running++
	d.m.handlersRunning.Add(1)
	return true
}

func (d *ownedDelivery) exit() {
	d.m.handlersRunning.Add(-1)
	d.mu.Lock()
	d.running--
	last := d.ended && d.running == 0
	d.mu.Unlock()
	if last {
		d.complete()
	}
}

// end records that native delivery has ended, or claims to have: no invocation starts after it.
// It may be called more than once.
func (d *ownedDelivery) end() {
	d.mu.Lock()
	first := !d.ended
	d.ended = true
	idle := first && d.running == 0
	d.mu.Unlock()
	if idle {
		d.complete()
	}
}

// complete runs exactly once: from end when nothing runs, or from the exit of the invocation that
// was running when end was recorded.
func (d *ownedDelivery) complete() {
	close(d.done)
}

// refuse declares a delivery dropped because its subscription's end was already recorded. It is
// safe to drop: with an explicit or all ack policy the message stays unacknowledged and the server
// redelivers it after its ack wait. With AckNone, and on a core subscription, it is lost, as the
// buffered messages the native library discards at the same moment are (nats.go:3801-3803,
// :3817-3828; jetstream/pull.go:58-61). That AckNone loss is accepted.
func (d *ownedDelivery) refuse(subject string) {
	attrs := append([]any{slog.String("subject", subject)}, d.attrs...)
	d.m.logger.Warn("NATS client refused a delivery after its subscription ended", attrs...)
	if d.m.jsMetrics != nil {
		d.m.jsMetrics.recordError("late_delivery_refused")
	}
}

// recoverCoreHandler, deferred around a core subscription's handler, recovers its panic (only a root
// process lets a panic end it), logs it with its stack and counts it on the JetStream error metric,
// and then answers msg with replyErr. A nil replyErr sends nothing: a Subscribe handler answers for
// itself and may already have. The message is lost, as core NATS keeps no copy to redeliver.
func (c *Client) recoverCoreHandler(msg *nats.Msg, replyErr error) {
	r := recover()
	if r == nil {
		return
	}
	c.jsMetrics.recordError("handler_panic")
	c.logger.Error("panic in core NATS message handler; the message is lost",
		slog.Any("panic", r), slog.String("subject", msg.Subject), slog.String("stack", string(debug.Stack())))
	if err := RespondError(msg, replyErr); err != nil && !errors.Is(err, errMissingReplySubject) {
		c.logger.Error("natsclient: failed to publish handler-panic reply",
			slog.String("subject", msg.Subject), slog.String("publish_err", err.Error()))
	}
}

// consumerOwnership is the client's hold on one consumer from just before native Consume is called
// until every handler invocation has returned. Its goroutine is admitted as client-owned work before
// native Consume, so Close joins it whatever happens next.
type consumerOwnership struct {
	delivery *ownedDelivery
	handle   chan jetstream.ConsumeContext // nil: native Consume failed
	released chan struct{}
}

// ownConsumer admits the consumer's ownership goroutine, which waits for the native handle's
// Closed(), records the end, waits for the running invocation, and then calls release. It reports
// false, and admits nothing, once Close has begun.
//
// Close drains the client's connection, which ends the consumers made on it gracefully.
//
// cancelHandlers, when not nil, cancels the context the client owns for this consumer's handlers.
// The goroutine calls it as soon as Close begins, and once every handler invocation has returned.
// When ownConsumer reports false the caller cancels.
func (c *Client) ownConsumer(
	d *ownedDelivery, cancelHandlers context.CancelFunc, release func(started bool),
) (*consumerOwnership, bool) {
	if cancelHandlers == nil {
		cancelHandlers = func() {}
	}
	o := &consumerOwnership{delivery: d, handle: make(chan jetstream.ConsumeContext, 1), released: make(chan struct{})}
	c.mu.Lock()
	closing := c.closingSignalLocked()
	c.mu.Unlock()
	if !c.startBackground(workClaimRelease, func() {
		defer close(o.released)
		var h jetstream.ConsumeContext
		select {
		case h = <-o.handle:
		case <-closing:
			cancelHandlers()
			h = <-o.handle
		}
		if h != nil {
			closed := h.Closed()
			select {
			case <-closed:
			case <-closing:
				cancelHandlers()
				<-closed
			}
		}
		// Closed() alone is not the end of the handlers (jetstream/pull.go:822-837): it can
		// close while one still runs. d.done is. Delivery can have ended before Close begins (the
		// caller's Stop, or a native end), so Close beginning still cancels a running handler.
		d.end()
		select {
		case <-d.done:
		case <-closing:
			cancelHandlers()
			<-d.done
		}
		cancelHandlers()
		release(h != nil)
	}) {
		return nil, false
	}
	return o, true
}

// failed hands over a native Consume that returned an error and returns once the claim has been
// released, so a caller that retries does not meet its own claim.
func (o *consumerOwnership) failed() {
	o.handle <- nil
	<-o.released
}

// commitConsumer hands the started native handle to the ownership goroutine. If Close has begun
// meanwhile, delivery is stopped and the setup returns nats.ErrConnectionClosed with no handle once
// every handler invocation has returned, or ctx's error first if ctx ends; either way the claim is
// held until the handlers have returned and Close joins them.
func (c *Client) commitConsumer(
	ctx context.Context, operation string, o *consumerOwnership, h jetstream.ConsumeContext,
) (jetstream.ConsumeContext, error) {
	o.handle <- h
	if !c.isClosing() {
		c.recordConsumerRelease(h, o.released)
		return h, nil
	}
	h.Stop()
	select {
	case <-o.released:
		return nil, errs.Wrap(nats.ErrConnectionClosed, "Client", operation, "client closed while starting consumer")
	case <-ctx.Done():
		return nil, errs.WrapTransient(ctx.Err(), "Client", operation,
			"setup context ended while the refused consumer's handlers run")
	}
}

// recordConsumerRelease records h, a handle about to be returned to the caller, with released,
// for WaitConsumerHandlers. nats.go v1.55.0 returns a pointer (*pullSubscription,
// jetstream/pull.go:232, :426); a handle that is not comparable cannot be a lookup key and is not
// recorded, so WaitConsumerHandlers refuses it as unknown.
func (c *Client) recordConsumerRelease(h jetstream.ConsumeContext, released <-chan struct{}) {
	if !reflect.ValueOf(h).Comparable() {
		return
	}
	c.consumerReleasesMu.Lock()
	defer c.consumerReleasesMu.Unlock()
	if c.consumerReleases == nil {
		c.consumerReleases = make(map[jetstream.ConsumeContext]<-chan struct{})
	}
	c.consumerReleases[h] = released
}

// WaitConsumerHandlers waits until delivery on the consumer whose handle this client returned
// from ConsumeStreamWithConfig, ConsumeStreamWithConfigContexts or
// ConsumeInternalStreamWithConfig has ended, every handler invocation of it has returned and its
// durable claim is released, so a consumer with the same durable can start on this client. From
// then on no handler of it starts; a later delivery is refused, logged and counted.
//
// It waits and stops nothing: ending delivery stays the caller's (Drain or Stop on its handle) or
// Close's. The handle's Closed() is not this wait: it can close while a handler still runs
// (jetstream/pull.go:855-870 at nats.go v1.55.0). How long delivery takes to end after a Drain is
// not promised.
//
// If ctx ends first it returns an error matching ctx.Err() and changes nothing; a later call
// waits again. A handle stays known for the client's life, so a call after its handlers finished,
// or after Close returned nil, returns nil at once. A nil ctx, and a handle this client did not
// return (nil, another client's, a value nats.go never made), are refused at once as invalid
// input. It never closes, drains or reconnects the client.
func (c *Client) WaitConsumerHandlers(ctx context.Context, handle jetstream.ConsumeContext) error {
	if ctx == nil {
		return errs.WrapInvalid(errors.New("nil context"), "Client", "WaitConsumerHandlers", "missing context")
	}
	var released <-chan struct{}
	if reflect.ValueOf(handle).Comparable() {
		c.consumerReleasesMu.Lock()
		released = c.consumerReleases[handle]
		c.consumerReleasesMu.Unlock()
	}
	if released == nil {
		return errs.WrapInvalid(errors.New("consumer handle not returned by this client"),
			"Client", "WaitConsumerHandlers", "look up consumer")
	}
	select {
	case <-released:
		return nil
	default:
	}
	select {
	case <-released:
		return nil
	case <-ctx.Done():
		return errs.WrapTransient(ctx.Err(), "Client", "WaitConsumerHandlers",
			"context ended before the consumer's handlers returned")
	}
}

// consumerAttrs names a consumer in the refusal log.
func consumerAttrs(stream, consumer string, ack jetstream.AckPolicy) []any {
	return []any{slog.String("stream", stream), slog.String("consumer", consumer), slog.String("ack_policy", ack.String())}
}
