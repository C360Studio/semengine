package rule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/nats-io/nats.go/jetstream"
	cronlib "github.com/robfig/cron/v3"

	"github.com/c360studio/semengine/internal/dispatch"
	"github.com/c360studio/semengine/natsclient"
)

// The keyed pool's shape: messages of one key are evaluated one at a time,
// in the order they are submitted, on one of ruleLanes lanes, each queueing
// laneQueueDepth messages before a submit waits. A jetstream delivery is
// submitted by its own helper goroutine, so that order is not the order the
// deliveries arrived or were published in.
const (
	ruleLanes      = 8
	laneQueueDepth = 64
)

// laneJob is one message's or entity entry's evaluation, run on its key's
// lane. laneCtx is the lane's, the run context; a jetstream delivery's job
// evaluates under its own delivery context instead, which the job was made
// with. A message keyed by an entity and that entity's entries share a lane.
type laneJob func(laneCtx context.Context)

// laneResult is what a message's lane gave: each rule's outcome, or why it
// gave none.
type laneResult struct {
	outcomes []ruleOutcome
	// lost says why no rule was evaluated, or why the evaluation ended
	// outside any rule; nil when outcomes is the evaluation's.
	lost error
}

// runState is what Start started for the message path, kept until a Stop
// has joined all of it: the run context's cancel, the executor and record
// store the lanes evaluate with, the rule-event sender (nil with no
// rule_events port), the keyed pool, the entity input (nil with none), every
// input's handle and the live delivery helpers.
type runState struct {
	p        *Processor
	cancel   context.CancelFunc
	executor *actionExecutor
	states   *StateTracker
	events   *ruleEvents
	pool     *dispatch.KeyedPool[laneJob]
	entity   *entityInput

	// helpers counts the live delivery helpers. Stop waits for them only
	// once no consumer callback runs, so none is added after the wait
	// begins; helpersDone closes when the wait returns.
	helpers     sync.WaitGroup
	waitHelpers sync.Once
	helpersDone chan struct{}

	// inputStopped closes once the processor stops taking input, by an
	// interruption or by Stop; no entity retry waits past it.
	inputStopped chan struct{}
	stopInput    sync.Once

	// mu guards the fields below.
	mu            sync.Mutex
	inputs        []*streamInput
	consumers     []jetstream.ConsumeContext
	subscriptions []*natsclient.Subscription
	// halt says why the processor stopped taking input; empty until it
	// does. Health reports it until the processor is restarted.
	halt string
	// drainIssued is set once Stop has asked every consumer to drain.
	drainIssued bool
	// stopFollower ends the entity follower's context, and followerDone
	// closes once its Run has returned; both are nil until the follower
	// runs, and again once Stop has joined it.
	stopFollower context.CancelFunc
	followerDone chan struct{}
	// stopFolding ends the coalescer's context, and foldingDone closes once
	// its Run has returned; both are nil with no debounce window, until it
	// runs, and again once Stop has joined it.
	stopFolding context.CancelFunc
	foldingDone chan struct{}
	// sweeper re-arms the pending deadlines of rules that become live;
	// stopSweep ends its context and sweepDone closes once its Run has
	// returned. All three are nil with no entity input and until Start
	// starts the rules.
	sweeper   *deadlineSweeper
	stopSweep context.CancelFunc
	sweepDone chan struct{}
	// stopRetrying ends the entity retrier's context, and retryingDone
	// closes once its Run has returned; both are nil until it runs, and
	// again once Stop has joined it.
	stopRetrying context.CancelFunc
	retryingDone chan struct{}
	// timer is the cron timer, nil until the live set first has an enabled
	// cron rule once the rules have started; timerDone closes once every
	// tick callback it started has returned, nil until Stop first stops it.
	timer     *cronlib.Cron
	timerDone <-chan struct{}
	// admit is each timer entry's callback, set once Start starts the rules
	// (startCron); nil before. cron is the timer's entry for each enabled
	// cron rule of the live set, by rule ID. busy is each rule ID's
	// in-flight flag, shared by every entry the ID has had, so the overlap
	// skip holds across an edit or a removal and re-add; it keeps one flag
	// per ID ever scheduled.
	admit func(*cronEntry)
	cron  map[string]*cronEntry
	busy  map[string]*atomic.Bool
}

// newRunState builds the keyed pool on runCtx, whose cancel it keeps.
func newRunState(runCtx context.Context, cancel context.CancelFunc, p *Processor, executor *actionExecutor,
	states *StateTracker, events *ruleEvents, entity *entityInput,
) (*runState, error) {
	pool, err := dispatch.NewKeyedPool(runCtx, dispatch.KeyedConfig[laneJob]{
		Lanes:      ruleLanes,
		QueueDepth: laneQueueDepth,
		Name:       "rule_" + p.packID,
		Process:    func(ctx context.Context, _ int, job laneJob) { job(ctx) },
	})
	if err != nil {
		return nil, err
	}
	r := &runState{p: p, cancel: cancel, executor: executor, states: states, events: events, pool: pool,
		entity: entity, inputStopped: make(chan struct{})}
	if entity != nil {
		entity.run = r
	}
	return r, nil
}

