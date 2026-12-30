// Package natsclient provides JetStream stream management utilities.
package natsclient

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/pkg/errs"
)

// StreamConsumerConfig configures a JetStream consumer.
type StreamConsumerConfig struct {
	// StreamName is the name of the stream to consume from (required).
	StreamName string

	// ConsumerName is the durable consumer name. If empty, creates an ephemeral consumer.
	ConsumerName string

	// FilterSubject filters messages within the stream. If empty, receives all messages.
	FilterSubject string

	// DeliverPolicy determines where to start delivering messages: "all"
	// (the default when empty), "last", "last_per_subject" or "new". Any other
	// value is refused before a stream or consumer is created. There is no
	// start-time policy: nothing here carries a start time.
	DeliverPolicy string

	// AckPolicy determines how messages are acknowledged: "explicit" (the
	// default when empty), "none" or "all". Any other value is refused before a
	// stream or consumer is created.
	AckPolicy string

	// MaxDeliver is the maximum number of delivery attempts (0 = unlimited).
	MaxDeliver int

	// AckWait is how long to wait for an ack before redelivery.
	// Default is 30 seconds.
	AckWait time.Duration

	// MaxAckPending limits the number of outstanding (unacknowledged) messages
	// that can be delivered to a consumer. This provides backpressure to prevent
	// overwhelming the consumer. 0 leaves it unset, so NATS applies inherited,
	// default, or server/account-capped policy; -1 means unlimited outstanding acks.
	MaxAckPending int

	// AutoCreate enables automatic stream creation if it doesn't exist.
	AutoCreate bool

	// AutoCreateConfig is used when auto-creating a stream.
	// If nil, defaults are used based on FilterSubject.
	AutoCreateConfig *StreamAutoCreateConfig

	// BackOff overrides AckWait per retry attempt. Index 0 is the first retry
	// wait, index 1 is the second, and so on. The last value is used for all
	// subsequent retries. If empty, AckWait applies uniformly.
	BackOff []time.Duration

	// MessageTimeout is the context timeout for processing each message.
	// This timeout is passed to the handler and should accommodate the full
	// processing time including any downstream calls (e.g., LLM requests).
	// Default is 30 seconds if not specified.
	MessageTimeout time.Duration

	// DisableMessageTimeout keeps the handler context bound to the consumer
	// lifecycle. Use only when the handler applies its own ordinary work deadline
	// and needs to retain an in-flight delivery across that deadline.
	DisableMessageTimeout bool
}

// PortConsumerContext identifies the component port that owns a consumer.
// Stream, consumer, and policy values are derived from the final configuration and NATS.
type PortConsumerContext struct {
	Component      string
	Port           string
	ComponentOwned bool
}

// StreamAutoCreateConfig configures automatic stream creation.
type StreamAutoCreateConfig struct {
	// Subjects for the stream. If empty, derived from FilterSubject.
	Subjects []string

	// Storage type: "file" (default) or "memory". Any other value is refused.
	Storage string

	// Retention policy: "limits" (default), "interest" or "workqueue". Any other
	// value is refused.
	Retention string

	// MaxAge is the maximum age of messages. REQUIRED and must be positive:
	// auto-create is stream provisioning, and an ordinary stream declares finite
	// bounds (see CheckStreamBounds). There is no framework default — one would be
	// a bound nobody chose, indistinguishable in the operator surface from one
	// somebody did, which is what the bounds requirement exists to end.
	MaxAge time.Duration

	// Duplicates is the server-side duplicate-detection window for the
	// Nats-Msg-Id header (ADR-055). Zero leaves the NATS server
	// default (2m: server/stream.go:1903 at nats-server v2.15.2, read, not
	// measured). ensureStreamForConsumer clamps it down to MaxAge when it
	// exceeds it; the clamp is natsclient's own. That the server rejects
	// creation when it exceeds MaxAge is not measured, and not promised.
	Duplicates time.Duration

	// MaxBytes is the maximum total size. REQUIRED and must be positive, for the
	// same reason as MaxAge: JetStream reads 0 and -1 alike as unlimited, so
	// neither is a declaration.
	MaxBytes int64

	// Discard is what happens at the ceiling: jetstream.DiscardOld evicts the
	// oldest, jetstream.DiscardNew refuses the write.
	//
	// It exists here so an auto-create path can carry a declaration's discard
	// policy. Without it this struct could express a bound but not what happens
	// when the bound is reached, so a caller recreating a stream from an operator's
	// declaration silently substituted DiscardOld — the zero value — for whatever
	// they chose. It cannot be REQUIRED (DiscardOld being the zero value is exactly
	// why), but it can at least be expressible.
	Discard jetstream.DiscardPolicy

	// MaxMsgs is the maximum number of messages (0 = unlimited).
	MaxMsgs int64

	// Replicas is the number of replicas (default 1).
	Replicas int
}

// DefaultStreamConfig returns the auto-create defaults for the fields that HAVE
// defaults: storage tier, retention policy and replica count.
//
// It deliberately declares NO bounds: a default MaxAge with MaxBytes unset is
// the silent framework default the bounds requirement keeps out of the
// configuration path, a retention window nobody chose and no size ceiling at
// all. A caller that auto-creates must state its own bounds; CheckStreamBounds
// refuses the creation otherwise.
func DefaultStreamConfig() *StreamAutoCreateConfig {
	return &StreamAutoCreateConfig{
		Storage:   "file",
		Retention: "limits",
		Replicas:  1,
	}
}

