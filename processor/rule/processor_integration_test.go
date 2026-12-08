//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/internal/harness/lifecycletest"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/types"
)

// ruleStateStream is the stream that backs RULE_STATE.
const ruleStateStream = natsclient.KVStreamPrefix + graph.BucketRuleState

// onServer builds the rule processor registered by register from raw, on
// client, the way the component manager does (Registry.CreateComponent), and
// initializes it. Its terminal Stop is registered on t's cleanup, under a
// bound, after the client's close was, so it runs first. It is given no
// metrics registry.
func onServer(t *testing.T, client *natsclient.Client, register func(*component.Registry) error, raw string) *Processor {
	t.Helper()
	return onServerWithMetrics(t, client, nil, register, raw)
}

// onServerWithMetrics is onServer with metrics as the component's metrics
// registry, nil for none.
func onServerWithMetrics(t *testing.T, client *natsclient.Client, metrics *metric.MetricsRegistry,
	register func(*component.Registry) error, raw string,
) *Processor {
	t.Helper()
	registry := component.NewRegistry()
	require.NoError(t, register(registry))
	built, err := registry.CreateComponent(processorName, types.ComponentConfig{
		Type: "processor", Name: processorName, Enabled: true, Config: json.RawMessage(raw),
	}, component.Dependencies{NATSClient: client, MetricsRegistry: metrics, PayloadRegistry: testPayloads(t)}, nil)
	require.NoError(t, err)
	p := built.(*Processor)
	require.NoError(t, p.Initialize())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := p.Stop(ctx); err != nil {
			t.Errorf("terminal Stop: %v", err)
		}
	})
	return p
}

// held is what the processor holds, each named once with its identity, so a
// rebuilt executor or tracker reads as a change.
func held(p *Processor) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var names []string
	if p.executor != nil {
		names = append(names, fmt.Sprintf("executor %p", p.executor))
	}
	if p.states != nil {
		names = append(names, fmt.Sprintf("rule state %p", p.states))
	}
	if p.run != nil {
		names = append(names, fmt.Sprintf("message path %p", p.run))
		p.run.mu.Lock()
		for i := range p.run.consumers {
			names = append(names, fmt.Sprintf("consumer %s", p.run.inputs[i].consumer.ConsumerName))
		}
		for _, subscription := range p.run.subscriptions {
			names = append(names, fmt.Sprintf("subscription %p", subscription))
		}
		if p.run.followerDone != nil {
			names = append(names, "entity follower "+readiness.RuleKey(p.packID))
		}
		if p.run.foldingDone != nil {
			names = append(names, "entity coalescer")
		}
		if p.run.timer != nil {
			names = append(names, "cron timer")
		}
		p.run.mu.Unlock()
	}
	return names
}

// suiteOwner is the rule processor as the lifecycle suite's owner.
type suiteOwner struct{ p *Processor }

func (o suiteOwner) Start(ctx context.Context) error { return o.p.Start(ctx) }
func (o suiteOwner) Stop(ctx context.Context) error  { return o.p.Stop(ctx) }
func (o suiteOwner) Observe() lifecycletest.Observation {
	return lifecycletest.Observation{Unresolved: held(o.p)}
}

// streamInfo is the server's view of stream, or nil when it does not exist.
func streamInfo(t *testing.T, client *natsclient.Client, stream string) *jetstream.StreamInfo {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	s, err := js.Stream(t.Context(), stream)
	if errors.Is(err, jetstream.ErrStreamNotFound) {
		return nil
	}
	require.NoError(t, err)
	info, err := s.Info(t.Context())
	require.NoError(t, err)
	return info
}

// disabledPack is a pack of two disabled rules and the default ports.
func disabledPack(t *testing.T) string {
	t.Helper()
	declareTestPredicates()
	return configJSON(t, map[string]any{"inline_rules": []any{
		rawRule(t, entityRule("first", false)), rawRule(t, messageRule("second", false)),
	}})
}

