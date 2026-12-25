package rule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// defaultAckWait is the acknowledgement wait of a jetstream input whose port
// declares none, and defaultMaxAckPending the server's own limit on a
// consumer's unacknowledged messages when the port declares none
// (JsDefaultMaxAckPending, nats-server v2.15.3 server/consumer.go:609; read,
// not probed).
const (
	defaultAckWait       = 30 * time.Second
	defaultMaxAckPending = 1000
)

// transientRetryDelay is how long a message every rule failed transiently,
// before any action, waits before it is delivered again.
const transientRetryDelay = 5 * time.Second

// consumerName is the durable consumer a pack reads a jetstream input
// through: replicas of one pack share it and split its messages, and two
// packs on one subject each read every message. Construction refuses a port
// name holding '-' (checkConsumerName), so no two packs' names are equal.
func consumerName(packID, port string) string {
	return "rule-" + packID + "-" + port
}

// deliveryTiming returns a jetstream input's acknowledgement wait and the
// interval at which a delivery tells the server it is still in progress: the
// port's ack_wait and heartbeat_interval, else 30 s and a quarter of the wait
// in effect.
func deliveryTiming(declared component.ConsumerConfig) (ackWait, heartbeat time.Duration) {
	ackWait = declared.AckWait
	if ackWait == 0 {
		ackWait = defaultAckWait
	}
	heartbeat = declared.HeartbeatInterval
	if heartbeat == 0 {
		heartbeat = ackWait / 4
	}
	return ackWait, heartbeat
}

// liveDeliveryLimit is how many deliveries a jetstream input holds at once:
// the max_live_deliveries setting when given, else twice the input's
// effective max_ack_pending, which is the server's 1000 when the port gives
// none. Twice, because a helper frees its place only once it has finished,
// after its Ack, which does not wait for the server: the server can count a
// message settled and send the next before the helper is gone.
func liveDeliveryLimit(setting *int, maxAckPending int) int {
	if setting != nil {
		return *setting
	}
	if maxAckPending <= 0 {
		maxAckPending = defaultMaxAckPending
	}
	return 2 * maxAckPending
}

// bindInputs starts reading every message input under the run state: a
// nats input through a core subscription, a jetstream input through the
// pack's durable consumer on it, its handlers' parent runCtx. The entity
// input is the follower's (follow). ctx bounds the setup only. Each handle
// is recorded in run as it is acquired, so a failed Start's cleanup stops
// and joins what was bound.
func (p *Processor) bindInputs(ctx, runCtx context.Context, run *runState) error {
	for _, port := range p.inputs {
		if port.Name == p.entityPort {
			continue
		}
		facts, err := port.Facts()
		if err != nil {
			return errs.WrapInvalid(err, processorName, "Start", "input port "+port.Name)
		}
		// Construction refused an input with other than one subject.
		subjects := facts.NATSSubjects()
		if facts.Kind() == component.PortKindNATS {
			input := &subjectInput{p: p, run: run, port: port.Name}
			subscription, err := p.client.Subscribe(ctx, subjects[0], func(_ context.Context, msg *nats.Msg) {
				input.accept(runCtx, msg)
			})
			if err != nil {
				return errs.WrapTransient(err, processorName, "Start",
					fmt.Sprintf("subscribe input %s to %s", port.Name, subjects[0]))
			}
			run.addSubscription(subscription)
			continue
		}
		if err := p.bindJetStream(ctx, runCtx, run, port, subjects[0]); err != nil {
			return err
		}
	}
	if p.entityPort != "" {
		return p.bindDeadlines(ctx, runCtx, run)
	}
	return nil
}