// EnsureStream creates a stream if it doesn't exist, or returns the existing one.
func (c *Client) EnsureStream(ctx context.Context, cfg jetstream.StreamConfig) (jetstream.Stream, error) {
	if ctx == nil {
		return nil, nilContextError("EnsureStream")
	}
	// Fail closed on a KV/ObjectStore backing-stream name before anything else,
	// so the refusal does not depend on connection state. This seam is
	// operator-reachable — a component may take a stream name from its config
	// JSON and pass it straight through with a MaxAge — and while get-or-create
	// cannot restamp a LIVE bucket, on a fresh deployment it would name-squat the
	// bucket's reserved stream with a foreign TTL and the wrong subjects, which
	// the bucket's later catalog acquisition then collides with.
	if err := CheckOrdinaryStreamName(cfg.Name, "natsclient.Client.EnsureStream"); err != nil {
		return nil, errs.WrapFatal(err, "Client", "EnsureStream",
			"validate stream name "+cfg.Name)
	}

	if c.Status() != StatusConnected {
		return nil, ErrNotConnected
	}

	js, err := c.JetStream()
	if err != nil {
		return nil, err
	}

	// Try to get existing stream first
	stream, err := js.Stream(ctx, cfg.Name)
	if err == nil {
		// The caller's configuration is about to be discarded, which is correct —
		// a non-owner must not restamp another owner's stream — but doing it in
		// silence is how a stream two components declare has its limits decided
		// permanently by boot order with no diagnostic on either side.
		c.reportBindDivergence(cfg, stream)
		return stream, nil
	}

	// If not found, create it
	if errors.Is(err, jetstream.ErrStreamNotFound) {
		// The bounds requirement applies HERE rather than at the top of the
		// function, because that is the difference between "this caller is about
		// to create an under-declared stream" and "this caller is binding a
		// stream someone else already created". Refusing the second would make a
		// non-owner unable to read an existing stream, which is not its call;
		// see stream_bounds.go.
		if err := CheckStreamBounds(cfg, "natsclient.Client.EnsureStream"); err != nil {
			return nil, errs.WrapFatal(err, "Client", "EnsureStream",
				"validate stream bounds for "+cfg.Name)
		}
		stream, err = js.CreateStream(ctx, cfg)
		if err != nil {
			c.jsMetrics.recordError("create_stream")
			return nil, errs.WrapTransient(err, "Client", "EnsureStream", "failed to create stream "+cfg.Name)
		}
		c.jsMetrics.trackStream(cfg.Name, stream)
		return stream, nil
	}

	return nil, errs.WrapTransient(err, "Client", "EnsureStream", "failed to get stream "+cfg.Name)
}

// reportBindDivergence logs what binding an existing stream discarded.
//
// WARN rather than Info, and on EVERY bind rather than once. The condition is not
// an error — the call succeeded and returning the existing stream is correct — but
// it means a declaration in this process's code or configuration is not in effect,
// and nothing else will ever say so. Repetition is part of the signal for the same
// reason it is on the provisioner's repair path: a divergence that reappears on
// every boot, with the observed value alternating between two processes' values, is
// contested ownership rather than one stale stream.
//
// It reports and returns. No field is written, no error is produced, and the
// caller receives the same stream it would have received before.
func (c *Client) reportBindDivergence(declared jetstream.StreamConfig, stream jetstream.Stream) {
	if c.logger == nil || stream == nil {
		return
	}
	info := stream.CachedInfo()
	if info == nil {
		// Nothing to compare against. Silence is right here: claiming a divergence
		// we could not measure would be worse than not measuring it.
		return
	}

	// An UNBOUNDED live stream is reported on its own terms, because the
	// declared-versus-observed comparison cannot see this case. That comparison
	// comes from the caller's declaration, and an under-declared caller — the one
	// the create-versus-bind split sends down this path — declares nothing to
	// compare. This fires on a property of the LIVE STREAM instead, so it has none
	// of the false-positive problem, and it is the migration signal for a stream
	// that predates the bounds requirement: creation would have been refused, and
	// binding leaves it exactly as unbounded as it was.
	if info.Config.MaxAge <= 0 || info.Config.MaxBytes <= 0 {
		c.logger.Warn(
			"bound an existing ORDINARY stream that declares no finite bounds; creating it today would be "+
				"refused, and binding it does not repair it",
			slog.String("stream", declared.Name),
			slog.String("observed_max_age", unlimitedOr(info.Config.MaxAge)),
			slog.String("observed_max_bytes", unlimitedOrBytes(info.Config.MaxBytes)),
			slog.String("remedy",
				"this is a migration condition, not contested ownership: the stream's owner should set "+
					"finite limits on it (`nats stream edit`), or declare it in configuration so the stream "+
					"provisioner reconciles it. An archive whose contract is permanence belongs in "+
					"archival_streams instead"),
		)
	}

	divergences := DiffDeclaredStream(declared, info.Config)
	if len(divergences) == 0 {
		return
	}

	c.logger.Warn(
		"bound an existing stream whose live configuration diverges from this caller's declaration; "+
			"the declaration is NOT in effect and nothing restamped the stream",
		slog.String("stream", declared.Name),
		slog.Any("divergence", DivergenceLabels(divergences)),
		slog.String("remedy",
			"if the live stream declares no bound at all this is a MIGRATION condition — its owner sets "+
				"finite limits on it, or declares it in configuration so the provisioner reconciles it. If "+
				"it declares a DIFFERENT bound, two owners are declaring one stream: give this caller its "+
				"own stream name, or agree one owner and have the others bind by name without declaring "+
				"limits they do not own"),
	)
}

// Bounds on how long a consumer setup tolerates a stream that the node serving
// the request has not applied yet. Fixed package constants: sized once by the
// framework, never configured, never predicted by a caller.
//
// A clustered JetStream answers stream creation from the meta leader while every
// other node applies that assignment from the meta Raft log asynchronously. A
// process whose connection lands on a lagging node — cold start on freshly
// provisioned storage, or a node rejoining after a partition — is answered
// 404/10059 for a stream that provably exists, moments after EnsureStreams
// proved it. That window is a fact the framework can observe and the operator
// cannot, so the framework absorbs it here rather than exporting a wait-first
// method to remember or a timeout to guess.
const (
	// streamVisibilityProbeInterval spaces re-observations of the serving node's
	// own view. Metadata apply completes in milliseconds on a healthy cluster, so
	// probing is frequent enough to add no perceptible boot latency, and the
	// budget still caps the pathological case at ~100 lightweight STREAM.INFO
	// requests.
	streamVisibilityProbeInterval = 50 * time.Millisecond
	// streamVisibilityBudget bounds the TOTAL wait before an absent stream is
	// reported as absent: it is how long a node may lag the cluster's stream
	// metadata, and it stays small so a genuinely missing stream still fails boot
	// promptly.
	streamVisibilityBudget = 5 * time.Second
)

