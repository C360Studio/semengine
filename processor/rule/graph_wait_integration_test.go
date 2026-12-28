//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/vocabulary"
)

// graphWrites is the configuration of a pack with graph integration on.
var graphWrites = map[string]any{"enable_graph_integration": true}

// pendingStart is a Start running on its own goroutine: done closes once it
// returned err.
type pendingStart struct {
	done chan struct{}
	err  error
}

func startAsync(ctx context.Context, p *Processor) *pendingStart {
	s := &pendingStart{done: make(chan struct{})}
	go func() {
		defer close(s.done)
		s.err = p.Start(ctx)
	}()
	return s
}

func (s *pendingStart) returned() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// requireWaiting fails the test with what when Start has returned. It reads
// err only then: done closes after err is written.
func (s *pendingStart) requireWaiting(t *testing.T, what string) {
	t.Helper()
	if s.returned() {
		t.Fatalf("%s: %v", what, s.err)
	}
}

// awaitUnanswered waits until s is in its wait for graph-ingest and client,
// which nothing else sends on meanwhile, has sent two more messages: a wait
// sends one request at a time, so the first of them ended unanswered. A Start
// that returns instead fails the test.
func (s *pendingStart) awaitUnanswered(t *testing.T, client *natsclient.Client) {
	t.Helper()
	sent := func() uint64 { return client.GetConnection().Stats().OutMsgs }
	waiting := func(context.Context) (bool, error) {
		return framesIn("rule.(*Processor).awaitGraphIngest") != "", nil
	}
	_, err := probe.Await(t.Context(), waiting, func(in bool) bool { return in || s.returned() })
	require.NoError(t, err)
	from := sent()
	_, err = probe.Await(t.Context(), func(context.Context) (uint64, error) { return sent(), nil },
		func(now uint64) bool { return now >= from+2 || s.returned() })
	require.NoError(t, err)
	s.requireWaiting(t, "Start returned with graph-ingest unanswered")
}

// standInIngest answers graph-ingest's entity reads: with the refusal of one
// that has not completed its start, then, once answering is set, that there is
// no such entity.
type standInIngest struct {
	requests  atomic.Int32
	answering atomic.Bool
}

func answerEntityReads(t *testing.T, client *natsclient.Client) *standInIngest {
	t.Helper()
	s := &standInIngest{}
	_, err := client.SubscribeForRequests(t.Context(), entityReadSubject(t), func(context.Context, []byte) ([]byte, error) {
		s.requests.Add(1)
		if !s.answering.Load() {
			return nil, errs.WrapTransient(errs.ErrNotStarted, "Component", "request", "serve the entity read")
		}
		return nil, errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeEntityNotFound, errors.New("not found"))
	})
	require.NoError(t, err)
	return s
}

// Requirement: rule-processor/"A pack that can write the graph waits for
// graph-ingest at Start", scenario "graph-ingest answers later than the rule
// processor starts". While nothing answers, and while graph-ingest refuses
// requests as not started, Start does not return, no rule fires for the stored
// entity or the waiting message, and neither input exists on the server.
func TestStartWaitsForGraphIngest(t *testing.T) {
	rig := newEntityRig(t)
	createInputStream(t, rig.js)
	entity, keyed := drone("001"), drone("002")
	rev := rig.put(t, entity, 3)
	_, err := rig.js.Publish(t.Context(), "rule.input.events", wireMessage(t, levelFor(keyed, 5)))
	require.NoError(t, err)
	p := rig.build(t, []map[string]any{streamPort("events", "rule.input.events", map[string]any{"deliver_policy": "all"})},
		graphWrites, entityLevelRule("on-entity", testEntityPattern, map[string]string{"on_enter": "entity"}),
		scriptRule("on-message", "message", ""))
	requireIdle := func(when string) {
		t.Helper()
		assert.Empty(t, rig.script.recorded(), "%s: a rule fired", when)
		for _, stream := range []string{entityStatesStream, inputStream} {
			assert.Zero(t, streamInfo(t, rig.client, stream).State.Consumers, "%s: an input reads %s", when, stream)
		}
	}

	start := startAsync(t.Context(), p)
	start.awaitUnanswered(t, rig.client)
	requireIdle("no responder")

	ingest := answerEntityReads(t, rig.client)
	_, err = probe.Await(t.Context(), func(context.Context) (int32, error) { return ingest.requests.Load(), nil },
		func(n int32) bool { return n >= 2 || start.returned() })
	require.NoError(t, err)
	start.requireWaiting(t, "Start took the refusal of a graph-ingest that has not started for an answer")
	requireIdle("not started")

	ingest.answering.Store(true)
	<-start.done
	require.NoError(t, start.err)
	rig.awaitIndexed(t, rev)
	_, err = probe.Await(t.Context(), func(context.Context) (int, error) { return len(rig.script.recorded()), nil },
		func(n int) bool { return n >= 2 })
	require.NoError(t, err)
	// Stop finishes what was accepted, so a second firing would be recorded by now.
	require.NoError(t, p.Stop(t.Context()))
	assert.ElementsMatch(t, []actionRun{{"entity", entity}, {"message", keyed}}, rig.script.recorded())
	assert.Zero(t, testutil.ToFloat64(p.metrics.unansweredStarts.WithLabelValues(testPackID)))
}