// The lifecycle suite. Every owner is a fresh processor on one client of the
// package's shared server. The must-fail owner's client is closed between
// construction and Start, so Start cannot acquire RULE_STATE; it acquires
// nothing before that, so its cleanup cannot fail. The processor starts once
// (no restart is promised). TestRuleProcessorLifecycleSuiteWithInputs runs
// the suite on a processor reading a jetstream and a nats input.
func TestRuleProcessorLifecycleSuite(t *testing.T) {
	url := shared.Reset(t)
	client := natsfixture.Open(t, url, openClient)
	raw := disabledPack(t)
	factory := func() lifecycletest.Owner { return suiteOwner{onServer(t, client, Register, raw)} }
	mustFail := func() lifecycletest.Owner {
		doomed := natsfixture.Open(t, url, openClient)
		p := onServer(t, doomed, Register, raw)
		require.NoError(t, doomed.Close(t.Context()))
		return suiteOwner{p}
	}
	lifecycletest.Run(t, factory, mustFail, lifecycletest.Promise{})

	// The suite judges what is left after a Stop, so an adapter that named
	// nothing would pass it. This names what a started processor holds and
	// reads the bucket from the server.
	t.Run("StartedOwnerReportsItsHandles", func(t *testing.T) {
		p := onServer(t, client, Register, raw)
		require.NoError(t, p.Start(t.Context()))
		started := held(p)
		require.Len(t, started, 3, "an executor, the rule state and the message path, with no input")
		health := p.Health()
		assert.True(t, health.Healthy)
		assert.Equal(t, component.HealthRunning, health.Status)
		assert.Empty(t, health.LastError, "no stuck state")
		flow := p.DataFlow()
		assert.Zero(t, flow.Messages)
		assert.Zero(t, flow.Bytes)
		assert.True(t, flow.LastActivity.IsZero())

		// The bucket is the catalog's row; nothing watches or consumes it.
		js, err := client.JetStream()
		require.NoError(t, err)
		bucket, err := js.KeyValue(t.Context(), graph.BucketRuleState)
		require.NoError(t, err)
		status, err := bucket.Status(t.Context())
		require.NoError(t, err)
		assert.Equal(t, int64(1), status.History())
		assert.Zero(t, status.TTL())
		assert.Zero(t, streamInfo(t, client, ruleStateStream).State.Consumers)

		require.Error(t, p.Start(t.Context()), "a second Start is refused")
		assert.Equal(t, started, held(p), "and changes nothing")
		require.NoError(t, p.Stop(t.Context()))
		assert.Empty(t, held(p))
		assert.Equal(t, component.HealthStopped, p.Health().Status)
	})
}