// ErrStreamNotVisible reports that a stream this connection was told did not
// exist stayed absent for the framework's entire stream-visibility budget.
//
// It is the only durable evidence of absence natsclient produces, and a caller
// deciding anything for the process lifetime — disabling a subscriber, skipping
// a component, reporting a deployment shape — branches on THIS. A bare
// jetstream.ErrStreamNotFound is not evidence of absence: on a clustered
// deployment it may also be what a node that has not applied the meta
// assignment says about a stream that exists (not measured: no test here runs a
// cluster), and it also reaches a consumer-setup caller from consumer CREATION
// and consumer OBSERVATION, neither of which is a statement about the stream's
// existence at all.
//
// The contract, in three parts, is natsclient's own logic, tested with a
// stand-in for JetStream (stream_visibility_test.go):
//   - Produced only when the visibility budget was spent re-observing a stream
//     reported absent on this connection.
//   - Always joined with the absent classification, so
//     errors.Is(err, jetstream.ErrStreamNotFound) holds on the same error.
//   - NEVER produced when the caller's context ended the wait. That error
//     carries the caller's own cause joined with the absent classification,
//     because a wait the caller cut short measured nothing.
var ErrStreamNotVisible = errors.New("stream not visible for the whole stream-visibility budget")

// awaitStreamVisible resolves a stream handle, tolerating ONLY the
// not-yet-applied window above. Every other failure — permission denial,
// transport fault, cancelled caller, a probe that never got a reply — is a real
// answer and is returned on first observation, so this stays a bounded
// propagation tolerance and never becomes retry-until-green.
//
// Absence is what COMPLETED probes said, never what an incomplete one implies.
// ErrStreamNotVisible is minted at exactly one place: the budget running out
// BETWEEN probes that all answered not-found. A probe that ends on its own
// context — the budget or the caller cutting it short, or a lost reply —
// observed nothing, so its error is returned joined with the last completed
// absence and carries no sentinel. Treating that as evidence would convert loss
// of observability into a durable claim, which is the failure the sentinel
// exists to prevent.
//
// The wait is bounded by the caller's context AND the budget, whichever ends
// first, and completes before returning: no goroutine outlives the call. Every
// ending keeps jetstream.ErrStreamNotFound reachable through errors.Is once a
// probe has seen it, so the call site's existing transient wrap still classifies
// the failure as an absent stream.
func (c *Client) awaitStreamVisible(
	ctx context.Context, js jetstream.JetStream, name string,
) (jetstream.Stream, error) {
	started := time.Now()
	deadline := started.Add(streamVisibilityBudget)

	probe := time.NewTicker(streamVisibilityProbeInterval)
	defer probe.Stop()

	var absent error
	for {
		// Checked before probing, never after: a probe is never STARTED with less
		// than one interval of budget left, so the budget cannot expire under an
		// in-flight request and this exit — not a mid-request deadline — is how a
		// genuinely absent stream ends the wait, on every run.
		if absent != nil && time.Until(deadline) < streamVisibilityProbeInterval {
			return nil, streamNotVisible(ctx, absent)
		}

		probeCtx, cancelProbe := context.WithDeadline(ctx, deadline)
		stream, err := js.Stream(probeCtx, name)
		cancelProbe()

		switch {
		case err == nil:
			if absent != nil {
				// The only report of a wait that succeeded. Logged once on
				// completion, never per probe: a multi-second stall at boot is
				// otherwise invisible, while per-probe logging would bury it.
				c.logger.Info("stream became visible after waiting for cluster metadata propagation",
					slog.String("stream", name),
					slog.Duration("waited", time.Since(started)))
			}
			return stream, nil
		case errors.Is(err, jetstream.ErrStreamNotFound):
			absent = err
		default:
			// Everything else, INCLUDING this probe's own deadline or cancellation.
			// A probe that got no reply observed nothing, so it cannot contribute
			// evidence; it is returned as itself, joined with the last completed
			// absence only so the classification callers already branch on stays
			// reachable.
			if absent != nil {
				return nil, errors.Join(err, absent)
			}
			return nil, err
		}

		select {
		case <-ctx.Done():
			// Cancelled between probes: streamNotVisible reports the caller's own
			// cause, and mints no sentinel.
			return nil, streamNotVisible(ctx, absent)
		case <-probe.C:
		}
	}
}

// streamNotVisible explains which bound ended the wait while keeping the absent
// classification — and, when the caller ended it, the caller's own cause —
// reachable through errors.Is.
//
// The two endings are told apart by ErrStreamNotVisible, which only the spent
// budget carries — see that sentinel for the caller-facing contract. Both
// endings keep the absent classification reachable, so an if/else chain that
// tests jetstream.ErrStreamNotFound decides by ORDER, not by exclusivity;
// branching on the sentinel is what makes the distinction by construction.
func streamNotVisible(ctx context.Context, absent error) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("operation context ended while waiting for stream visibility: %w",
			errors.Join(err, absent))
	}
	return fmt.Errorf("stream visibility budget %s exhausted: %w",
		streamVisibilityBudget, errors.Join(ErrStreamNotVisible, absent))
}

