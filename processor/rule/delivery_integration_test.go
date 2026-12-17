//go:build integration

package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
)

// inputStream is the stream every jetstream input of these tests reads.
const inputStream = "RULE_INPUT"

// scriptType is a product action type that records each run, its label and
// key, and then does what the test scripted for its label, if anything.
const scriptType = "test_script"

// scriptAction is the scriptType handler. Safe for concurrent use.
type scriptAction struct {
	mu   sync.Mutex
	runs []actionRun
	do   map[string]func(context.Context) error
}

func (s *scriptAction) Check(Action) error { return nil }

func (s *scriptAction) Run(ctx context.Context, a Action, ec *ExecutionContext, _ Outputs) error {
	var body struct {
		Label string `json:"label"`
	}
	if err := json.Unmarshal(a.Body, &body); err != nil {
		return err
	}
	s.mu.Lock()
	s.runs = append(s.runs, actionRun{label: body.Label, key: ec.EntityID})
	do := s.do[body.Label]
	s.mu.Unlock()
	if do != nil {
		return do(ctx)
	}
	return nil
}

// on scripts what a run labelled label does after it is recorded.
func (s *scriptAction) on(label string, do func(context.Context) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.do == nil {
		s.do = map[string]func(context.Context) error{}
	}
	s.do[label] = do
}

// recorded returns every run so far.
func (s *scriptAction) recorded() []actionRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]actionRun(nil), s.runs...)
}

// script is an action list of one scriptType action labelled label.
func script(label string) string {
	return fmt.Sprintf(`[{"type": %q, "id": %q, "label": %q, "max_iterations": 0}]`, scriptType, label, label)
}

// scriptRule is an enabled message rule matching while $message.level is
// above 3, with on_enter running script(enter) and, when while is not empty,
// while_true running script(while).
func scriptRule(id, enter, while string) string {
	whileTrue := ""
	if while != "" {
		whileTrue = `, "while_true": ` + script(while)
	}
	return fmt.Sprintf(`{"id": %q, "type": "expression",
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
	  "on_enter": %s%s}`, id, script(enter), whileTrue)
}

// hold holds the first run it is given until released, reporting that run's
// entry on entered and, once released, its context's error.
type hold struct {
	entered chan struct{}
	release chan struct{}
	runs    atomic.Int32
	once    sync.Once
	ctxErr  error
}