// bindDeadlines starts the deadline input of a pack with an entity input,
// whether or not it has a deadline rule yet, so a rule given one by an apply
// has its firings read: it ensures the deadline stream, refuses a live one
// that cannot keep the deadline contract (checkDeadlineStream), and consumes
// the pack's due subjects through its durable consumer, with explicit
// acknowledgement, every stored firing delivered, the default timing and no
// delivery limit, through the same heartbeat delivery as a jetstream input.
func (p *Processor) bindDeadlines(ctx, runCtx context.Context, run *runState) error {
	refuse := func(err error, action string) error {
		return errs.Wrap(err, processorName, "Start", "deadline input: "+action)
	}
	stream, err := p.client.EnsureStream(ctx, deadlineStreamConfig())
	if err != nil {
		return refuse(err, "ensure stream "+deadlineStream)
	}
	info, err := stream.Info(ctx)
	if err != nil {
		return refuse(errs.WrapTransient(err, processorName, "Start", "stream info"), "read stream "+deadlineStream)
	}
	if err := checkDeadlineStream(info.Config); err != nil {
		return err
	}
	ackWait, heartbeat := deliveryTiming(component.ConsumerConfig{})
	cfg := natsclient.StreamConsumerConfig{
		StreamName:            deadlineStream,
		ConsumerName:          consumerName(p.packID, deadlineInput),
		FilterSubject:         deadlineSubjectRoot + "." + p.packID + ".due.>",
		DeliverPolicy:         "all",
		AckPolicy:             "explicit",
		AckWait:               ackWait,
		DisableMessageTimeout: true,
	}
	retry, err := natsclient.DelayedDeliveryRetry(transientRetryDelay)
	if err != nil {
		return refuse(err, "retry policy")
	}
	input := &streamInput{
		p: p, run: run, port: deadlineInput, consumer: cfg, heartbeat: heartbeat, retry: retry,
		slots: make(chan struct{}, liveDeliveryLimit(nil, 0)),
	}
	input.process = input.deadlineWork
	handle, err := p.client.ConsumeStreamWithConfigContexts(ctx, runCtx,
		natsclient.PortConsumerContext{Component: processorName, Port: deadlineInput}, cfg, input.accept)
	if err != nil {
		return refuse(err, "consume stream "+deadlineStream)
	}
	run.addConsumer(input, handle)
	return nil
}

// bindJetStream waits for a jetstream input's stream and consumes it through
// the pack's durable consumer, with the port's consumer settings: explicit
// acknowledgement unless the port says otherwise (construction refused none
// and all), and new messages only unless the port gives a deliver policy, so
// a first boot replays no history.
func (p *Processor) bindJetStream(ctx, runCtx context.Context, run *runState, port component.Port, subject string) error {
	refuse := func(err error, action string) error {
		return errs.Wrap(err, processorName, "Start", fmt.Sprintf("input %s: %s", port.Name, action))
	}
	declared, err := component.GetConsumerConfig(port)
	if err != nil {
		return refuse(errs.WrapInvalid(err, processorName, "Start", "consumer config"), "consumer config")
	}
	facts, err := port.Facts()
	if err != nil {
		return refuse(errs.WrapInvalid(err, processorName, "Start", "port facts"), "port facts")
	}
	stream, _ := facts.Stream()
	ackWait, heartbeat := deliveryTiming(declared)
	cfg := natsclient.StreamConsumerConfig{
		StreamName:    stream.Name(),
		ConsumerName:  consumerName(p.packID, port.Name),
		FilterSubject: subject,
		DeliverPolicy: declared.DeliverPolicy,
		AckPolicy:     declared.AckPolicy,
		MaxDeliver:    declared.MaxDeliver,
		AckWait:       ackWait,
		MaxAckPending: declared.MaxAckPending,
		AutoCreate:    false,
		// A delivery's lifetime is its heartbeat's and Stop's, never a
		// callback deadline: the callback hands the delivery to a helper and
		// returns.
		DisableMessageTimeout: true,
	}
	retry, err := natsclient.DelayedDeliveryRetry(transientRetryDelay)
	if err != nil {
		return refuse(err, "retry policy")
	}
	// The pair is checked once here, by natsclient's own rules, so a pair
	// those rules refuse fails Start; each delivery builds its own policy.
	checkOnly := func(context.Context, []byte) (natsclient.DeliveryDecision, error) {
		return natsclient.DeliveryDecisionInvalid, errors.New("the start-time timing check runs no work")
	}
	if _, err := natsclient.ValidateHeartbeatDeliveryPolicy(ctx, cfg, heartbeat, retry, checkOnly); err != nil {
		return refuse(errs.WrapInvalid(err, processorName, "Start", "delivery timing"),
			fmt.Sprintf("ack_wait %s and heartbeat_interval %s", ackWait, heartbeat))
	}
	if err := waitForStream(ctx, p.client, cfg.StreamName); err != nil {
		return refuse(err, "stream "+cfg.StreamName)
	}
	input := &streamInput{
		p: p, run: run, port: port.Name, consumer: cfg, heartbeat: heartbeat, retry: retry,
		slots: make(chan struct{}, liveDeliveryLimit(p.maxLiveDeliveries, declared.MaxAckPending)),
	}
	input.process = input.work
	handle, err := p.client.ConsumeStreamWithConfigContexts(ctx, runCtx,
		natsclient.PortConsumerContext{Component: processorName, Port: port.Name}, cfg, input.accept)
	if err != nil {
		return refuse(err, "consume stream "+cfg.StreamName)
	}
	run.addConsumer(input, handle)
	return nil
}