// ConsumeStreamWithConfig creates a port-backed JetStream consumer with full
// configuration. The caller owns the exact returned native handle and should
// Drain it when it is done with it. Closed can report the end early once
// delivery was stopped without a drain or the connection was force-closed
// (nats.go jetstream/pull.go:822-837); a nil Client.Close is the proof that no
// handler invocation is still running. Client.Close stops and joins this
// consumer if the caller has not. Once Close has begun this method returns
// nats.ErrConnectionClosed. The handler receives the raw jetstream.Msg and must
// settle it with Ack, Nak, or Term.
//
// ctx is used for the setup only and is not retained. It does not end a wait
// behind a write the server is not reading: such a write holds the setup until
// it completes or nats.go's write timeout (one minute by default,
// WithWriteTimeout) ends it (measured at nats.go v1.55.0, ADR-112). Each
// handler's context descends from a context the client owns for this consumer:
// it is cancelled when Close begins, and Close joins every handler invocation.
// A caller that wants its own parent for the handlers uses
// ConsumeStreamWithConfigContexts.
func (c *Client) ConsumeStreamWithConfig(
	ctx context.Context,
	owner PortConsumerContext,
	cfg StreamConsumerConfig,
	handler func(ctx context.Context, msg jetstream.Msg),
) (jetstream.ConsumeContext, error) {
	handlerCtx, cancelHandlers := clientOwnedHandlerContext()
	h, err := c.consumePortStreamWithConfigContexts(
		ctx, handlerCtx, cancelHandlers, "ConsumeStreamWithConfig", owner, cfg, handler,
	)
	if err != nil {
		cancelHandlers()
	}
	return h, err
}

// clientOwnedHandlerContext is the parent of a consumer's handler contexts when the caller gave
// none, and of a Subscribe or SubscribeForRequests subscription's. It is a root this client owns,
// like the metrics poller's: the setup context must not parent handlers that outlive it, and no
// other context of the client lives as long as the consumer or subscription. The consumer's
// ownership goroutine (ownConsumer), or the subscription's watcher (watchOwnedSubscription),
// cancels it when Close begins and once the last handler has returned.
func clientOwnedHandlerContext() (context.Context, context.CancelFunc) {
	return context.WithCancel(context.Background())
}

// ConsumeInternalStreamWithConfig consumes a stream for framework-internal users
// that make no JetStreamPort configuration claim. The caller owns the exact
// returned native handle and should Drain it when it is done with it. Closed can
// report the end early once delivery was stopped without a drain or the
// connection was force-closed (nats.go jetstream/pull.go:822-837); a nil
// Client.Close is the proof that no handler invocation is still running.
// Client.Close stops and joins this consumer if the caller has not. Once Close
// has begun this method returns nats.ErrConnectionClosed.
//
// As with ConsumeStreamWithConfig, ctx is used for the setup only and is not
// retained: each handler's context descends from a context the client owns for
// this consumer, cancelled when Close begins. A write the server is not reading
// holds the setup, as there (measured at nats.go v1.55.0, ADR-112).
func (c *Client) ConsumeInternalStreamWithConfig(
	ctx context.Context,
	cfg StreamConsumerConfig,
	handler func(ctx context.Context, msg jetstream.Msg),
) (jetstream.ConsumeContext, error) {
	if ctx == nil {
		return nil, errs.WrapInvalid(errors.New("nil context"),
			"Client", "ConsumeInternalStreamWithConfig", "missing operation context")
	}
	if err := ctx.Err(); err != nil {
		return nil, errs.WrapInvalid(err,
			"Client", "ConsumeInternalStreamWithConfig", "operation context already ended")
	}
	if cfg.StreamName == "" {
		return nil, errs.WrapInvalid(errors.New("stream name is required"),
			"Client", "ConsumeInternalStreamWithConfig", "missing stream name")
	}
	if c.isClosing() {
		return nil, errs.Wrap(nats.ErrConnectionClosed, "Client", "ConsumeInternalStreamWithConfig", "client closed")
	}
	if c.Status() != StatusConnected {
		return nil, ErrNotConnected
	}

	consumerCfg, err := buildConsumerConfig(cfg, "ConsumeInternalStreamWithConfig")
	if err != nil {
		return nil, err
	}
	js, err := c.JetStream()
	if err != nil {
		return nil, err
	}
	if cfg.AutoCreate {
		if err := c.ensureStreamForConsumer(ctx, js, cfg); err != nil {
			return nil, err
		}
	}
	stream, err := c.awaitStreamVisible(ctx, js, cfg.StreamName)
	if err != nil {
		return nil, errs.WrapTransient(err, "Client", "ConsumeInternalStreamWithConfig",
			"failed to get stream "+cfg.StreamName)
	}

	identity := internalConsumerIdentity{stream: cfg.StreamName, durable: cfg.ConsumerName}
	claim, err := c.reserveInternalConsumer(identity, "ConsumeInternalStreamWithConfig")
	if err != nil {
		return nil, err
	}
	releaseClaim := func() { c.releaseInternalConsumer(identity, claim) }
	committed := false
	defer func() {
		if !committed {
			releaseClaim()
		}
	}()

	consumer, err := stream.CreateOrUpdateConsumer(ctx, consumerCfg)
	if err != nil {
		return nil, ClassifyConsumerPolicyError(err, "ConsumeInternalStreamWithConfig")
	}
	guarded := &guardedConsumer{Consumer: consumer}
	observed, err := c.observeInternalConsumer(ctx, guarded)
	if err != nil {
		return nil, err
	}
	if identity.durable != "" && observed != identity {
		return nil, errs.WrapInvalid(
			fmt.Errorf("configured identity %s:%s observed as %s:%s",
				identity.stream, identity.durable, observed.stream, observed.durable),
			"Client", "ConsumeInternalStreamWithConfig", "consumer identity changed during setup")
	}
	if err := ctx.Err(); err != nil {
		return nil, errs.WrapTransient(err, "Client", "ConsumeInternalStreamWithConfig",
			"setup context ended before starting consumer")
	}

	if c.jsMetrics != nil {
		c.jsMetrics.trackConsumer(observed.stream, observed.durable, guarded, c.logger)
	}
	forgetObservation := func() {
		if c.jsMetrics != nil {
			c.jsMetrics.forgetConsumer(observed.stream, observed.durable)
		}
	}
	// The consumer becomes client-owned work before native Consume can deliver,
	// so Close joins every handler invocation. Refused once Close
	// has begun: native Consume is never called, and the deferred release frees
	// the claim.
	d := newOwnedDelivery(c, consumerAttrs(observed.stream, observed.durable, consumerCfg.AckPolicy)...)
	handlerCtx, cancelHandlers := clientOwnedHandlerContext()
	owned, ok := c.ownConsumer(d, cancelHandlers, func(bool) {
		forgetObservation()
		releaseClaim()
	})
	if !ok {
		cancelHandlers()
		forgetObservation()
		return nil, errs.Wrap(nats.ErrConnectionClosed, "Client", "ConsumeInternalStreamWithConfig",
			"client closed while starting consumer")
	}
	// From here the ownership goroutine releases the claim.
	committed = true
	consumeCtx, err := guarded.Consume(func(msg jetstream.Msg) {
		d.run(func() string { return msg.Subject() }, func() {
			msgCtx := handlerCtx
			if tc := ExtractTraceFromJetStream(msg.Headers()); tc != nil {
				msgCtx = ContextWithTrace(handlerCtx, tc)
			}
			messageTimeout := cfg.MessageTimeout
			if messageTimeout <= 0 {
				messageTimeout = 30 * time.Second
			}
			msgCtx, cancel := messageHandlerContext(msgCtx, messageTimeout, cfg.DisableMessageTimeout)
			defer cancel()
			c.safeHandleMessage(msgCtx, msg, handler)
		})
	})
	if err != nil {
		owned.failed()
		return nil, errs.WrapTransient(err, "Client", "ConsumeInternalStreamWithConfig",
			"failed to start consuming from stream "+cfg.StreamName)
	}
	return c.commitConsumer(ctx, "ConsumeInternalStreamWithConfig", owned, consumeCtx)
}