// newHold returns a hold released at the latest when t ends.
func newHold(t *testing.T) *hold {
	t.Helper()
	h := &hold{entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(h.free)
	return h
}

// do is the scripted step: the first run waits for the release, later runs
// return at once.
func (h *hold) do(ctx context.Context) error {
	if h.runs.Add(1) != 1 {
		return nil
	}
	close(h.entered)
	<-h.release
	h.ctxErr = ctx.Err()
	return nil
}

// free releases the held run, once.
func (h *hold) free() { h.once.Do(func() { close(h.release) }) }

// lockedLog holds the JSON lines the process logger wrote at Warn and above,
// safe to read while other goroutines log.
type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

// logLine is the part of a processor log line these tests read.
type logLine struct {
	Level  string `json:"level"`
	Msg    string `json:"msg"`
	Reason string `json:"reason"`
	RuleID string `json:"rule_id"`
	Key    string `json:"key"`
	Port   string `json:"port"`
}

// captureLog points the process logger at a lockedLog for the rest of the
// test. The logger is process-wide, so no test that calls this runs in
// parallel.
func captureLog(t *testing.T) *lockedLog {
	t.Helper()
	log := &lockedLog{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(log, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return log
}

// declared returns the Error lines that declare a message's failure, those
// naming a reason, logged so far.
func (l *lockedLog) declared(t *testing.T) []logLine {
	t.Helper()
	l.mu.Lock()
	text := l.buf.String()
	l.mu.Unlock()
	var out []logLine
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		if line == "" {
			continue
		}
		var parsed logLine
		require.NoError(t, json.Unmarshal([]byte(line), &parsed), "log line %q", line)
		if parsed.Level == "ERROR" && parsed.Reason != "" {
			out = append(out, parsed)
		}
	}
	return out
}

// streamRig is a started processor reading jetstream inputs of inputStream
// on the package's shared server, with the scriptType action type.
type streamRig struct {
	client *natsclient.Client
	js     jetstream.JetStream
	p      *Processor
	script *scriptAction
	log    *lockedLog
	// metrics is the registry build gives the processor, nil for none.
	metrics *metric.MetricsRegistry
}

// newStreamRig resets the shared server, creates inputStream over
// rule.input.>, and builds and starts a processor of pack testPackID with
// the given input ports, extra configuration keys and inline rules.
func newStreamRig(t *testing.T, ports []map[string]any, extra map[string]any, rules ...string) *streamRig {
	t.Helper()
	rig := newRig(t)
	rig.p = rig.build(t, testPackID, ports, extra, rules...)
	require.NoError(t, rig.p.Start(t.Context()))
	return rig
}

// newRig resets the shared server and creates inputStream, with no
// processor yet.
func newRig(t *testing.T) *streamRig {
	t.Helper()
	log := captureLog(t)
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	js, err := client.JetStream()
	require.NoError(t, err)
	createInputStream(t, js)
	return &streamRig{client: client, js: js, script: &scriptAction{}, log: log}
}

// createInputStream creates inputStream over rule.input.>, in memory, with
// finite bounds.
func createInputStream(t *testing.T, js jetstream.JetStream) {
	t.Helper()
	_, err := js.CreateStream(t.Context(), jetstream.StreamConfig{
		Name: inputStream, Subjects: []string{"rule.input.>"}, Storage: jetstream.MemoryStorage,
		MaxAge: time.Hour, MaxBytes: 64 << 20, Discard: jetstream.DiscardOld,
	})
	require.NoError(t, err)
}

// build builds, unstarted, a processor of pack packID on the rig's client,
// with the rig's metrics registry. A "ports" key in extra replaces the
// ports built from ports.
func (r *streamRig) build(t *testing.T, packID string, ports []map[string]any, extra map[string]any,
	rules ...string,
) *Processor {
	t.Helper()
	return onServerWithMetrics(t, r.client, r.metrics, r.register, r.packConfig(t, packID, ports, extra, rules...))
}

// register registers the rule processor with the rig's scriptType action.
func (r *streamRig) register(registry *component.Registry) error {
	return RegisterWith(registry, Extensions{Handlers: map[string]ActionHandler{scriptType: r.script}})
}

// packConfig is build's configuration of pack packID, marshalled.
func (r *streamRig) packConfig(t *testing.T, packID string, ports []map[string]any, extra map[string]any,
	rules ...string,
) string {
	t.Helper()
	declareTestPredicates()
	inline := make([]any, 0, len(rules))
	for _, rule := range rules {
		inline = append(inline, rawRule(t, rule))
	}
	cfg := map[string]any{"pack_id": packID, "ports": inputs(ports...), "inline_rules": inline}
	for key, value := range extra {
		cfg[key] = value
	}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	return string(raw)
}

// streamPort is a jetstream input port named name on inputStream reading
// subject, with each key of extra added to its configuration.
func streamPort(name, subject string, extra map[string]any) map[string]any {
	port := jetStreamInput(name, extra)
	port["config"].(map[string]any)["subjects"] = []string{subject}
	return port
}

// wireMessage is payload in its wire form.
func wireMessage(t *testing.T, payload message.Payload) []byte {
	t.Helper()
	data, err := json.Marshal(message.NewBaseMessage(payload.Schema(), payload, "test"))
	require.NoError(t, err)
	return data
}

// levelFor is a keyed message for entity at level.
func levelFor(entity string, level int) message.Payload {
	return message.NewGenericJSON(map[string]any{"entity_id": entity, "level": level})
}

// publish publishes data to subject on the stream and returns its stream
// sequence.
func (r *streamRig) publish(t *testing.T, subject string, data []byte) uint64 {
	t.Helper()
	ack, err := r.js.Publish(t.Context(), subject, data)
	require.NoError(t, err)
	return ack.Sequence
}

// consumerOf is the server's view of the consumer of pack packID's input
// port.
func (r *streamRig) consumerOf(t *testing.T, packID, port string) *jetstream.ConsumerInfo {
	t.Helper()
	consumer, err := r.js.Consumer(t.Context(), inputStream, consumerName(packID, port))
	require.NoError(t, err)
	info, err := consumer.Info(t.Context())
	require.NoError(t, err)
	return info
}

// awaitConsumer waits until done accepts the server's view of the consumer
// of pack packID's input port, and returns it.
func (r *streamRig) awaitConsumer(t *testing.T, packID, port string, done func(*jetstream.ConsumerInfo) bool,
) *jetstream.ConsumerInfo {
	t.Helper()
	info, err := probe.Await(t.Context(), func(ctx context.Context) (*jetstream.ConsumerInfo, error) {
		consumer, err := r.js.Consumer(ctx, inputStream, consumerName(packID, port))
		if err != nil {
			return nil, err
		}
		return consumer.Info(ctx)
	}, done)
	require.NoError(t, err)
	return info
}

// awaitAcked waits until the server shows the consumer of testPackID's port
// with nothing awaiting acknowledgement and its ack floor at seq.
func (r *streamRig) awaitAcked(t *testing.T, port string, seq uint64) *jetstream.ConsumerInfo {
	t.Helper()
	return r.awaitConsumer(t, testPackID, port, func(info *jetstream.ConsumerInfo) bool {
		return info.NumAckPending == 0 && info.AckFloor.Stream == seq
	})
}

// firings is the processor's count of evaluations of rule that attempted an
// action.
func firings(p *Processor, rule string) float64 {
	return testutil.ToFloat64(p.metrics.firings.WithLabelValues(p.packID, rule))
}

// failures is the processor's count of messages failed for reason.
func failures(p *Processor, reason string) float64 {
	return testutil.ToFloat64(p.metrics.failures.WithLabelValues(p.packID, reason))
}

// messagesRead is the processor's count of messages read on port.
func messagesRead(p *Processor, port string, keyed bool) float64 {
	return testutil.ToFloat64(p.metrics.messages.WithLabelValues(p.packID, port, fmt.Sprint(keyed)))
}

// allReasons are every reason of the failures counter.
var allReasons = []string{reasonTransient, reasonExhausted, reasonDecode, reasonConflict, reasonInvalid,
	reasonSave, reasonPanic, reasonPartial, reasonInterrupted, reasonSettle, reasonNotification}

// declaredTotal is the processor's count of failures for every reason.
func declaredTotal(p *Processor) float64 {
	total := 0.0
	for _, reason := range allReasons {
		total += failures(p, reason)
	}
	return total
}

// awaitFailures waits until the processor has counted n failures in all,
// whatever their reasons, and requires all n to be for reason. The count is
// the last thing the processor does when it declares a failure, after its
// log line and, for an interruption, after it stopped taking input.
func awaitFailures(t *testing.T, p *Processor, reason string, n float64) {
	t.Helper()
	_, err := probe.Await(t.Context(), func(context.Context) (float64, error) { return declaredTotal(p), nil },
		func(got float64) bool { return got >= n })
	require.NoError(t, err)
	counted := map[string]float64{}
	for _, r := range allReasons {
		if c := failures(p, r); c > 0 {
			counted[r] = c
		}
	}
	require.Equal(t, map[string]float64{reason: n}, counted)
}

// awaitFailuresUnless is awaitFailures that also watches for the wrong
// outcome: once wrong names one, the test fails at once, rather than waiting
// on a count that will never come until the go test deadline.
func awaitFailuresUnless(t *testing.T, p *Processor, reason string, n float64, wrong func() string) {
	t.Helper()
	type seen struct {
		total float64
		wrong string
	}
	got, err := probe.Await(t.Context(), func(context.Context) (seen, error) {
		return seen{total: declaredTotal(p), wrong: wrong()}, nil
	}, func(s seen) bool { return s.wrong != "" || s.total >= n })
	require.NoError(t, err)
	require.Empty(t, got.wrong)
	awaitFailures(t, p, reason, n)
}

// terminatedAdvisory is the part of the server's advisory for a terminated
// message these tests read.
type terminatedAdvisory struct {
	Stream    string `json:"stream"`
	Consumer  string `json:"consumer"`
	StreamSeq uint64 `json:"stream_seq"`
}

// terminations subscribes to the server's advisories for messages the
// consumer of testPackID's port terminates, from now on.
func (r *streamRig) terminations(t *testing.T, port string) <-chan terminatedAdvisory {
	t.Helper()
	got := make(chan terminatedAdvisory, 16)
	subject := fmt.Sprintf("$JS.EVENT.ADVISORY.CONSUMER.MSG_TERMINATED.%s.%s", inputStream, consumerName(testPackID, port))
	subscription, err := r.client.Subscribe(t.Context(), subject, func(_ context.Context, msg *nats.Msg) {
		var advisory terminatedAdvisory
		if json.Unmarshal(msg.Data, &advisory) == nil {
			got <- advisory
		}
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := subscription.Drain(ctx); err != nil {
			t.Errorf("drain the advisory subscription: %v", err)
		}
	})
	return got
}

// refuseReads stops RULE_STATE answering direct reads, so every record read
// finds no responder, as while the server restarts: a transient failure.
// Writes still land. When ruleID is given, a subscriber the test owns
// answers that rule's record for key as the server does for a record that
// does not exist, so that rule reads no record and goes on. restore undoes
// both.
func (r *streamRig) refuseReads(t *testing.T, ruleID, key string) (restore func()) {
	t.Helper()
	restore, err := r.refuse(t.Context(), t, ruleID, key)
	require.NoError(t, err)
	return restore
}

// refuse is refuseReads for a caller off the test's goroutine, which cannot
// fail the test itself: it returns the error.
func (r *streamRig) refuse(ctx context.Context, t *testing.T, ruleID, key string) (restore func(), err error) {
	t.Helper()
	stream, err := r.js.Stream(ctx, natsclient.KVStreamPrefix+graph.BucketRuleState)
	if err != nil {
		return nil, err
	}
	cfg := stream.CachedInfo().Config
	cfg.AllowDirect = false
	if _, err := r.js.UpdateStream(ctx, cfg); err != nil {
		return nil, err
	}
	var notFound *natsclient.Subscription
	if ruleID != "" {
		subject := "$JS.API.DIRECT.GET." + natsclient.KVStreamPrefix + graph.BucketRuleState + ".$KV." +
			graph.BucketRuleState + "." + testPackID + "." + ruleID + "." + key
		// The server's answer to a direct read of a subject it holds no
		// message for: no data and the status 404 (nats.go
		// jetstream/stream.go convertDirectGetMsgResponseToMsg reads it as
		// not found).
		notFound, err = r.client.Subscribe(ctx, subject, func(_ context.Context, msg *nats.Msg) {
			_ = msg.RespondMsg(&nats.Msg{Header: nats.Header{"Status": []string{"404"}}})
		})
		if err != nil {
			return nil, err
		}
	}
	var once sync.Once
	undo := func(ctx context.Context) {
		once.Do(func() {
			if notFound != nil {
				if err := notFound.Drain(ctx); err != nil {
					t.Errorf("drain the not-found reader: %v", err)
				}
			}
			cfg.AllowDirect = true
			if _, err := r.js.UpdateStream(ctx, cfg); err != nil {
				t.Errorf("restore direct reads: %v", err)
			}
		})
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		undo(ctx)
	})
	restore = func() {
		ctx, cancel := probe.WithoutDefaultTimeout(t.Context())
		defer cancel()
		undo(ctx)
	}
	return restore, nil
}

// requireOneError requires exactly one Error line, naming reason, rule and
// key, and returns it.
func requireOneError(t *testing.T, log *lockedLog, reason, rule, key string) logLine {
	t.Helper()
	lines := log.declared(t)
	require.Len(t, lines, 1, "%+v", lines)
	assert.Equal(t, reason, lines[0].Reason)
	assert.Equal(t, rule, lines[0].RuleID)
	assert.Equal(t, key, lines[0].Key)
	return lines[0]
}

// requireTerminated requires the server's advisory that seq was
// terminated, waiting for it, and that the consumer of testPackID's port
// holds nothing awaiting acknowledgement and delivered seq once.
func (r *streamRig) requireTerminated(t *testing.T, advisories <-chan terminatedAdvisory, port string, seq uint64) {
	t.Helper()
	advisory := <-advisories
	assert.Equal(t, seq, advisory.StreamSeq)
	info := r.awaitAcked(t, port, seq)
	assert.Equal(t, uint64(1), info.Delivered.Consumer, "delivered once, never again")
	assert.Zero(t, info.NumRedelivered)
}

// Requirement: rule-processor/"A JetStream message is settled by its rules'
// outcomes" and "A rule's panic settles its message". Each subtest is one
// row of the settlement table on a real consumer: the delivery as the server
// shows it (a termination advisory and the ack floor, or a redelivery), the
// one Error line naming reason, rule and key, and the reason's count.
//
// A transient failure before any action is a record read with no responder:
// the test stops RULE_STATE answering direct reads, as a server restarting
// does, while writes land. In the precedence case a subscriber the test owns
// answers the invalid rule's read as "no record", so that rule goes on to its
// unfillable condition.
func TestSettlementByOutcome(t *testing.T) {
	in := []map[string]any{streamPort("in", "rule.input.events", map[string]any{
		"ack_wait": "2s", "heartbeat_interval": "500ms", "max_deliver": 3,
	})}
	entity := droneID(t)
	const subject = "rule.input.events"
	const events = "rule.events.out"

	t.Run("transient", func(t *testing.T) {
		rig := newStreamRig(t, in, nil, scriptRule("only", "only", ""))
		restore := rig.refuseReads(t, "", "")
		seq := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))

		awaitFailures(t, rig.p, reasonTransient, 1)
		requireOneError(t, rig.log, reasonTransient, "only", entity)
		assert.Empty(t, rig.script.recorded(), "no action ran")

		restore()
		info := rig.awaitAcked(t, "in", seq)
		assert.Equal(t, uint64(2), info.Delivered.Consumer, "the message was delivered a second time")
		assert.Equal(t, []actionRun{{"only", entity}}, rig.script.recorded(), "the second delivery ran the rule once")
		assert.Equal(t, 1.0, failures(rig.p, reasonTransient))
	})

	t.Run("exhausted", func(t *testing.T) {
		last := []map[string]any{streamPort("in", subject, map[string]any{
			"ack_wait": "2s", "heartbeat_interval": "500ms", "max_deliver": 1,
		})}
		rig := newStreamRig(t, last, nil, scriptRule("only", "only", ""))
		rig.refuseReads(t, "", "")
		advisories := rig.terminations(t, "in")
		seq := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))

		awaitFailures(t, rig.p, reasonExhausted, 1)
		requireOneError(t, rig.log, reasonExhausted, "only", entity)
		rig.requireTerminated(t, advisories, "in", seq)
		assert.Empty(t, rig.script.recorded())
		assert.Zero(t, failures(rig.p, reasonTransient))
	})

	t.Run("decode", func(t *testing.T) {
		rig := newStreamRig(t, in, nil, scriptRule("only", "only", ""))
		// A delivery handed to the consumer callback first: its one terminal
		// call is a termination, never an acknowledgement. The advisory below
		// cannot show the difference by its absence without a deadline.
		handed := &recordingMsg{data: []byte("not a message"),
			meta: &jetstream.MsgMetadata{NumDelivered: 1, Sequence: jetstream.SequencePair{Stream: 1, Consumer: 1}}}
		rig.streamInput(t, "in").accept(t.Context(), handed)
		_, err := probe.Await(t.Context(), func(context.Context) (int, error) {
			_, terminal := handed.counts()
			return terminal, nil
		}, func(n int) bool { return n > 0 })
		require.NoError(t, err)
		calls, _ := handed.counts()
		require.Equal(t, 1, calls["Term"], "the undecodable delivery is terminated: %v", calls)
		awaitFailures(t, rig.p, reasonDecode, 1)

		advisories := rig.terminations(t, "in")
		seq := rig.publish(t, subject, []byte("not a message"))

		awaitFailures(t, rig.p, reasonDecode, 2)
		// Each delivery's line is written before it is counted.
		for _, line := range rig.log.declared(t) {
			assert.Equal(t, reasonDecode, line.Reason)
		}
		assert.Len(t, rig.log.declared(t), 2)
		rig.requireTerminated(t, advisories, "in", seq)
		assert.Empty(t, rig.script.recorded(), "no rule was evaluated")
	})

	t.Run("conflict", func(t *testing.T) {
		rig := newStreamRig(t, in, nil, scriptRule("acted", "conflict", ""))
		bucket, err := rig.js.KeyValue(t.Context(), graph.BucketRuleState)
		require.NoError(t, err)
		other := NewStateTracker(rig.client.NewKVStore(bucket), testPackID)
		rig.script.on("conflict", func(ctx context.Context) error {
			// Another writer saves the record while the action runs.
			return other.save(ctx, MatchState{RuleID: "acted", EntityKey: entity}, 0)
		})
		advisories := rig.terminations(t, "in")
		seq := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))

		awaitFailures(t, rig.p, reasonConflict, 1)
		requireOneError(t, rig.log, reasonConflict, "acted", entity)
		rig.requireTerminated(t, advisories, "in", seq)
		assert.Equal(t, []actionRun{{"conflict", entity}}, rig.script.recorded())
	})

	t.Run("invalid", func(t *testing.T) {
		unfillable := fmt.Sprintf(`{"id": "unfillable", "type": "expression",
		  "conditions": [{"field": "$message.level", "operator": "eq", "value": "$message.absent"}],
		  "on_enter": %s}`, script("unfillable"))
		rig := newStreamRig(t, in, nil, unfillable)
		advisories := rig.terminations(t, "in")
		seq := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))

		awaitFailures(t, rig.p, reasonInvalid, 1)
		requireOneError(t, rig.log, reasonInvalid, "unfillable", entity)
		rig.requireTerminated(t, advisories, "in", seq)
		assert.Empty(t, rig.script.recorded(), "no action ran")
	})

	t.Run("save", func(t *testing.T) {
		rig := newStreamRig(t, in, nil, scriptRule("acted", "drop", ""))
		rig.script.on("drop", func(ctx context.Context) error {
			// The record's bucket goes away while the action runs.
			return rig.js.DeleteKeyValue(ctx, graph.BucketRuleState)
		})
		advisories := rig.terminations(t, "in")
		seq := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))

		awaitFailures(t, rig.p, reasonSave, 1)
		requireOneError(t, rig.log, reasonSave, "acted", entity)
		rig.requireTerminated(t, advisories, "in", seq)
		assert.Equal(t, []actionRun{{"drop", entity}}, rig.script.recorded())
	})

	// A panic in a product action that was called counts as a firing and
	// notifies, as the action may have had its effect before it panicked.
	t.Run("panic", func(t *testing.T) {
		rig := newRig(t)
		rig.p = rig.build(t, testPackID, nil, map[string]any{"ports": map[string]any{
			"inputs": []any{in[0]}, "outputs": []any{eventsOutput(events)},
		}}, scriptRule("panics", "boom", ""), scriptRule("after", "after", ""))
		notified := subscribeEvents(t, rig.client, events)
		require.NoError(t, rig.p.Start(t.Context()))
		rig.script.on("boom", func(context.Context) error { panic("the product action panicked") })
		advisories := rig.terminations(t, "in")
		seq := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))

		awaitFailures(t, rig.p, reasonPanic, 1)
		requireOneError(t, rig.log, reasonPanic, "panics", entity)
		rig.requireTerminated(t, advisories, "in", seq)
		assert.Equal(t, []actionRun{{"boom", entity}, {"after", entity}}, rig.script.recorded(),
			"the rule after the panic is still evaluated")
		assert.Zero(t, failures(rig.p, reasonInterrupted), "the processor recovered the panic itself")
		// Each firing is counted and notified before the message is settled.
		assert.Equal(t, 1.0, firings(rig.p, "panics"), "the action was called before the panic")
		assert.Equal(t, 1.0, firings(rig.p, "after"))
		assert.Equal(t, map[string]int{"panics": 1, "after": 1}, countRuleEvents(t, rig.client, events, notified))
	})

	t.Run("partial", func(t *testing.T) {
		rig := newStreamRig(t, in, nil, scriptRule("acted", "acted", ""), scriptRule("reads", "reads", ""))
		rig.script.on("acted", func(ctx context.Context) error {
			// The next rule's record read finds no responder; this rule's save
			// lands.
			_, err := rig.refuse(ctx, t, "", "")
			return err
		})
		advisories := rig.terminations(t, "in")
		seq := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))

		awaitFailures(t, rig.p, reasonPartial, 1)
		requireOneError(t, rig.log, reasonPartial, "reads", entity)
		rig.requireTerminated(t, advisories, "in", seq)
		assert.Equal(t, []actionRun{{"acted", entity}}, rig.script.recorded())
		assert.Zero(t, failures(rig.p, reasonTransient))
	})

	t.Run("precedence", func(t *testing.T) {
		unfillable := fmt.Sprintf(`{"id": "unfillable", "type": "expression",
		  "conditions": [{"field": "$message.level", "operator": "eq", "value": "$message.absent"}],
		  "on_enter": %s}`, script("unfillable"))
		for name, rules := range map[string][]string{
			"transient first": {scriptRule("transient", "transient", ""), unfillable},
			"invalid first":   {unfillable, scriptRule("transient", "transient", "")},
		} {
			t.Run(name, func(t *testing.T) {
				rig := newStreamRig(t, in, nil, rules...)
				rig.refuseReads(t, "unfillable", entity)
				advisories := rig.terminations(t, "in")
				seq := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))

				awaitFailures(t, rig.p, reasonInvalid, 1)
				requireOneError(t, rig.log, reasonInvalid, "unfillable", entity)
				rig.requireTerminated(t, advisories, "in", seq)
				assert.Empty(t, rig.script.recorded())
			})
		}
	})

	t.Run("ack", func(t *testing.T) {
		rig := newStreamRig(t, in, nil, scriptRule("fails", "fail", ""), scriptRule("after", "after", ""))
		rig.script.on("fail", func(context.Context) error { return errors.New("the product action failed") })
		advisories := rig.terminations(t, "in")

		failed := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))
		rig.awaitAcked(t, "in", failed)
		assert.Equal(t, []actionRun{{"fail", entity}, {"after", entity}}, rig.script.recorded())

		unreadable := rig.publish(t, subject, wireMessage(t, &unreadablePayload{}))
		info := rig.awaitAcked(t, "in", unreadable)
		assert.Equal(t, uint64(2), info.Delivered.Consumer, "each message delivered once")
		assert.Len(t, rig.script.recorded(), 2, "no rule ran for the unreadable payload")

		// Both were acknowledged by the time the ack floor reached them, after
		// any failure would have been counted and logged.
		assert.Zero(t, declaredTotal(rig.p))
		assert.Empty(t, rig.log.declared(t))
		assert.Empty(t, advisories)
	})
}