// waitForStream waits for a stream to exist, retrying with a backoff until
// ctx ends or 30 lookups have failed: a stream another component creates at
// boot may not exist yet when the processor starts.
func waitForStream(ctx context.Context, client *natsclient.Client, streamName string) error {
	js, err := client.JetStream()
	if err != nil {
		return errs.WrapTransient(err, processorName, "waitForStream", "get JetStream context")
	}
	const maxRetries = 30
	retryInterval := 100 * time.Millisecond
	for i := range maxRetries {
		if _, err := js.Stream(ctx, streamName); err == nil {
			return nil
		}
		if i == maxRetries-1 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(retryInterval):
			retryInterval = min(retryInterval*2, 2*time.Second)
		}
	}
	return errs.WrapTransient(errs.ErrStorageUnavailable, processorName, "waitForStream",
		fmt.Sprintf("stream %s not available after %d lookups", streamName, maxRetries))
}

// streamInput is one jetstream input as its consumer callback needs it:
// what bindJetStream worked out for the port, and the places its live
// delivery helpers hold.
type streamInput struct {
	p         *Processor
	run       *runState
	port      string
	consumer  natsclient.StreamConsumerConfig
	heartbeat time.Duration
	retry     natsclient.DeliveryRetryPolicy
	// slots holds one entry per live delivery helper; its capacity is the
	// input's limit.
	slots chan struct{}
	// process is a delivery's work: the message rules' (work) for a
	// jetstream input port, a firing's (deadlineWork) for the deadline input.
	process func(ctx context.Context, msg jetstream.Msg, data []byte) (natsclient.DeliveryDecision, error)
}

// accept is the consumer callback. It reserves a place for the delivery and
// starts its helper on its own goroutine under ctx, the handler context
// descending from the run context, and returns, so the next delivery is
// accepted, with its own heartbeat, while earlier ones wait for their lane.
//
// A delivery that finds the processor's input stopped, or every place taken,
// is left unsettled with no helper and no action, for the server to deliver
// again, and declared as interrupted work; at the limit that also stops the
// processor's input.
func (in *streamInput) accept(ctx context.Context, msg jetstream.Msg) {
	if reason := in.run.haltReason(); reason != "" {
		in.refuse(msg, errIntakeStopped)
		return
	}
	select {
	case in.slots <- struct{}{}:
	default:
		in.refuse(msg, fmt.Errorf(
			"the delivery arrived with %d deliveries live, the input's max_live_deliveries", cap(in.slots)))
		return
	}
	in.run.helpers.Add(1)
	go func() {
		defer in.run.helpers.Done()
		defer func() { <-in.slots }()
		in.deliver(ctx, msg)
	}()
}

// refuse leaves a delivery the callback admits no helper for unsettled and
// declares it interrupted. The declaration waits for the consumers to end,
// which can wait for this callback to return, so it runs on its own
// goroutine, joined with the helpers.
func (in *streamInput) refuse(msg jetstream.Msg, cause error) {
	in.run.helpers.Add(1)
	go func() {
		defer in.run.helpers.Done()
		in.p.interrupt(in.run, in.port, msg, cause)
	}()
}

// deliver is one delivery's helper: natsclient's heartbeat delivery, which
// tells the server the message is in progress from now until the work
// returns, then settles it once by the work's decision. The work reads the
// message, waits for its key's lane and evaluates the rules there.
func (in *streamInput) deliver(ctx context.Context, msg jetstream.Msg) {
	policy, err := natsclient.ValidateHeartbeatDeliveryPolicy(ctx, in.consumer, in.heartbeat, in.retry,
		func(workCtx context.Context, data []byte) (natsclient.DeliveryDecision, error) {
			return in.process(workCtx, msg, data)
		})
	if err != nil {
		// Start checked a jetstream port's configuration by these rules, and
		// the deadline input's is fixed, explicit with the default timing,
		// which they accept. So only an ended context refuses the policy;
		// nothing has run.
		in.p.interrupt(in.run, in.port, msg, err)
		return
	}
	result := natsclient.ConsumeDeliveryWithHeartbeat(ctx, msg, policy)
	switch {
	case result.OwnerStopRequired():
		in.p.interrupt(in.run, in.port, msg, result.Err())
	case result.SettlementMethodFailed():
		// No second call: whether the server received the first is unknown,
		// and it delivers the message again if it did not.
		slog.Default().Error("rule processor: settling a message failed; it is not settled again here, and the server may deliver it again",
			append(deliveryAttrs(in.p.packID, in.port, msg), slog.String("reason", reasonSettle), slog.Any("error", result.Err()))...)
		in.p.metrics.failures.WithLabelValues(in.p.packID, reasonSettle).Inc()
		in.p.lifecycle.CountError()
	}
}