type internalConsumerIdentity struct {
	stream  string
	durable string
}

type internalConsumerClaim struct{}

func (c *Client) reserveInternalConsumer(
	identity internalConsumerIdentity,
	operation string,
) (*internalConsumerClaim, error) {
	if identity.durable == "" {
		return nil, nil
	}
	c.internalClaimsMu.Lock()
	defer c.internalClaimsMu.Unlock()
	if c.internalClaims == nil {
		c.internalClaims = make(map[internalConsumerIdentity]*internalConsumerClaim)
	}
	if _, exists := c.internalClaims[identity]; exists {
		return nil, errs.WrapInvalid(
			fmt.Errorf("consumer %s:%s already has a local owner", identity.stream, identity.durable),
			"Client", operation, "duplicate local durable identity")
	}
	claim := &internalConsumerClaim{}
	c.internalClaims[identity] = claim
	return claim, nil
}

// startPortConsumer owns claim from entry: it releases it on every refusal, and
// once native Consume may deliver, the consumer's ownership goroutine releases
// it after the last handler invocation has returned.
func (c *Client) startPortConsumer(
	setupCtx context.Context,
	handlerCtx context.Context,
	cancelHandlers context.CancelFunc,
	operation string,
	owner PortConsumerContext,
	cfg StreamConsumerConfig,
	ackPolicy jetstream.AckPolicy,
	consumer *guardedConsumer,
	identity internalConsumerIdentity,
	claim *internalConsumerClaim,
	handler func(context.Context, jetstream.Msg),
) (jetstream.ConsumeContext, error) {
	releaseClaim := func() { c.releaseInternalConsumer(identity, claim) }
	policyKey, err := c.observePortConsumerPolicy(setupCtx, owner, cfg, consumer)
	if err != nil {
		releaseClaim()
		return nil, err
	}
	forgetPolicy := func() {
		if c.jsMetrics != nil {
			c.jsMetrics.forgetPolicy(policyKey)
		}
	}
	if err := setupCtx.Err(); err != nil {
		forgetPolicy()
		releaseClaim()
		return nil, errs.WrapTransient(err, "Client", operation,
			"setup context ended before starting consumer")
	}
	if err := handlerCtx.Err(); err != nil {
		forgetPolicy()
		releaseClaim()
		return nil, errs.WrapInvalid(err, "Client", operation,
			"handler context ended before starting consumer")
	}

	messageTimeout := cfg.MessageTimeout
	if messageTimeout <= 0 {
		messageTimeout = 30 * time.Second
	}
	// The consumer becomes client-owned work before native Consume can deliver,
	// so Close joins every handler invocation. Refused once Close
	// has begun: native Consume is never called.
	d := newOwnedDelivery(c, consumerAttrs(identity.stream, identity.durable, ackPolicy)...)
	owned, ok := c.ownConsumer(d, cancelHandlers, func(started bool) {
		if started && c.jsMetrics != nil {
			c.jsMetrics.forgetConsumer(identity.stream, identity.durable)
		}
		forgetPolicy()
		releaseClaim()
	})
	if !ok {
		forgetPolicy()
		releaseClaim()
		return nil, errs.Wrap(nats.ErrConnectionClosed, "Client", operation,
			"client closed while starting consumer")
	}
	consumeCtx, err := consumer.Consume(func(msg jetstream.Msg) {
		d.run(func() string { return msg.Subject() }, func() {
			msgCtx := handlerCtx
			if tc := ExtractTraceFromJetStream(msg.Headers()); tc != nil {
				msgCtx = ContextWithTrace(handlerCtx, tc)
			}
			msgCtx, cancel := messageHandlerContext(msgCtx, messageTimeout, cfg.DisableMessageTimeout)
			defer cancel()
			c.safeHandleMessage(msgCtx, msg, handler)
		})
	})
	if err != nil {
		owned.failed()
		return nil, errs.WrapTransient(err, "Client", operation,
			"failed to start consuming from stream "+cfg.StreamName)
	}

	// Tracked before the handle is handed over, so the ownership goroutine's
	// forget cannot run first.
	if c.jsMetrics != nil {
		c.jsMetrics.trackConsumer(identity.stream, identity.durable, consumer, c.logger)
	}
	return c.commitConsumer(setupCtx, operation, owned, consumeCtx)
}