// recordingMsg is a jetstream.Msg handed to a consumer callback by the test:
// it records every call, returns the metadata, or the metadata error, it
// was given, and fails its first terminal call when failFirst is set.
type recordingMsg struct {
	data      []byte
	meta      *jetstream.MsgMetadata
	metaErr   error
	failFirst error

	mu       sync.Mutex
	calls    map[string]int
	terminal int
}

// record counts a call of name, and for a terminal call returns failFirst on
// the first one.
func (m *recordingMsg) record(name string, terminal bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.calls == nil {
		m.calls = map[string]int{}
	}
	m.calls[name]++
	if !terminal {
		return nil
	}
	m.terminal++
	if m.terminal == 1 {
		return m.failFirst
	}
	return nil
}

// counts returns the calls so far by name, and the terminal calls in total.
func (m *recordingMsg) counts() (map[string]int, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	calls := map[string]int{}
	for name, n := range m.calls {
		calls[name] = n
	}
	return calls, m.terminal
}

func (m *recordingMsg) Metadata() (*jetstream.MsgMetadata, error) {
	_ = m.record("Metadata", false)
	return m.meta, m.metaErr
}
func (m *recordingMsg) Data() []byte                     { _ = m.record("Data", false); return m.data }
func (m *recordingMsg) Headers() nats.Header             { return nil }
func (m *recordingMsg) Subject() string                  { return "rule.input.events" }
func (m *recordingMsg) Reply() string                    { return "" }
func (m *recordingMsg) Ack() error                       { return m.record("Ack", true) }
func (m *recordingMsg) DoubleAck(context.Context) error  { return m.record("DoubleAck", true) }
func (m *recordingMsg) Nak() error                       { return m.record("Nak", true) }
func (m *recordingMsg) NakWithDelay(time.Duration) error { return m.record("NakWithDelay", true) }
func (m *recordingMsg) InProgress() error                { return m.record("InProgress", false) }
func (m *recordingMsg) Term() error                      { return m.record("Term", true) }
func (m *recordingMsg) TermWithReason(string) error      { return m.record("TermWithReason", true) }