// Requirement: rule-processor/"Which rules can write the graph", scenario "A
// pack that cannot write the graph": Start asks graph-ingest nothing.
func TestStartWithoutGraphWritesAsksNothing(t *testing.T) {
	const (
		capped   = `[{"type": "publish", "subject": "rule.out.flag"}]`
		uncapped = `[{"type": "publish", "subject": "rule.out.flag", "max_iterations": 0}]`
	)
	onEntity := func(actions string) string {
		return fmt.Sprintf(`{"id": "flag", "type": "expression", "entity": {"pattern": %q},
		  "conditions": [{"field": %q, "operator": "gte", "value": 2}], "on_enter": %s}`,
			testEntityPattern, conditionPredicate, actions)
	}
	for name, tc := range map[string]struct {
		extra map[string]any
		rules []string
	}{
		"integration off": {nil, []string{onEntity(capped)}},
		"no cap":          {graphWrites, []string{onEntity(uncapped)}},
		"a cron rule": {graphWrites, []string{onEntity(uncapped),
			`{"id": "tick", "type": "cron", "schedule": "@every 1h", "actions": ` + capped + `}`}},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newEntityRig(t)
			ingest := answerEntityReads(t, rig.client)
			p := rig.build(t, nil, tc.extra, tc.rules...)
			start := startAsync(t.Context(), p)
			_, err := probe.Await(t.Context(), func(context.Context) (int32, error) { return ingest.requests.Load(), nil },
				func(n int32) bool { return n > 0 || start.returned() })
			require.NoError(t, err)
			ingest.answering.Store(true)
			<-start.done
			require.NoError(t, start.err)
			assert.Zero(t, ingest.requests.Load(), "Start asked graph-ingest")
		})
	}
}