// Requirement: rule-processor/"Start acquires the rule-state bucket, builds
// the executor once", scenario "Contracts with no reconciler". Start refuses
// before any I/O: no bucket is created and nothing is held.
func TestStartRefusesContractsWithoutReconciler(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	declareTestPredicates()
	p := onServer(t, client, Register, configJSON(t, map[string]any{
		"inline_rules": reconcilingRule(t), "projection_contracts": reconcileTestContracts(),
	}))

	err := p.Start(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"`+testPackID+`"`)
	assert.Contains(t, err.Error(), "no predicate reconciler")
	assert.Nil(t, streamInfo(t, client, ruleStateStream), "no bucket is created")
	assert.Empty(t, held(p))
	require.NoError(t, p.Stop(t.Context()))
}

// Requirement: rule-processor/"Start acquires the rule-state bucket, builds
// the executor once": an error acquiring the bucket fails Start, which holds
// nothing. The processor's connection closes between construction and Start,
// as when the server goes away during boot.
func TestStartFailsWithoutBucket(t *testing.T) {
	url := shared.Reset(t)
	client := natsfixture.Open(t, url, openClient)
	doomed := natsfixture.Open(t, url, openClient)
	p := onServer(t, doomed, Register, disabledPack(t))
	require.NoError(t, doomed.Close(t.Context()))

	err := p.Start(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), graph.BucketRuleState)
	assert.Empty(t, held(p))
	assert.Equal(t, component.HealthStopped, p.Health().Status)
	assert.Nil(t, streamInfo(t, client, ruleStateStream), "no bucket is created")
	require.NoError(t, p.Stop(t.Context()))
	require.Error(t, p.Start(t.Context()), "a failed Start is not retried")
}

// Requirement: rule-processor/"Start acquires the rule-state bucket, builds
// the executor once": the executor's writers match the pack. Each pack below
// starts only if Start hands the executor exactly the writers its handler set
// needs, which the executor checks: a triple writer exactly with graph
// integration on, the lifecycle manager exactly when one was registered, the
// reconciler exactly when the pack has contracts.
func TestStartBuildsWritersForThePack(t *testing.T) {
	declareTestPredicates()
	tripleRule := rawRule(t, ruleWithAction("writes", `{"type": "add_triple", "subject": "$entity.id",
	  "predicate": "`+declaredPredicate+`", "object": "true"}`))
	for _, tc := range []struct {
		name     string
		register func(*component.Registry) error
		raw      func() string
		bind     bool
	}{
		{name: "no writer but publish and KV", register: Register, raw: func() string { return disabledPack(t) }},
		{name: "graph integration on", register: Register, raw: func() string {
			return configJSON(t, map[string]any{"inline_rules": []any{tripleRule}, "enable_graph_integration": true})
		}},
		{name: "a lifecycle manager", register: func(r *component.Registry) error {
			return RegisterWith(r, Extensions{LifecycleManager: newFakeManager()})
		}, raw: func() string {
			return configJSON(t, map[string]any{"inline_rules": []any{rawRule(t, ruleWithAction("moves", lifecycleTransitionAction))}})
		}},
		{name: "projection contracts", register: Register, bind: true, raw: func() string {
			return configJSON(t, map[string]any{"inline_rules": reconcilingRule(t)})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := natsfixture.Open(t, shared.Reset(t), openClient)
			p := onServer(t, client, tc.register, tc.raw())
			if tc.bind {
				require.NoError(t, p.SetPredicateReconciler(&standInReconciler{}))
			}
			require.NoError(t, p.Start(t.Context()))
			assert.Len(t, held(p), 3, "an executor, the rule state and the message path")
			require.NoError(t, p.Stop(t.Context()))
		})
	}
}

// Requirement: rule-processor/"The rule pack's binding is handed over once,
// before Start", scenario "A reconciler after Start". The call fails, and the
// executor keeps the reconciler it was built with: the pack's reconcile
// action reaches the first reconciler and never the second.
func TestSetPredicateReconciler(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	declareTestPredicates()
	p := onServer(t, client, Register, configJSON(t, map[string]any{
		"inline_rules": reconcilingRule(t), "projection_contracts": reconcileTestContracts(),
	}))
	first, second := &standInReconciler{}, &standInReconciler{}
	require.NoError(t, p.SetPredicateReconciler(first))
	require.NoError(t, p.Start(t.Context()))

	requireRefusal(t, p.SetPredicateReconciler(second), testPackID, "started")

	r := p.set.Load().rules[0]
	require.NoError(t, p.executor.run(t.Context(), r.def.ID, r.onEnter[0],
		&ExecutionContext{EntityID: droneID(t), State: &MatchState{RuleID: r.def.ID, Iteration: 1}}))
	assert.Len(t, first.requests, 1)
	assert.Empty(t, second.requests)
}

// Requirement: rule-processor/"A publish to a stream port's subject is
// acknowledged". A publish action's subject that a jetstream output port's
// subject matches under NATS wildcard rules (`*` one token, `>` one or more)
// goes to its stream and waits for the stream's acknowledgement; any other
// subject goes out as a core NATS message. A stream publish with no stream is
// answered that no stream took it, an answer a core publish never gets, so
// the failure shows the message was not sent as a core message. The actions
// run through the executor Start built. Each message sent counts once in
// semengine_rule_events_published_total{event_type="action_publish"}; a
// failed publish counts nothing (rule-processor/"Metrics are on the injected
// registry, per pack").
func TestPublisherRoutesByPort(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	declareTestPredicates()
	const durable, plain = "rule.alerts.durable", "rule.alerts.plain"
	metrics := metric.NewMetricsRegistry()
	sent := func() float64 { return gathered(t, metrics, eventsPublishedFamily, "event_type")["action_publish"] }
	p := onServerWithMetrics(t, client, metrics, Register, configJSON(t, map[string]any{
		"ports": map[string]any{"outputs": []any{
			map[string]any{"name": "durable", "config": map[string]any{
				"kind": "jetstream", "stream_name": "RULE_ALERTS", "subjects": []string{durable}}},
			map[string]any{"name": "plain", "config": map[string]any{"kind": "nats", "subject": plain}},
			map[string]any{"name": "tasks", "config": map[string]any{
				"kind": "jetstream", "stream_name": "AGENT_TASKS", "subjects": []string{"agent.task.*"}}},
			map[string]any{"name": "audit", "config": map[string]any{
				"kind": "jetstream", "stream_name": "AGENT_AUDIT", "subjects": []string{"agent.audit.>"}}},
			map[string]any{"name": "mixed", "config": map[string]any{
				"kind": "jetstream", "stream_name": "AGENT_MIXED", "subjects": []string{"agent.mixed*"}}},
			map[string]any{"name": "mixed_tail", "config": map[string]any{
				"kind": "jetstream", "stream_name": "AGENT_MIXED_TAIL", "subjects": []string{"agent.mixed*.>"}}},
		}},
		"inline_rules": []any{
			rawRule(t, ruleWithAction("durable", `{"type": "publish", "subject": "`+durable+`"}`)),
			rawRule(t, ruleWithAction("plain", `{"type": "publish", "subject": "`+plain+`"}`)),
			rawRule(t, ruleWithAction("one-token", `{"type": "publish", "subject": "agent.task.coordinator"}`)),
			rawRule(t, ruleWithAction("two-tokens", `{"type": "publish", "subject": "agent.task.coordinator.extra"}`)),
			rawRule(t, ruleWithAction("tail", `{"type": "publish", "subject": "agent.audit.coordinator.started"}`)),
			rawRule(t, ruleWithAction("mixed", `{"type": "publish", "subject": "agent.mixed*"}`)),
			rawRule(t, ruleWithAction("mixed-tail", `{"type": "publish", "subject": "agent.mixed*.x"}`)),
			rawRule(t, ruleWithAction("one-literal-token", `{"type": "publish", "subject": "agent.task.x*y"}`)),
		},
	}))
	require.NoError(t, p.Start(t.Context()))
	publish := func(i int) error {
		r := p.set.Load().rules[i]
		return p.executor.run(t.Context(), r.def.ID, r.onEnter[0], &ExecutionContext{EntityID: droneID(t)})
	}

	// No stream holds the durable subject yet: a stream publish is answered
	// that nothing listens on the subject, and fails (how soon that answer
	// comes is not promised); a core publish needs no listener, and succeeds.
	err := publish(0)
	require.Error(t, err)
	assert.True(t, errs.IsTransient(err), "a failed publish is transient: %v", err)
	assert.Zero(t, sent(), "a failed publish is not counted")
	require.NoError(t, publish(1))
	assert.Equal(t, float64(1), sent())

	// agent.task.* matches agent.task.coordinator, one token for the `*`,
	// and agent.audit.> matches a subject two tokens past its prefix. A
	// token mixing `*` with other text is literal text to NATS, on either
	// side: agent.mixed* matches itself, agent.mixed*.> matches
	// agent.mixed*.x, and agent.task.* matches agent.task.x*y. All go to
	// their absent streams and fail. agent.task.* does not match a subject one token longer, which
	// goes out as a core message.
	for _, i := range []int{2, 4, 5, 6, 7} {
		err := publish(i)
		require.Error(t, err, p.set.Load().rules[i].def.ID)
		assert.True(t, errs.IsTransient(err), "%s: a failed publish is transient: %v", p.set.Load().rules[i].def.ID, err)
		assert.ErrorIs(t, err, jetstream.ErrNoStreamResponse, "%s: sent to a stream, not as a core message",
			p.set.Load().rules[i].def.ID)
	}
	assert.Equal(t, float64(1), sent(), "a failed publish is not counted")
	require.NoError(t, publish(3))
	assert.Equal(t, float64(2), sent())

	js, err := client.JetStream()
	require.NoError(t, err)
	_, err = js.CreateStream(t.Context(), jetstream.StreamConfig{Name: "RULE_ALERTS", Subjects: []string{durable}})
	require.NoError(t, err)
	require.NoError(t, publish(0))
	assert.Equal(t, uint64(1), streamInfo(t, client, "RULE_ALERTS").State.Msgs, "the acknowledged message is stored")
	assert.Equal(t, float64(3), sent())

	received := make(chan []byte, 1)
	sub, err := client.Subscribe(t.Context(), plain, func(_ context.Context, m *nats.Msg) { received <- m.Data })
	require.NoError(t, err)
	defer func() { _ = sub.Unsubscribe() }()
	// The subscription and the publish travel on the processor's one
	// connection, so the server registers the subscription first.
	require.NoError(t, publish(1))
	// go test -timeout is the deadline for the message to arrive.
	assert.NotEmpty(t, <-received)
	assert.Equal(t, float64(4), sent())
}

// Requirement: rule-processor/"Construction loads every rule or refuses" (each
// rules file is read once). The processor keeps the rules construction read:
// a later change to the file, broken here, changes nothing it holds, Start
// included, and a second processor built from the changed file is refused.
func TestRulesFilesReadOnce(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	declareTestPredicates()
	path := writeFile(t, "rules.json", "["+entityRule("snapshot", false)+"]")
	raw := configJSON(t, map[string]any{"rules_files": []string{path}})
	p := onServer(t, client, Register, raw)

	require.NoError(t, os.WriteFile(path, []byte("["+ruleWithAction("snapshot", `{"type": "no_such_type"}`)+"]"), 0o600))
	require.NoError(t, p.Start(t.Context()))
	ids, _ := ruleIDs(p)
	require.Equal(t, []string{"snapshot"}, ids)
	require.Len(t, p.set.Load().rules[0].onEnter, 1)
	require.Equal(t, ActionTypePublish, p.set.Load().rules[0].onEnter[0].Type)

	_, err := build(t, raw)
	requireRefusal(t, err, path+"[0]", "no_such_type")
}

// Requirement: rule-processor/"Stop finishes every accepted message before
// the run context ends", the lifecycle suite with message inputs: each owner
// reads a jetstream input, through the pack's durable consumer, and a nats
// input, with an enabled message rule. A Stop that returns nil has joined and
// released both; the consumer, and its durable claim on the client, are
// free for the next owner.
func TestRuleProcessorLifecycleSuiteWithInputs(t *testing.T) {
	url := shared.Reset(t)
	client := natsfixture.Open(t, url, openClient)
	js, err := client.JetStream()
	require.NoError(t, err)
	createInputStream(t, js)
	declareTestPredicates()
	raw := configJSON(t, map[string]any{
		"ports":        inputs(streamPort("in", "rule.input.events", nil), natsInput("core", "rule.core.events")),
		"inline_rules": []any{rawRule(t, messageRule("reads", true))},
	})
	factory := func() lifecycletest.Owner { return suiteOwner{onServer(t, client, Register, raw)} }
	mustFail := func() lifecycletest.Owner {
		doomed := natsfixture.Open(t, url, openClient)
		p := onServer(t, doomed, Register, raw)
		require.NoError(t, doomed.Close(t.Context()))
		return suiteOwner{p}
	}
	lifecycletest.Run(t, factory, mustFail, lifecycletest.Promise{})

	t.Run("StartedOwnerReportsItsInputs", func(t *testing.T) {
		p := onServer(t, client, Register, raw)
		require.NoError(t, p.Start(t.Context()))
		started := held(p)
		assert.Contains(t, started, "consumer rule-"+testPackID+"-in")
		assert.Len(t, started, 5, "an executor, the rule state, the message path, a consumer and a subscription")
		require.NoError(t, p.Stop(t.Context()))
		assert.Empty(t, held(p))
	})
}

// Requirement: lifecycle-suite/"Each ported component proves its
// failed-cleanup branch". A deploy where a product action is slow and an input
// stream does not exist yet: the first input, a nats one, is bound and accepts
// a message whose action is held, while Start waits for the second input's
// stream. Start's context ends there. Start fails, and its rollback cannot
// finish the held action within its five-second bound, so Start reports both
// failures and keeps exactly what it held when the action began: the
// executor, the rule state, the message path and the core subscription, and
// no consumer, as the stream was never found. Released, the action finishes
// under a live run context, and a later Stop joins it, sees its record saved
// and leaves nothing held.
func TestFailedStartCleanupRetainsExactHandlesForLaterStop(t *testing.T) {
	const coreSubject = "rule.core.events"
	rig := newRig(t)
	p := rig.build(t, testPackID, []map[string]any{
		natsInput("core", coreSubject),
		streamPort("late", "rule.late.events", map[string]any{"stream_name": "RULE_LATE"}),
	}, nil, scriptRule("held", "hold", ""))
	hold := newHold(t)
	rig.script.on("hold", hold.do)

	startCtx, endStart := context.WithCancel(t.Context())
	defer endStart()
	started := make(chan error, 1)
	go func() { started <- p.Start(startCtx) }()

	// held reads the subscription under the lock it is recorded under, after
	// Subscribe returned, so the server has it, and the publish below travels
	// on the processor's own connection after it.
	_, err := probe.Await(t.Context(), func(context.Context) ([]string, error) { return held(p), nil },
		func(names []string) bool {
			return slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(name, "subscription ") })
		})
	require.NoError(t, err)
	entity := droneID(t)
	require.NoError(t, rig.client.Publish(t.Context(), coreSubject, wireMessage(t, levelFor(entity, 5))))
	<-hold.entered
	bound := held(p)
	require.Len(t, bound, 4, "an executor, the rule state, the message path and a subscription: %v", bound)

	// RULE_LATE never exists, and Start's wait for it gives up only after
	// about fifty seconds of lookups, so the end of Start's context is what
	// fails it.
	endStart()
	err = <-started
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled, "the startup failure")
	assert.Contains(t, err.Error(), "input late: stream RULE_LATE", "the startup failure names its input")
	assert.ErrorIs(t, err, context.DeadlineExceeded, "the rollback's failure, at its own bound")
	assert.Contains(t, err.Error(), "drain the message path", "the rollback's failure names what it could not do")
	assert.Equal(t, bound, held(p), "exactly what was held is kept for Stop")
	assert.Equal(t, []actionRun{{"hold", entity}}, rig.script.recorded())

	hold.free()
	require.NoError(t, p.Stop(t.Context()))
	// Stop returned nil after the held action returned.
	require.NoError(t, hold.ctxErr, "the action's run context outlived the failed Start")
	assert.Empty(t, held(p))
	bucket, err := rig.js.KeyValue(t.Context(), graph.BucketRuleState)
	require.NoError(t, err)
	record, err := NewStateTracker(rig.client.NewKVStore(bucket), testPackID).Get(t.Context(), "held", entity)
	require.NoError(t, err)
	assert.True(t, record.IsMatching, "the record was saved")
}