// streamInput is the started processor's jetstream input on port, whose
// accept is the callback its consumer delivers to.
func (r *streamRig) streamInput(t *testing.T, port string) *streamInput {
	t.Helper()
	r.p.mu.Lock()
	run := r.p.run
	r.p.mu.Unlock()
	require.NotNil(t, run, "the processor has started")
	run.mu.Lock()
	defer run.mu.Unlock()
	for _, input := range run.inputs {
		if input.port == port {
			return input
		}
	}
	t.Fatalf("no jetstream input %s", port)
	return nil
}

// defaultTiming is a jetstream input's timing in the tests that hold an
// action: the 30-second default ack wait, so nothing is delivered again
// while the test runs.
var defaultTiming = map[string]any{}

// Requirement: rule-processor/"A failed settlement call is counted once". A
// delivery whose rules all complete is acknowledged; the recording message
// fails that first terminal call. Once Stop has joined the helpers, one
// settlement failure is declared, nothing is interrupted, and exactly one
// terminal call was made: a second one, its error ignored or not, fails the
// count.
func TestSettleFailureDeclared(t *testing.T) {
	rig := newStreamRig(t, []map[string]any{streamPort("in", "rule.input.events", defaultTiming)}, nil,
		scriptRule("only", "only", ""))
	entity := droneID(t)
	rec := &recordingMsg{
		data:      wireMessage(t, levelFor(entity, 5)),
		meta:      &jetstream.MsgMetadata{NumDelivered: 1, Sequence: jetstream.SequencePair{Stream: 1, Consumer: 1}},
		failFirst: errors.New("the connection broke under the acknowledgement"),
	}
	rig.streamInput(t, "in").accept(t.Context(), rec)
	// Stop returns nil only once every delivery helper has returned.
	require.NoError(t, rig.p.Stop(t.Context()))

	calls, terminal := rec.counts()
	assert.Equal(t, 1, terminal, "exactly one terminal call: %v", calls)
	assert.Equal(t, 1, calls["Ack"], "%v", calls)
	assert.Equal(t, 1.0, failures(rig.p, reasonSettle))
	assert.Zero(t, failures(rig.p, reasonInterrupted))
	requireOneError(t, rig.log, reasonSettle, "", "")
	assert.Equal(t, []actionRun{{"only", entity}}, rig.script.recorded())
}