// ConsumeStreamWithConfigContexts creates a port-backed JetStream consumer with
// separate setup and delivered-message authority. The caller owns the exact
// returned native handle and should Drain it when it is done with it. Closed can
// report the end early once delivery was stopped without a drain or the
// connection was force-closed (nats.go jetstream/pull.go:822-837); a nil
// Client.Close is the proof that no handler invocation is still running.
// Client.Close stops and joins this consumer if the caller has not. Once Close
// has begun this method returns nats.ErrConnectionClosed.
//
// setupCtx is used only for the setup and is not retained; as with
// ConsumeStreamWithConfig, a write the server is not reading holds the setup
// (measured at nats.go v1.55.0, ADR-112). handlerCtx is the parent of every
// handler's context for as long as the consumer runs; its end does not stop
// delivery, it only ends the context each later handler receives.
func (c *Client) ConsumeStreamWithConfigContexts(
	setupCtx context.Context,
	handlerCtx context.Context,
	owner PortConsumerContext,
	cfg StreamConsumerConfig,
	handler func(ctx context.Context, msg jetstream.Msg),
) (jetstream.ConsumeContext, error) {
	return c.consumePortStreamWithConfigContexts(
		setupCtx, handlerCtx, nil, "ConsumeStreamWithConfigContexts", owner, cfg, handler,
	)
}

// consumePortStreamWithConfigContexts runs a port consumer's setup under setupCtx and its handlers
// under handlerCtx. cancelHandlers is nil when the caller owns handlerCtx, and is handed to the
// consumer's ownership goroutine when the client owns it.
func (c *Client) consumePortStreamWithConfigContexts(
	setupCtx context.Context,
	handlerCtx context.Context,
	cancelHandlers context.CancelFunc,
	operation string,
	owner PortConsumerContext,
	cfg StreamConsumerConfig,
	handler func(ctx context.Context, msg jetstream.Msg),
) (jetstream.ConsumeContext, error) {
	if setupCtx == nil || handlerCtx == nil {
		return nil, errs.WrapInvalid(errors.New("nil context"),
			"Client", operation, "missing operation context")
	}
	if err := setupCtx.Err(); err != nil {
		return nil, errs.WrapInvalid(err, "Client", operation, "setup context already ended")
	}
	if err := handlerCtx.Err(); err != nil {
		return nil, errs.WrapInvalid(err, "Client", operation, "handler context already ended")
	}
	owner.Component = strings.TrimSpace(owner.Component)
	owner.Port = strings.TrimSpace(owner.Port)
	if err := validatePortConsumerContext(owner, operation); err != nil {
		return nil, err
	}
	if cfg.StreamName == "" {
		return nil, errs.WrapInvalid(errors.New("stream name is required"),
			"Client", operation, "missing stream name")
	}
	if c.isClosing() {
		return nil, errs.Wrap(nats.ErrConnectionClosed, "Client", operation, "client closed")
	}
	if c.Status() != StatusConnected {
		return nil, ErrNotConnected
	}

	consumerCfg, err := buildConsumerConfig(cfg, operation)
	if err != nil {
		return nil, err
	}
	js, err := c.JetStream()
	if err != nil {
		return nil, err
	}
	if cfg.AutoCreate {
		if err := c.ensureStreamForConsumer(setupCtx, js, cfg); err != nil {
			return nil, err
		}
	}
	stream, err := c.awaitStreamVisible(setupCtx, js, cfg.StreamName)
	if err != nil {
		return nil, errs.WrapTransient(err, "Client", operation,
			"failed to get stream "+cfg.StreamName)
	}

	identity := internalConsumerIdentity{stream: cfg.StreamName, durable: cfg.ConsumerName}
	claim, err := c.reserveInternalConsumer(identity, operation)
	if err != nil {
		return nil, err
	}
	consumer, err := stream.CreateOrUpdateConsumer(setupCtx, consumerCfg)
	if err != nil {
		c.releaseInternalConsumer(identity, claim)
		return nil, ClassifyConsumerPolicyError(err, operation)
	}
	// startPortConsumer owns the claim from here.
	return c.startPortConsumer(
		setupCtx, handlerCtx, cancelHandlers, operation, owner, cfg, consumerCfg.AckPolicy,
		&guardedConsumer{Consumer: consumer}, identity, claim, handler,
	)
}

func (c *Client) releaseInternalConsumer(identity internalConsumerIdentity, claim *internalConsumerClaim) {
	if claim == nil {
		return
	}
	c.internalClaimsMu.Lock()
	if c.internalClaims[identity] == claim {
		delete(c.internalClaims, identity)
	}
	c.internalClaimsMu.Unlock()
}

func messageHandlerContext(parent context.Context, timeout time.Duration, disabled bool) (context.Context, context.CancelFunc) {
	if disabled {
		return parent, func() {}
	}
	return context.WithTimeout(parent, timeout)
}

// safeHandleMessage runs handler and recovers a panic in it (only a root process lets a panic end
// it). A recovered panic is logged at error level with the message's subject, counted on the
// JetStream error metric as operation handler_panic, and the message is Nak'd so the server
// redelivers it; a Nak that fails is logged with the panic, never discarded. A handler that returns
// without settling its message is left as it is: the message is redelivered when its AckWait
// expires, by the server, not by this call.
func (c *Client) safeHandleMessage(ctx context.Context, msg jetstream.Msg, handler func(context.Context, jetstream.Msg)) {
	defer func() {
		if r := recover(); r != nil {
			c.jsMetrics.recordError("handler_panic")
			if err := msg.Nak(); err != nil {
				c.logger.Error("panic in message handler; Nak failed",
					slog.Any("panic", r), slog.String("subject", msg.Subject()), slog.Any("nak_error", err))
				return
			}
			c.logger.Error("panic in message handler; message Nak'd for redelivery",
				slog.Any("panic", r), slog.String("subject", msg.Subject()))
		}
	}()

	handler(ctx, msg)
}

