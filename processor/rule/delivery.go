package rule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/internal/dispatch"
	"github.com/c360studio/semengine/natsclient"
)

// The keyed pool's shape: messages of one key are evaluated one at a time,
// in arrival order, on one of ruleLanes lanes, each queueing laneQueueDepth
// messages before a submit waits.
const (
	ruleLanes      = 8
	laneQueueDepth = 64
)

// laneJob is one message's evaluation, run on its key's lane. laneCtx is
// the lane's, the run context; a jetstream delivery's job evaluates under
// its own delivery context instead, which the job was made with.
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
// store the lanes evaluate with, the keyed pool, every input's handle and
// the live delivery helpers.
type runState struct {
	p        *Processor
	cancel   context.CancelFunc
	executor *actionExecutor
	states   *StateTracker
	pool     *dispatch.KeyedPool[laneJob]

	// helpers counts the live delivery helpers. Stop waits for them only
	// once no consumer callback runs, so none is added after the wait
	// begins; helpersDone closes when the wait returns.
	helpers     sync.WaitGroup
	waitHelpers sync.Once
	helpersDone chan struct{}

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
}

// newRunState builds the keyed pool on runCtx, whose cancel it keeps.
func newRunState(runCtx context.Context, cancel context.CancelFunc, p *Processor, executor *actionExecutor,
	states *StateTracker,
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
	return &runState{p: p, cancel: cancel, executor: executor, states: states, pool: pool}, nil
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

// haltIntake stops the processor taking input, the first time: every
// consumer stops pulling, so messages not yet delivered stay on their
// streams, and core messages arriving from now on are dropped and declared
// by their callback. Work already on a lane finishes; work not yet started
// starts none (runJob).
func (r *runState) haltIntake(port string, cause error) {
	r.mu.Lock()
	if r.halt != "" {
		r.mu.Unlock()
		return
	}
	r.halt = fmt.Sprintf("input %s: a delivery was interrupted (%v); the processor takes no input on any input until it is restarted",
		port, cause)
	consumers := slices.Clone(r.consumers)
	r.mu.Unlock()
	for _, handle := range consumers {
		handle.Stop()
	}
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

// runJob evaluates in's rules under ctx, on its lane, unless the processor
// has stopped taking input or ctx has ended, in which case it starts no
// action. A panic outside every rule's evaluation is returned as lost.
func (r *runState) runJob(ctx context.Context, in inbound) (result laneResult) {
	if r.haltReason() != "" {
		return laneResult{lost: errors.New("the processor stopped taking input before the message's evaluation started")}
	}
	if err := ctx.Err(); err != nil {
		return laneResult{lost: fmt.Errorf("the delivery ended before its evaluation started: %w", err)}
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			result = laneResult{lost: fmt.Errorf("the message's evaluation panicked outside a rule: %v", recovered)}
		}
	}()
	return laneResult{outcomes: r.p.evaluateMessage(ctx, r.executor, r.states, in)}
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
// one Error line, Health degraded naming the input, then one count of
// interrupted and one shell error. The stop comes first, so a reader that
// sees the count also sees the processor stopped.
func (p *Processor) interrupt(run *runState, port string, msg jetstream.Msg, cause error) {
	run.haltIntake(port, cause)
	slog.Default().Error("rule processor: delivery left unsettled for the server to deliver again; "+
		"the processor takes no input until it is restarted",
		append(deliveryAttrs(p.packID, port, msg), slog.String("reason", reasonInterrupted), slog.Any("error", cause))...)
	p.metrics.failures.WithLabelValues(p.packID, reasonInterrupted).Inc()
	p.lifecycle.CountError()
}

// interruptCore is interrupt for a core message, which is lost: core NATS
// delivers it once.
func (p *Processor) interruptCore(run *runState, port, subject string, cause error) {
	run.haltIntake(port, cause)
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

// drain stops every input taking messages and lets each accepted message
// finish its rules, actions, save and settlement under the live run
// context: every consumer drains and every core subscription drains, their
// handlers are joined, then the delivery helpers and the keyed pool, and
// only then does the run context end. If ctx ends first it returns its
// error with the run context live and everything kept, and a later drain
// takes up the same waits.
func (r *runState) drain(ctx context.Context) error {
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
	if err := r.pool.Shutdown(ctx); err != nil {
		return err
	}
	r.cancel()
	return nil
}