// Requirement: rule-processor/"Live delivery helpers are limited per input".
// With max_live_deliveries 1 and the first delivery's action held, a second
// attempt of the same stream sequence, handed to the consumer callback,
// finds no place: it starts no helper (its data is never read, nothing is
// sent for it) and no action, it is declared interrupted, and the processor
// is degraded. A Stop under a context that has ended returns that error with
// the helper still held; once the action is released, Stop joins the helper,
// which acknowledges the first delivery.
func TestHelperAdmissionLimit(t *testing.T) {
	rig := newStreamRig(t, []map[string]any{streamPort("in", "rule.input.events", defaultTiming)},
		map[string]any{"max_live_deliveries": 1}, scriptRule("held", "hold", ""))
	held := newHold(t)
	rig.script.on("hold", held.do)
	entity := droneID(t)
	data := wireMessage(t, levelFor(entity, 5))
	seq := rig.publish(t, "rule.input.events", data)
	<-held.entered

	again := &recordingMsg{data: data, meta: &jetstream.MsgMetadata{NumDelivered: 2,
		Sequence: jetstream.SequencePair{Stream: seq, Consumer: 2}}}
	rig.streamInput(t, "in").accept(t.Context(), again)
	// The refusal is declared once the input has stopped; the count is its
	// last step. A helper started for the second attempt reads its data.
	awaitFailuresUnless(t, rig.p, reasonInterrupted, 1, func() string {
		if calls, _ := again.counts(); calls["Data"] > 0 {
			return "a helper took the delivery over the limit"
		}
		return ""
	})
	calls, terminal := again.counts()
	assert.Zero(t, terminal, "%v", calls)
	assert.Zero(t, calls["Data"], "no helper read the second attempt")
	assert.Zero(t, calls["InProgress"], "no helper renewed the second attempt")
	health := rig.p.Health()
	assert.Equal(t, component.HealthDegraded, health.Status)
	assert.Contains(t, health.LastError, "input in")
	assert.Equal(t, []actionRun{{"hold", entity}}, rig.script.recorded())

	stopCtx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, rig.p.Stop(stopCtx), context.Canceled, "the held helper keeps Stop waiting")
	held.free()
	require.NoError(t, rig.p.Stop(t.Context()))
	require.NoError(t, held.ctxErr, "the action ran to its end under a live context")
	info := rig.consumerOf(t, testPackID, "in")
	assert.Equal(t, seq, info.AckFloor.Stream, "the held helper acknowledged the first delivery")
	assert.Zero(t, info.NumAckPending)
	assert.Equal(t, []actionRun{{"hold", entity}}, rig.script.recorded())
}