// endInput ends the re-arm sweep's context and then closes inputStopped,
// once: a sweep whose retry wait inputStopped cuts short must find its context
// ended, or it would report the cut as a failure. Both steps hold mu, so a
// sweeper starting meanwhile is either ended here or finds input stopped.
func (r *runState) endInput() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopSweep != nil {
		r.stopSweep()
	}
	r.stopInput.Do(func() { close(r.inputStopped) })
}

// inputHasStopped reports whether the processor has stopped taking input.
func (r *runState) inputHasStopped() bool {
	select {
	case <-r.inputStopped:
		return true
	default:
		return false
	}
}

// addConsumer records a bound consumer and its input. One bound after the
// processor stopped taking input is stopped at once.
func (r *runState) addConsumer(input *streamInput, handle jetstream.ConsumeContext) {
	r.mu.Lock()
	r.inputs = append(r.inputs, input)
	r.consumers = append(r.consumers, handle)
	halted := r.halt != ""
	r.mu.Unlock()
	if halted {
		handle.Stop()
	}
}

// addSubscription records a core subscription.
func (r *runState) addSubscription(subscription *natsclient.Subscription) {
	r.mu.Lock()
	r.subscriptions = append(r.subscriptions, subscription)
	r.mu.Unlock()
}

// haltReason says why the processor stopped taking input, empty when it has
// not. A nil run state has not.
func (r *runState) haltReason() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.halt
}

// errIntakeStopped is why work that had not started when the processor
// stopped taking input starts none.
var errIntakeStopped = errors.New("the processor has stopped taking input")

// haltIntake stops the processor taking input, the first time: every
// consumer stops pulling, so messages not yet delivered stay on their
// streams, core messages arriving from now on are dropped and declared by
// their callback, and the entity follower's context ends, which stops its
// watch. Work already on a lane finishes; work not yet started starts none
// (runJob, entityInput.runJob), and no entity retry waits on.
//
// It returns every consumer's Closed channel. On a healthy connection
// nats.go closes it once the unsubscribe has marked the subscription
// closed, while holding the connection lock it keeps until the UNSUB is
// written (nats.go v1.55.0 jetstream/pull.go:314-324 and 855-868,
// nats.go:3798-3887 and 5598-5636; read, and TestOwnerStopStopsLane drives
// that healthy path): once all are closed, anything the processor's
// connection sends later reaches the server after the unsubscribes, and
// the server delivers nothing to a pull request whose reply subject has no
// interest. For a subscription already invalid when Stop runs, as on a
// closed connection, nats.go does not promise to close the channel. If it
// never closes, the wait on it (in interrupt and interruptCore) blocks the
// delivery helper, core lane or core callback that called it until the
// process exits, and Stop, which joins them, returns its context's error
// with the run kept. A consumer bound while Start is still running, after
// the halt, is stopped when it is recorded and is not in the list.
func (r *runState) haltIntake(port string, cause error) []<-chan struct{} {
	r.mu.Lock()
	first := r.halt == ""
	if first {
		r.halt = fmt.Sprintf("input %s: a delivery was interrupted (%v); the processor takes no input on any input until it is restarted",
			port, cause)
	}
	consumers := slices.Clone(r.consumers)
	stopFollower := r.stopFollower
	r.mu.Unlock()
	if first {
		r.endInput()
		if stopFollower != nil {
			stopFollower()
		}
	}
	closed := make([]<-chan struct{}, 0, len(consumers))
	for _, handle := range consumers {
		if first {
			handle.Stop()
		}
		closed = append(closed, handle.Closed())
	}
	return closed
}

// evaluate submits in's evaluation to its key's lane under ctx, the
// delivery's context, and waits for the lane's result. A submit refused
// because ctx ended or the pool stopped evaluates nothing.
func (r *runState) evaluate(ctx context.Context, in inbound) laneResult {
	done := make(chan laneResult, 1)
	job := func(context.Context) { done <- r.runJob(ctx, in) }
	if err := r.pool.SubmitBlocking(ctx, laneKey(in), job); err != nil {
		return laneResult{lost: fmt.Errorf("the message did not reach its lane: %w", err)}
	}
	return <-done
}