// Requirement: rule-processor/"A pack that can write the graph waits for
// graph-ingest at Start", scenario "A firing cap reached before a restart". The
// rule has run its one permitted action, a publish or an update_kv, when the
// processor restarts over the unchanged entity with graph-ingest down. The
// recovery's skip at the cap writes its statement, once, and the action does
// not run again.
func TestCapReachedBeforeRestartIsWritten(t *testing.T) {
	declareTestPredicates()
	for name, action := range map[string]string{
		"publish":   `{"type": "publish", "id": "once", "subject": "rule.out.flag", "max_iterations": 1}`,
		"update_kv": `{"type": "update_kv", "id": "once", "bucket": "` + productBucket + `", "key": "flag", "payload": {"on": true}, "max_iterations": 1}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := startGraphStack(t)
			_, err := s.client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: productBucket})
			require.NoError(t, err)
			documents, err := s.client.GetKeyValueBucket(t.Context(), productBucket)
			require.NoError(t, err)
			published, err := s.client.GetConnection().SubscribeSync("rule.out.flag")
			require.NoError(t, err)
			// Closing the connection would wait for the messages nothing reads.
			defer func() { _ = published.Unsubscribe() }()
			// runs is how often the action has run: messages received, or the
			// key's revision, which is the bucket's count of writes.
			runs := func() int {
				if name == "update_kv" {
					entry, err := documents.Get(t.Context(), "flag")
					require.NoError(t, err)
					return int(entry.Revision())
				}
				require.NoError(t, s.client.GetConnection().Flush())
				pending, _, err := published.Pending()
				require.NoError(t, err)
				return pending
			}
			id := drone("001")
			s.create(t, id)
			rule := fmt.Sprintf(`{"id": "flag", "type": "expression", "entity": {"pattern": %q}, "rerun_on_recovery": true,
			  "conditions": [{"field": %q, "operator": "eq", "value": "seeded"}], "on_enter": [%s]}`,
				testEntityPattern, conditionPredicate, action)

			first := startEntityProcessor(t, s.client, Extensions{}, graphWrites, rule)
			bucket, err := s.client.GetKeyValueBucket(t.Context(), graph.BucketRuleState)
			require.NoError(t, err)
			states := NewStateTracker(s.client.NewKVStore(bucket), testPackID)
			_, err = probe.Await(t.Context(), func(ctx context.Context) (MatchState, error) { return states.Get(ctx, "flag", id) },
				func(record MatchState) bool { return record.ActionIterations["once"] == 1 })
			require.NoError(t, err, "the action never ran")
			require.NoError(t, first.Stop(t.Context()))
			require.Equal(t, 1, runs())
			require.Empty(t, s.statementsOf(t, id, vocabulary.RuleActionCapped), "nothing was skipped yet")

			s.stopIngest()
			second := buildEntityProcessor(t, s.client, Extensions{}, graphWrites, rule)
			start := startAsync(t.Context(), second)
			start.awaitUnanswered(t, s.client)
			startGraphIngest(t, s.client)
			<-start.done
			require.NoError(t, start.err)
			record, err := probe.Await(t.Context(), func(ctx context.Context) (MatchState, error) { return states.Get(ctx, "flag", id) },
				func(record MatchState) bool { return record.Iteration == 2 })
			require.NoError(t, err, "the recovery never ran")
			assert.Equal(t, []string{"once"}, record.ReportedCaps)
			require.NoError(t, second.Stop(t.Context()))

			statements := s.statementsOf(t, id, vocabulary.RuleActionCapped)
			require.Len(t, statements, 1)
			assert.Equal(t, "flag:once", statements[0].Object)
			assert.Equal(t, 1, runs(), "the capped action ran again")
		})
	}
}

// Requirement: rule-processor/"A pack that can write the graph waits for
// graph-ingest at Start", scenario "A stored rule writes the graph". The pack's
// file rule only publishes; the rule stored for it by an earlier run writes the
// graph. The config manager applies it before the processor starts, so Start
// waits. A second graph-writing rule saved during the wait is held by it too.
func TestStoredGraphWriterMakesStartWait(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t)
	id := drone("001")
	s.create(t, id)
	s.stopIngest()
	seeded := func(rule, action string) string {
		return fmt.Sprintf(`{"id": %q, "type": "expression", "entity": {"pattern": %q},
		  "conditions": [{"field": %q, "operator": "eq", "value": "seeded"}], "on_enter": [%s]}`,
			rule, testEntityPattern, conditionPredicate, action)
	}
	writes := func(object string) string {
		return fmt.Sprintf(`{"type": "add_triple", "predicate": %q, "object": %q}`, declaredPredicate, object)
	}
	storeRules(t, s.client, map[string]string{"flag": seeded("flag", writes("stored"))})
	p := buildEntityProcessor(t, s.client, Extensions{}, graphWrites,
		seeded("flag", `{"type": "publish", "subject": "rule.out.flag", "max_iterations": 0}`))
	m := startRuleConfig(t, s.client, p)

	start := startAsync(t.Context(), p)
	start.awaitUnanswered(t, s.client)
	require.NoError(t, m.SaveRule(t.Context(), "late", decodeTestRule(t, seeded("late", writes("late")))))
	_, err := probe.Await(t.Context(), func(context.Context) (int, error) { return len(p.Rules()), nil },
		func(n int) bool { return n == 2 })
	require.NoError(t, err, "the saved rule never went live")
	start.requireWaiting(t, "Start returned with graph-ingest unanswered")

	startGraphIngest(t, s.client)
	<-start.done
	require.NoError(t, start.err)
	_, err = probe.Await(t.Context(), func(context.Context) (int, error) {
		return len(s.statementsOf(t, id, declaredPredicate)), nil
	}, func(n int) bool { return n >= 2 })
	require.NoError(t, err)
	require.NoError(t, p.Stop(t.Context()))
	var objects []any
	for _, statement := range s.statementsOf(t, id, declaredPredicate) {
		objects = append(objects, statement.Object)
	}
	assert.ElementsMatch(t, []any{"stored", "late"}, objects)
}

// Requirement: rule-processor/"The wait for graph-ingest is limited", scenario
// "graph-ingest never answers": after the pack's startup wait Start succeeds
// with one Warn naming the pack, and its rules are evaluated.
func TestStartGoesOnWithoutGraphIngest(t *testing.T) {
	rig := newEntityRig(t)
	published, err := rig.client.GetConnection().SubscribeSync("rule.out.flag")
	require.NoError(t, err)
	// Closing the connection would wait for the message nothing reads.
	defer func() { _ = published.Unsubscribe() }()
	rev := rig.put(t, drone("001"), 3)
	p := rig.build(t, nil, map[string]any{"enable_graph_integration": true, "startup_attempts": 2, "startup_interval_ms": 150},
		fmt.Sprintf(`{"id": "flag", "type": "expression", "entity": {"pattern": %q},
		  "conditions": [{"field": %q, "operator": "gte", "value": 2}],
		  "on_enter": [{"type": "publish", "subject": "rule.out.flag"}]}`, testEntityPattern, conditionPredicate))

	began := time.Now()
	require.NoError(t, p.Start(t.Context()))
	elapsed := time.Since(began)
	assert.GreaterOrEqual(t, elapsed, 300*time.Millisecond, "Start did not wait startup_attempts x startup_interval_ms")
	// An ignored setting waits the default 15 s; 10 s leaves room for a loaded machine below it.
	assert.Less(t, elapsed, 10*time.Second, "Start waited longer than the configured 300 ms")

	rig.awaitIndexed(t, rev)
	require.NoError(t, rig.client.GetConnection().Flush())
	pending, _, err := published.Pending()
	require.NoError(t, err)
	assert.Equal(t, 1, pending, "the rule fires without graph-ingest")

	rig.log.mu.Lock()
	lines := strings.Split(strings.TrimSpace(rig.log.buf.String()), "\n")
	rig.log.mu.Unlock()
	var warned []map[string]any
	for _, line := range lines {
		var fields map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &fields), "log line %q", line)
		if strings.HasPrefix(fmt.Sprint(fields["msg"]), "rule processor: graph-ingest does not answer") {
			warned = append(warned, fields)
		}
	}
	require.Len(t, warned, 1, "log: %v", lines)
	assert.Equal(t, "WARN", warned[0]["level"])
	assert.Equal(t, testPackID, warned[0]["pack_id"])
	assert.InDelta(t, float64(300*time.Millisecond), warned[0]["limit"], 0)
	assert.Greater(t, warned[0]["waited"], warned[0]["limit"], "the measured time, which the limit is always below")
	assert.InDelta(t, 1, testutil.ToFloat64(p.metrics.unansweredStarts.WithLabelValues(testPackID)), 0)
	exported, err := testutil.GatherAndCount(rig.metrics.PrometheusRegistry(), "semengine_rule_starts_without_graph_ingest_total")
	require.NoError(t, err)
	assert.Equal(t, 1, exported, "the count is on the component's registry")
	assert.Contains(t, warned[0]["error"], "no responders", "the last failure")
}

// Requirement: rule-processor/"The wait for graph-ingest is limited", scenario
// "The start is given up during the wait".
func TestStartGivenUpWaitingForGraphIngest(t *testing.T) {
	rig := newEntityRig(t)
	rig.put(t, drone("001"), 3)
	p := rig.build(t, nil, graphWrites, entityLevelRule("flag", testEntityPattern, map[string]string{"on_enter": "flag"}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	start := startAsync(ctx, p)
	start.awaitUnanswered(t, rig.client)
	cancel()
	<-start.done
	require.Error(t, start.err)
	assert.True(t, errs.IsTransient(start.err), "not classified transient: %v", start.err)
	require.ErrorIs(t, start.err, context.Canceled)
	assert.Contains(t, start.err.Error(), "graph-ingest")
	assert.Zero(t, testutil.ToFloat64(p.metrics.unansweredStarts.WithLabelValues(testPackID)))
	assert.Empty(t, held(p))
	assert.Empty(t, rig.script.recorded())
	assert.Zero(t, streamInfo(t, rig.client, entityStatesStream).State.Consumers)
}