// Requirement: rule-processor/"Interrupted work stops the processor's
// input". A real delivery's action is held and a second real delivery for
// the same key waits on its lane. Then an interruption: in the first case
// the consumer callback is handed a message whose metadata cannot be read,
// so its helper reports that the owner must stop before running any work,
// on a connection that still works; in the second, with
// max_live_deliveries 2, a real message for another key arrives at the
// limit. The test waits for the interrupted count, sees Health degraded
// naming the input, and publishes a third message, which stays on the
// stream. Released, the held message is acknowledged, and the waiting one
// starts no action and is left unsettled.
func TestOwnerStopStopsLane(t *testing.T) {
	const subject = "rule.input.events"
	for _, tc := range []struct {
		name  string
		extra map[string]any
		port  map[string]any
		// interrupt causes the first interruption.
		interrupt func(t *testing.T, rig *streamRig)
		// unsettled is how many deliveries are left awaiting
		// acknowledgement at the end.
		unsettled int
	}{
		{
			name: "the helper reports an owner stop",
			port: defaultTiming,
			interrupt: func(t *testing.T, rig *streamRig) {
				rig.streamInput(t, "in").accept(t.Context(),
					&recordingMsg{metaErr: errors.New("the delivery's metadata cannot be read")})
			},
			unsettled: 1,
		},
		{
			name:  "a delivery arrives at the limit",
			extra: map[string]any{"max_live_deliveries": 2},
			port:  map[string]any{"max_ack_pending": 10},
			interrupt: func(t *testing.T, rig *streamRig) {
				rig.publish(t, subject, wireMessage(t, levelFor(sensorID(t, "002"), 5)))
			},
			unsettled: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The waiting message, were it evaluated, would run the rule's
			// while_true action.
			rig := newStreamRig(t, []map[string]any{streamPort("in", subject, tc.port)}, tc.extra,
				scriptRule("held", "hold", "while"))
			held := newHold(t)
			rig.script.on("hold", held.do)
			entity := droneID(t)
			first := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))
			<-held.entered
			waiting := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))
			// The second message is read and counted before it waits for its
			// lane.
			_, err := probe.Await(t.Context(), func(context.Context) (float64, error) {
				return messagesRead(rig.p, "in", true), nil
			}, func(n float64) bool { return n == 2 })
			require.NoError(t, err)

			// An evaluation the processor should refuse runs an action
			// instead: the waiting message's while_true, or the entry of the
			// message for another key.
			ranMore := func() string {
				if ran := rig.script.recorded(); len(ran) > 1 {
					return fmt.Sprintf("a refused evaluation ran: %v", ran)
				}
				return ""
			}
			tc.interrupt(t, rig)
			awaitFailuresUnless(t, rig.p, reasonInterrupted, 1, ranMore)
			health := rig.p.Health()
			assert.Equal(t, component.HealthDegraded, health.Status)
			assert.Contains(t, health.LastError, "input in")

			// The interruption is counted once the consumer is closed, and
			// it closes only once the unsubscribe of its pull request holds
			// the connection lock it keeps until the UNSUB is written (see
			// haltIntake). This publish goes on the same connection after it,
			// so the server, which delivers to a pull request only while its
			// reply subject has interest (nats-server v2.15.3 consumer.go:4642), can
			// no longer deliver the third message: it drops the request and
			// keeps the message. An input still pulling would be delivered
			// it, which fails here.
			third := rig.publish(t, subject, wireMessage(t, levelFor(sensorID(t, "003"), 5)))
			stopped := rig.awaitConsumer(t, testPackID, "in", func(info *jetstream.ConsumerInfo) bool {
				return info.Delivered.Stream >= third || (info.NumWaiting == 0 && info.NumPending == 1)
			})
			require.Less(t, stopped.Delivered.Stream, third, "the third message was delivered: the input still pulls")

			held.free()
			// The waiting message's evaluation finds the input stopped and is
			// declared interrupted.
			awaitFailuresUnless(t, rig.p, reasonInterrupted, 2, ranMore)
			info := rig.awaitConsumer(t, testPackID, "in", func(info *jetstream.ConsumerInfo) bool {
				return info.AckFloor.Stream == first
			})
			assert.Equal(t, tc.unsettled, info.NumAckPending, "left unsettled for the server")
			assert.Equal(t, uint64(1), info.NumPending, "the third message was never delivered")
			assert.Less(t, info.Delivered.Stream, third)
			assert.GreaterOrEqual(t, info.Delivered.Stream, waiting)
			assert.Equal(t, []actionRun{{"hold", entity}}, rig.script.recorded(), "only the held message acted")
			assert.Equal(t, component.HealthDegraded, rig.p.Health().Status, "degraded until restarted")
		})
	}
}