// work is a delivery's work, run by the heartbeat helper: it counts the
// message as the component's input, reads it, evaluates every message rule
// on the key's lane and returns the settlement the outcomes call for, having
// declared any failure. A message that does not decode is terminated. A
// message the lane gave no outcome for, because the processor stopped
// taking input or the delivery's context ended before it started, or the
// lane's work panicked outside a rule, is left unsettled (quarantined),
// which the helper reports as an owner stop.
func (in *streamInput) work(ctx context.Context, msg jetstream.Msg, data []byte) (natsclient.DeliveryDecision, error) {
	p := in.p
	p.lifecycle.CountInput(len(data))
	read, err := p.readMessage(data)
	if err != nil {
		v := verdict{decision: natsclient.DeliveryDecisionTerminate, reason: reasonDecode, cause: err}
		p.recordFailure(in.port, v, "", "", failureOutcome(v, false))
		return v.decision, v.cause
	}
	p.countMessage(in.port, read)
	result := in.run.evaluate(ctx, read)
	if result.lost != nil {
		return natsclient.DeliveryDecisionQuarantine, result.lost
	}
	meta, err := msg.Metadata()
	if err != nil {
		return natsclient.DeliveryDecisionQuarantine, err
	}
	v := decide(result.outcomes, lastDelivery(meta.NumDelivered, in.consumer.MaxDeliver))
	if v.decision != natsclient.DeliveryDecisionAck {
		p.recordFailure(in.port, v, read.key, read.msg.ID(), failureOutcome(v, false))
	}
	return v.decision, v.cause
}

// deliveryAttrs are the log attributes naming a delivery: the pack, the
// port, and the stream sequence and delivery count when its metadata reads.
func deliveryAttrs(packID, port string, msg jetstream.Msg) []any {
	attrs := []any{slog.String("pack_id", packID), slog.String("port", port)}
	if meta, err := msg.Metadata(); err == nil && meta != nil {
		attrs = append(attrs, slog.Uint64("stream_sequence", meta.Sequence.Stream),
			slog.Uint64("num_delivered", meta.NumDelivered))
	}
	return attrs
}

// subjectInput is one nats input as its subscription callback needs it.
type subjectInput struct {
	p    *Processor
	run  *runState
	port string
	// dropLogged is set once a message dropped because the processor
	// stopped taking input has been logged: later drops are counted only, so
	// a busy subject does not flood the log until the restart.
	dropLogged atomic.Bool
}

// accept is the subscription callback. It counts the message as the
// component's input, reads it and hands its evaluation to the key's lane
// under runCtx, waiting while the lane's queue is full, and returns. Core
// NATS delivers at most once and has no settlement: a failure is declared
// and the message is not handled again.
func (in *subjectInput) accept(runCtx context.Context, msg *nats.Msg) {
	p := in.p
	if in.run.haltReason() != "" {
		in.drop(msg.Subject)
		return
	}
	p.lifecycle.CountInput(len(msg.Data))
	read, err := p.readMessage(msg.Data)
	if err != nil {
		v := verdict{decision: natsclient.DeliveryDecisionTerminate, reason: reasonDecode, cause: err}
		p.recordFailure(in.port, v, "", "", failureOutcome(v, true))
		return
	}
	p.countMessage(in.port, read)
	job := func(laneCtx context.Context) {
		result := in.run.runJob(laneCtx, read)
		switch {
		case errors.Is(result.lost, errIntakeStopped):
			in.drop(msg.Subject)
			return
		case result.lost != nil:
			p.interruptCore(in.run, in.port, msg.Subject, result.lost)
			return
		}
		if v := decide(result.outcomes, false); v.decision != natsclient.DeliveryDecisionAck {
			p.recordFailure(in.port, v, read.key, read.msg.ID(), failureOutcome(v, true))
		}
	}
	if err := in.run.pool.SubmitBlocking(runCtx, laneKey(read), job); err != nil {
		p.interruptCore(in.run, in.port, msg.Subject, fmt.Errorf("the message did not reach its lane: %w", err))
	}
}

// drop declares a core message dropped because the processor stopped taking
// input: each is counted interrupted, with one shell error, and the first on
// this input is logged at Error, saying the later ones are counted only.
func (in *subjectInput) drop(subject string) {
	p := in.p
	if in.dropLogged.CompareAndSwap(false, true) {
		slog.Default().Error("rule processor: core NATS message dropped, as the processor has stopped taking input; "+
			"later drops on this input are counted, not logged, until the processor is restarted",
			slog.String("pack_id", p.packID), slog.String("port", in.port), slog.String("subject", subject),
			slog.String("reason", reasonInterrupted), slog.String("health", in.run.haltReason()))
	}
	p.metrics.failures.WithLabelValues(p.packID, reasonInterrupted).Inc()
	p.lifecycle.CountError()
}