// buildConsumerConfig converts StreamConsumerConfig to jetstream.ConsumerConfig.
// A delivery or ack policy name it does not know is refused as invalid input,
// never replaced by a default: a misspelled "new" would otherwise replay the
// whole stream.
func buildConsumerConfig(cfg StreamConsumerConfig, operation string) (jetstream.ConsumerConfig, error) {
	consumerCfg := jetstream.ConsumerConfig{}

	// Set durable name if provided
	if cfg.ConsumerName != "" {
		consumerCfg.Durable = cfg.ConsumerName
	}

	// Set filter subject
	if cfg.FilterSubject != "" {
		consumerCfg.FilterSubject = cfg.FilterSubject
	}

	// Set deliver policy
	switch cfg.DeliverPolicy {
	case "last":
		consumerCfg.DeliverPolicy = jetstream.DeliverLastPolicy
	case "last_per_subject":
		consumerCfg.DeliverPolicy = jetstream.DeliverLastPerSubjectPolicy
	case "new":
		consumerCfg.DeliverPolicy = jetstream.DeliverNewPolicy
	case "", "all":
		consumerCfg.DeliverPolicy = jetstream.DeliverAllPolicy
	default:
		return jetstream.ConsumerConfig{}, errs.WrapInvalid(
			fmt.Errorf("unsupported DeliverPolicy %q: want all, last, last_per_subject or new", cfg.DeliverPolicy),
			"Client", operation, "consumer delivery policy")
	}

	// Set ack policy
	switch cfg.AckPolicy {
	case "none":
		consumerCfg.AckPolicy = jetstream.AckNonePolicy
	case "all":
		consumerCfg.AckPolicy = jetstream.AckAllPolicy
	case "", "explicit":
		consumerCfg.AckPolicy = jetstream.AckExplicitPolicy
	default:
		return jetstream.ConsumerConfig{}, errs.WrapInvalid(
			fmt.Errorf("unsupported AckPolicy %q: want explicit, none or all", cfg.AckPolicy),
			"Client", operation, "consumer ack policy")
	}

	// Set max deliver
	if cfg.MaxDeliver > 0 {
		consumerCfg.MaxDeliver = cfg.MaxDeliver
	}

	// Set ack wait
	if cfg.AckWait > 0 {
		consumerCfg.AckWait = cfg.AckWait
	} else {
		consumerCfg.AckWait = 30 * time.Second // Default
	}

	// Set max ack pending for backpressure. Use != 0 (not > 0) so a -1 reaches
	// NATS as "unlimited" rather than being dropped to the server default;
	// 0 stays unset so NATS owns the inherited/default/capped result.
	if cfg.MaxAckPending != 0 {
		consumerCfg.MaxAckPending = cfg.MaxAckPending
	}

	// Set graduated backoff for retries
	if len(cfg.BackOff) > 0 {
		consumerCfg.BackOff = cfg.BackOff
	}

	return consumerCfg, nil
}

// autoCreatePolicies converts the storage and retention names of an auto-create
// configuration, and refuses a name it does not know.
func autoCreatePolicies(cfg *StreamAutoCreateConfig) (jetstream.StorageType, jetstream.RetentionPolicy, error) {
	var storage jetstream.StorageType
	switch cfg.Storage {
	case "", "file":
		storage = jetstream.FileStorage
	case "memory":
		storage = jetstream.MemoryStorage
	default:
		return 0, 0, errs.WrapInvalid(
			fmt.Errorf("unsupported Storage %q: want file or memory", cfg.Storage),
			"Client", "ensureStreamForConsumer", "auto-create storage")
	}

	var retention jetstream.RetentionPolicy
	switch cfg.Retention {
	case "", "limits":
		retention = jetstream.LimitsPolicy
	case "interest":
		retention = jetstream.InterestPolicy
	case "workqueue":
		retention = jetstream.WorkQueuePolicy
	default:
		return 0, 0, errs.WrapInvalid(
			fmt.Errorf("unsupported Retention %q: want limits, interest or workqueue", cfg.Retention),
			"Client", "ensureStreamForConsumer", "auto-create retention")
	}
	return storage, retention, nil
}