// fetchNext returns the next message consumer delivers, pulling until one
// arrives.
func fetchNext(t *testing.T, consumer jetstream.Consumer) jetstream.Msg {
	t.Helper()
	for {
		batch, err := consumer.Fetch(1, jetstream.FetchMaxWait(time.Second))
		require.NoError(t, err)
		for msg := range batch.Messages() {
			return msg
		}
	}
}

// Requirement: rule-processor/"A delivery's progress is reported from the
// moment it is accepted". The first message's action is held; a second for
// the same key, from the same consumer or from a second one, waits for the
// key's lane. A witness consumer the test owns, on the same stream, with
// twice the rule port's ack wait and never acknowledging, fetches the second
// message once the processor counted it, and fetches it again when the
// server redelivers it: by then a full rule ack wait has passed on the server
// since the processor accepted the message. The rule consumers have
// redelivered nothing and hold both messages; released, each message's
// evaluation runs once.
func TestBusyLaneKeepsWaitingDelivery(t *testing.T) {
	timing := map[string]any{"ack_wait": "2s", "heartbeat_interval": "500ms"}
	for _, tc := range []struct {
		name     string
		ports    []map[string]any
		subjects [2]string
		portOf   [2]string
	}{
		{"one consumer delivers both", []map[string]any{streamPort("in", "rule.input.events", timing)},
			[2]string{"rule.input.events", "rule.input.events"}, [2]string{"in", "in"}},
		{"two consumers deliver one each", []map[string]any{
			streamPort("in_a", "rule.input.a", timing), streamPort("in_b", "rule.input.b", timing),
		}, [2]string{"rule.input.a", "rule.input.b"}, [2]string{"in_a", "in_b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newStreamRig(t, tc.ports, nil, scriptRule("steer", "enter", "while"))
			held := newHold(t)
			rig.script.on("enter", held.do)
			entity := droneID(t)
			first := rig.publish(t, tc.subjects[0], wireMessage(t, levelFor(entity, 5)))
			<-held.entered
			second := rig.publish(t, tc.subjects[1], wireMessage(t, levelFor(entity, 5)))
			wantRead := 1.0
			if tc.portOf[0] == tc.portOf[1] {
				wantRead = 2
			}
			_, err := probe.Await(t.Context(), func(context.Context) (float64, error) {
				return messagesRead(rig.p, tc.portOf[1], true), nil
			}, func(n float64) bool { return n == wantRead })
			require.NoError(t, err)

			witness, err := rig.js.CreateConsumer(t.Context(), inputStream, jetstream.ConsumerConfig{
				Durable: "witness", FilterSubject: tc.subjects[1],
				DeliverPolicy: jetstream.DeliverByStartSequencePolicy, OptStartSeq: second,
				AckPolicy: jetstream.AckExplicitPolicy, AckWait: 4 * time.Second,
			})
			require.NoError(t, err)
			fetched := fetchNext(t, witness)
			meta, err := fetched.Metadata()
			require.NoError(t, err)
			require.Equal(t, second, meta.Sequence.Stream)
			redelivered := fetchNext(t, witness)
			meta, err = redelivered.Metadata()
			require.NoError(t, err)
			require.Equal(t, second, meta.Sequence.Stream)
			require.Equal(t, uint64(2), meta.NumDelivered, "the witness's ack wait passed")

			pending := 0
			for _, port := range []string{"in", "in_a", "in_b"} {
				if port != tc.portOf[0] && port != tc.portOf[1] {
					continue
				}
				info := rig.consumerOf(t, testPackID, port)
				assert.Zero(t, info.NumRedelivered, "port %s redelivered nothing", port)
				pending += info.NumAckPending
			}
			assert.Equal(t, 2, pending, "both messages await acknowledgement")

			held.free()
			rig.awaitConsumer(t, testPackID, tc.portOf[0], func(info *jetstream.ConsumerInfo) bool {
				return info.NumAckPending == 0 && info.AckFloor.Stream >= first
			})
			info := rig.awaitConsumer(t, testPackID, tc.portOf[1], func(info *jetstream.ConsumerInfo) bool {
				return info.NumAckPending == 0 && info.AckFloor.Stream == second
			})
			assert.Zero(t, info.NumRedelivered)
			assert.Equal(t, []actionRun{{"enter", entity}, {"while", entity}}, rig.script.recorded(),
				"each message evaluated once")
			assert.Zero(t, declaredTotal(rig.p))
		})
	}
}

// Requirement: rule-processor/"Each pack reads a stream through its own
// consumer". Packs a and b each read one jetstream input on the same subject,
// through consumers named for each pack, and each evaluates the one message
// published once.
func TestTwoPacksOneSubject(t *testing.T) {
	rig := newRig(t)
	const subject = "rule.input.events"
	in := []map[string]any{streamPort("in", subject, defaultTiming)}
	packs := map[string]*Processor{
		"a": rig.build(t, "a", in, nil, scriptRule("seen", "a", "")),
		"b": rig.build(t, "b", in, nil, scriptRule("seen", "b", "")),
	}
	for _, p := range packs {
		require.NoError(t, p.Start(t.Context()))
	}
	entity := droneID(t)
	seq := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))
	for pack := range packs {
		info := rig.awaitConsumer(t, pack, "in", func(info *jetstream.ConsumerInfo) bool {
			return info.NumAckPending == 0 && info.AckFloor.Stream == seq
		})
		assert.Equal(t, "rule-"+pack+"-in", info.Name)
		assert.Equal(t, uint64(1), info.Delivered.Consumer, "pack %s was given the message once", pack)
	}
	assert.ElementsMatch(t, []actionRun{{"a", entity}, {"b", entity}}, rig.script.recorded())
}