// runJob evaluates in's rules under ctx, on its lane, and announces each
// firing, unless the processor has stopped taking input or ctx has ended,
// in which case it starts no action. A panic outside every rule's
// evaluation is returned as lost.
func (r *runState) runJob(ctx context.Context, in inbound) (result laneResult) {
	if r.haltReason() != "" {
		return laneResult{lost: errIntakeStopped}
	}
	if err := ctx.Err(); err != nil {
		return laneResult{lost: fmt.Errorf("the delivery ended before its evaluation started: %w", err)}
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			result = laneResult{lost: fmt.Errorf("the message's evaluation panicked outside a rule: %v", recovered)}
		}
	}()
	outcomes := r.p.evaluateMessage(ctx, r.executor, r.states, in)
	r.announceFirings(ctx, in.key, slog.String("message_id", in.msg.ID()), outcomes, r.p.metrics.failures)
	return laneResult{outcomes: outcomes}
}

// laneKey is the key a message's lane is chosen by: its entity ID, or, for
// an unkeyed message, its message ID.
func laneKey(in inbound) string {
	if in.key != "" {
		return in.key
	}
	return in.msg.ID()
}

// interrupt declares a jetstream delivery the processor leaves unsettled,
// for the server to deliver again, and stops the processor taking input:
// Health degraded naming the input, every consumer unsubscribed, then one
// Error line, one count of interrupted and one shell error. The stop comes
// first, so a reader that sees the count also sees the processor stopped.
// It waits for the consumers to end, so it never runs on a consumer's
// delivery goroutine (a consumer callback starts it on its own goroutine);
// that wait is not promised to end for a consumer whose subscription was
// already invalid (haltIntake).
func (p *Processor) interrupt(run *runState, port string, msg jetstream.Msg, cause error) {
	for _, closed := range run.haltIntake(port, cause) {
		<-closed
	}
	slog.Default().Error("rule processor: delivery left unsettled for the server to deliver again; "+
		"the processor takes no input until it is restarted",
		append(deliveryAttrs(p.packID, port, msg), slog.String("reason", reasonInterrupted), slog.Any("error", cause))...)
	p.metrics.failures.WithLabelValues(p.packID, reasonInterrupted).Inc()
	p.lifecycle.CountError()
}

// interruptCore is interrupt for a core message, which is lost: core NATS
// delivers it once. Its wait for the consumers is interrupt's, with the
// same limit.
func (p *Processor) interruptCore(run *runState, port, subject string, cause error) {
	for _, closed := range run.haltIntake(port, cause) {
		<-closed
	}
	slog.Default().Error("rule processor: core NATS message not evaluated and not delivered again; "+
		"the processor takes no input until it is restarted",
		slog.String("pack_id", p.packID), slog.String("port", port), slog.String("subject", subject),
		slog.String("reason", reasonInterrupted), slog.Any("error", cause))
	p.metrics.failures.WithLabelValues(p.packID, reasonInterrupted).Inc()
	p.lifecycle.CountError()
}

// countMessage counts one message read on port, by whether it is keyed.
func (p *Processor) countMessage(port string, in inbound) {
	p.metrics.messages.WithLabelValues(p.packID, port, strconv.FormatBool(in.key != "")).Inc()
}

// drain stops the cron timer, every input taking messages and the re-arm
// sweep, which it joins before anything else, and lets each
// admitted cron tick, accepted message and entity update finish its rules,
// actions, saves and settlement under the live run context, with no entity
// retry waiting on: the timer stops first, so it admits no tick, then the
// entity follower stops and is joined, so no entity update is submitted
// after it, then every consumer drains and every core subscription drains,
// their handlers are joined, then the delivery helpers and the timer's tick
// callbacks, so none submits after, then the keyed pool, and only then does
// the run context end. If ctx ends first it returns its error with the run
// context live and everything kept, and a later drain takes up the same
// waits.
func (r *runState) drain(ctx context.Context) error {
	timerDone := r.stopTimer()
	r.endInput()
	if err := r.joinSweeper(ctx); err != nil {
		return err
	}
	if err := r.stopEntityInput(ctx); err != nil {
		return err
	}
	r.mu.Lock()
	consumers := slices.Clone(r.consumers)
	subscriptions := slices.Clone(r.subscriptions)
	first := !r.drainIssued
	r.drainIssued = true
	r.mu.Unlock()
	if first {
		for _, handle := range consumers {
			handle.Drain()
		}
	}
	var err error
	for _, subscription := range subscriptions {
		err = errors.Join(err, subscription.Drain(ctx))
	}
	for _, handle := range consumers {
		err = errors.Join(err, r.p.client.WaitConsumerHandlers(ctx, handle))
	}
	if err != nil {
		return err
	}
	// No callback runs now, so no helper starts: wait for those running.
	r.waitHelpers.Do(func() {
		r.helpersDone = make(chan struct{})
		go func() {
			r.helpers.Wait()
			close(r.helpersDone)
		}()
	})
	select {
	case <-r.helpersDone:
	case <-ctx.Done():
		return ctx.Err()
	}
	if timerDone != nil {
		select {
		case <-timerDone:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := r.pool.Shutdown(ctx); err != nil {
		return err
	}
	r.cancel()
	return nil
}