// ensureStreamForConsumer auto-creates a stream if it doesn't exist.
func (c *Client) ensureStreamForConsumer(ctx context.Context, js jetstream.JetStream, cfg StreamConsumerConfig) error {
	autoConfig := cfg.AutoCreateConfig
	if autoConfig == nil {
		autoConfig = DefaultStreamConfig()
	}
	// Before the lookup, so a wrong name is refused now rather than on the day the
	// stream is missing.
	storage, retention, err := autoCreatePolicies(autoConfig)
	if err != nil {
		return err
	}

	// Check if stream exists
	_, err = js.Stream(ctx, cfg.StreamName)
	if err == nil {
		return nil // Stream exists
	}

	if !errors.Is(err, jetstream.ErrStreamNotFound) {
		return errs.WrapTransient(err, "Client", "ensureStreamForConsumer",
			"failed to check stream "+cfg.StreamName)
	}

	// Stream doesn't exist, create it.
	// Determine subjects
	subjects := autoConfig.Subjects
	if len(subjects) == 0 && cfg.FilterSubject != "" {
		// Derive subjects from filter subject
		subjects = []string{deriveStreamSubject(cfg.FilterSubject)}
	}
	if len(subjects) == 0 {
		return errs.WrapInvalid(
			fmt.Errorf("cannot auto-create stream without subjects"),
			"Client", "ensureStreamForConsumer", "no subjects for stream "+cfg.StreamName)
	}

	// Build stream config
	streamCfg := jetstream.StreamConfig{
		Name:      cfg.StreamName,
		Subjects:  subjects,
		Storage:   storage,
		Retention: retention,
		Discard:   autoConfig.Discard,
		MaxAge:    autoConfig.MaxAge,
	}

	// Set optional limits
	if autoConfig.MaxBytes > 0 {
		streamCfg.MaxBytes = autoConfig.MaxBytes
	}
	if autoConfig.MaxMsgs > 0 {
		streamCfg.MaxMsgs = autoConfig.MaxMsgs
	}
	if autoConfig.Replicas > 0 {
		streamCfg.Replicas = autoConfig.Replicas
	}
	if autoConfig.Duplicates > 0 {
		dup := autoConfig.Duplicates
		// Server rejects an explicit window > MaxAge; clamp to keep auto-create
		// from failing on a misconfigured window (mirrors config.createStream).
		if streamCfg.MaxAge > 0 && dup > streamCfg.MaxAge {
			c.logger.Warn("duplicates window exceeds max_age; clamping to max_age",
				"stream", cfg.StreamName, "duplicates", dup, "max_age", streamCfg.MaxAge)
			dup = streamCfg.MaxAge
		}
		streamCfg.Duplicates = dup
	}

	// THE SAME TWO GUARDS AS EVERY OTHER PROVISIONING SEAM. This is a third one:
	// consumer auto-create is stream CREATION, whatever it is called, and it was
	// the last unguarded route to an unbounded ordinary stream.
	//
	// The bounds guard matters most on the path that reaches here. When a caller
	// supplies an AutoCreateConfig, DefaultStreamConfig is skipped entirely, so a
	// config naming only Subjects and Storage produced MaxAge 0 and MaxBytes 0 —
	// unlimited on both. The framework's own HEALTH, METRICS and FLOWS streams are
	// memory-backed, so a NATS restart destroys them, and the next reconnect used
	// to recreate them through here with no bounds at all — silently replacing the
	// 5m/10MB the framework declares for them. The contract's own observability
	// streams were its counterexample.
	if err := CheckOrdinaryStreamName(streamCfg.Name, "natsclient consumer auto-create"); err != nil {
		return errs.WrapFatal(err, "Client", "ensureStreamForConsumer",
			"validate stream name "+streamCfg.Name)
	}
	if err := CheckStreamBounds(streamCfg, "natsclient consumer auto-create (StreamConsumerConfig.AutoCreate)"); err != nil {
		return errs.WrapFatal(err, "Client", "ensureStreamForConsumer",
			"validate stream bounds for "+streamCfg.Name)
	}

	// Create the stream
	_, err = js.CreateStream(ctx, streamCfg)
	if err != nil {
		return errs.WrapTransient(err, "Client", "ensureStreamForConsumer",
			"failed to auto-create stream "+cfg.StreamName)
	}

	c.logger.Info("Auto-created stream", slog.String("stream", cfg.StreamName), slog.Any("subjects", subjects))
	return nil
}

// deriveStreamSubject converts a filter subject to a stream subject pattern.
// For example: "events.graph.entity.*" becomes "events.graph.entity.>"
func deriveStreamSubject(filterSubject string) string {
	// If already has >, use as-is
	if strings.HasSuffix(filterSubject, ">") {
		return filterSubject
	}

	// Replace trailing * with > for broader stream coverage
	if strings.HasSuffix(filterSubject, "*") {
		return filterSubject[:len(filterSubject)-1] + ">"
	}

	// For exact subjects, add > wildcard
	return filterSubject + ".>"
}

// PublishToStreamWithAck publishes a message to a JetStream subject with acknowledgment.
// Trace context is auto-generated if not present, and propagated via NATS message headers.
// A failure of the publish itself is counted as publish_to_stream and classified transient;
// ErrNotConnected and a JetStream error come back unchanged.
func (c *Client) PublishToStreamWithAck(
	ctx context.Context,
	subject string,
	data []byte,
) (*jetstream.PubAck, error) {
	if ctx == nil {
		return nil, nilContextError("PublishToStreamWithAck")
	}
	js, err := c.streamJetStream()
	if err != nil {
		return nil, err
	}
	ack, err := js.PublishMsg(ctx, streamMsg(ctx, subject, data, ""))
	if err != nil {
		c.jsMetrics.recordError("publish_to_stream")
		return nil, errs.WrapTransient(err, "Client", "PublishToStreamWithAck",
			"failed to publish to subject "+subject)
	}
	return ack, nil
}

// lastMatchStart returns the sequence of the last entry of stream that matches subject, as the place
// where a consumer that starts at that entry starts. No entry is delivered, and none is asked for.
// When nothing matches, the result is not past the stream's first sequence.
//
// The consumer keeps the server's own inactivity threshold: one that is set is refused on a stream
// that allows only a shorter one.
func lastMatchStart(ctx context.Context, js jetstream.JetStream, stream, subject string) (uint64, error) {
	consumer, err := js.CreateConsumer(ctx, stream, jetstream.ConsumerConfig{
		FilterSubject: subject,
		DeliverPolicy: jetstream.DeliverLastPolicy,
		AckPolicy:     jetstream.AckNonePolicy,
		HeadersOnly:   true,
		MemoryStorage: true,
		Replicas:      1,
	})
	if err != nil {
		return 0, err
	}
	info := consumer.CachedInfo()
	// Without waiting for an answer, which a user who may not delete consumers never gets. The server
	// removes a consumer that is left behind once it has been inactive for its threshold.
	_ = js.Conn().Publish(jetstream.DefaultAPIPrefix+"CONSUMER.DELETE."+stream+"."+info.Name, nil)
	return info.Delivered.Stream + 1, nil // the last sequence it counts as delivered is the one before
}