// Requirement: rule-processor/"Each pack reads a stream through its own
// consumer", scenario "Pack IDs that hold '-'". Pack a-b with port c is
// consumer rule-a-b-c; pack a with port b-c would be named the same and share
// it, so construction refuses that port, naming it. Pack a with port b_c, on
// a second connection as a second process would be, reads through its own
// consumer, and each pack evaluates the one message published once.
func TestHyphenatedPacksOneSubject(t *testing.T) {
	rig := newRig(t)
	second := natsfixture.Open(t, rig.client.URLs(), openClient)
	secondJS, err := second.JetStream()
	require.NoError(t, err)
	other := &streamRig{client: second, js: secondJS, script: rig.script, log: rig.log}
	const subject = "rule.input.events"

	_, err = buildWith(t, other.register, other.packConfig(t, "a",
		[]map[string]any{streamPort("b-c", subject, defaultTiming)}, nil, scriptRule("seen", "a", "")))
	requireRefusal(t, err, "b-c", "'-'")

	packs := map[string]struct {
		p    *Processor
		port string
	}{
		"a-b": {rig.build(t, "a-b", []map[string]any{streamPort("c", subject, defaultTiming)}, nil,
			scriptRule("seen", "a-b", "")), "c"},
		"a": {other.build(t, "a", []map[string]any{streamPort("b_c", subject, defaultTiming)}, nil,
			scriptRule("seen", "a", "")), "b_c"},
	}
	for _, pack := range packs {
		require.NoError(t, pack.p.Start(t.Context()))
	}
	entity := droneID(t)
	seq := rig.publish(t, subject, wireMessage(t, levelFor(entity, 5)))
	for id, pack := range packs {
		info := rig.awaitConsumer(t, id, pack.port, func(info *jetstream.ConsumerInfo) bool {
			return info.NumAckPending == 0 && info.AckFloor.Stream == seq
		})
		assert.Equal(t, "rule-"+id+"-"+pack.port, info.Name)
		assert.Equal(t, uint64(1), info.Delivered.Consumer, "pack %s was given the message once", id)
	}
	assert.ElementsMatch(t, []actionRun{{"a-b", entity}, {"a", entity}}, rig.script.recorded())
}

// Requirement: rule-processor/"Stop finishes every accepted message before
// the run context ends". An action is held mid-message; a first Stop, under
// a context the test cancels, returns that context's error while the action
// is still held. Released, the action finishes under a live context, the
// record reads back as saved, a JetStream message is acknowledged (nothing
// awaiting acknowledgement, the ack floor at its sequence), and a second Stop
// returns nil.
func TestStopFinishesHeldMessage(t *testing.T) {
	for _, tc := range []struct {
		name      string
		port      map[string]any
		subject   string
		jetStream bool
	}{
		{"jetstream", streamPort("in", "rule.input.events", defaultTiming), "rule.input.events", true},
		{"core", natsInput("in", "rule.core.events"), "rule.core.events", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newStreamRig(t, []map[string]any{tc.port}, nil, scriptRule("held", "hold", ""))
			held := newHold(t)
			rig.script.on("hold", held.do)
			entity := droneID(t)
			data := wireMessage(t, levelFor(entity, 5))
			var seq uint64
			if tc.jetStream {
				seq = rig.publish(t, tc.subject, data)
			} else {
				require.NoError(t, rig.client.Publish(t.Context(), tc.subject, data))
			}
			<-held.entered

			stopCtx, cancel := context.WithCancel(t.Context())
			stopped := make(chan error, 1)
			go func() { stopped <- rig.p.Stop(stopCtx) }()
			cancel()
			require.ErrorIs(t, <-stopped, context.Canceled, "Stop waits for the held action")

			held.free()
			require.NoError(t, rig.p.Stop(t.Context()))
			// Stop returned nil after the action returned.
			require.NoError(t, held.ctxErr, "the action saw its context live")
			bucket, err := rig.js.KeyValue(t.Context(), graph.BucketRuleState)
			require.NoError(t, err)
			record, err := NewStateTracker(rig.client.NewKVStore(bucket), testPackID).Get(t.Context(), "held", entity)
			require.NoError(t, err)
			assert.True(t, record.IsMatching, "the record was saved")
			if tc.jetStream {
				info := rig.consumerOf(t, testPackID, "in")
				assert.Zero(t, info.NumAckPending)
				assert.Equal(t, seq, info.AckFloor.Stream)
			}
			assert.Equal(t, []actionRun{{"hold", entity}}, rig.script.recorded())
		})
	}
}

// Requirement: rule-processor/"Interrupted work stops the processor's
// input". Once an interruption has stopped the processor's input, each core
// NATS message that still arrives is dropped and counted, and only the first
// drop on the input is logged: the log is not flooded until a restart.
func TestCoreDropsLoggedOnce(t *testing.T) {
	const coreSubject = "rule.core.events"
	rig := newStreamRig(t, []map[string]any{
		streamPort("in", "rule.input.events", defaultTiming), natsInput("core", coreSubject),
	}, nil, scriptRule("only", "only", ""))
	rig.streamInput(t, "in").accept(t.Context(),
		&recordingMsg{metaErr: errors.New("the delivery's metadata cannot be read")})
	awaitFailures(t, rig.p, reasonInterrupted, 1)

	entity := droneID(t)
	for range 2 {
		require.NoError(t, rig.client.Publish(t.Context(), coreSubject, wireMessage(t, levelFor(entity, 5))))
	}
	// Each drop is counted after its log line, if it writes one.
	awaitFailures(t, rig.p, reasonInterrupted, 3)
	var core []logLine
	for _, line := range rig.log.declared(t) {
		if line.Port == "core" {
			core = append(core, line)
		}
	}
	require.Len(t, core, 1, "%+v", core)
	assert.Equal(t, reasonInterrupted, core[0].Reason)
	assert.Empty(t, rig.script.recorded(), "no dropped message was evaluated")
	assert.Equal(t, component.HealthDegraded, rig.p.Health().Status)
}
