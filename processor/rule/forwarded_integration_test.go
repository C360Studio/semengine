//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/internal/harness/semantictest"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/lifecycle"
)

// These tests run the shapes products rely on through the entity input, each on a real NATS
// server: a product action, the triple and lifecycle actions through a real graph-ingest, a
// rule-event notification, an update_kv on a transition, a firing cap kept per entity, and match
// history kept across a restart.

// taskType is a product action type that publishes, for each run, the entity's ID and its
// test.status.level as JSON to the subject its body names, through the outputs it is given.
const taskType = "test_task"

type taskAction struct{}

func (taskAction) Check(Action) error { return nil }

func (taskAction) Run(ctx context.Context, a Action, ec *ExecutionContext, out Outputs) error {
	level := ""
	if triple := ec.Entity.GetTriple(conditionPredicate); triple != nil {
		level = fmt.Sprint(triple.Object)
	}
	var body struct {
		Subject string `json:"subject"`
	}
	if err := json.Unmarshal(a.Body, &body); err != nil {
		return err
	}
	data, err := json.Marshal(map[string]string{"entity_id": ec.EntityID, "level": level})
	if err != nil {
		return err
	}
	return out.Publish(ctx, body.Subject, data)
}

// A product's action on an entity rule runs with the entity it matched, and what it publishes
// through its outputs reaches the rule's output port.
func TestEntityRuleRunsProductAction(t *testing.T) {
	rig := newEntityRig(t)
	rig.handlers = map[string]ActionHandler{taskType: taskAction{}}
	const subject = "agent.task.test"
	received := subscribeEvents(t, rig.client, subject)
	rig.build(t, nil, map[string]any{"ports": map[string]any{
		"inputs":  []any{entityPort("entities", nil)},
		"outputs": []any{map[string]any{"name": "tasks", "config": map[string]any{"kind": "nats", "subject": subject}}},
	}}, fmt.Sprintf(`{"id": "tasks", "type": "expression", "entity": {"pattern": %q},
	  "conditions": [{"field": %q, "operator": "gte", "value": 2}],
	  "on_enter": [{"type": %q, "subject": %q}]}`, testEntityPattern, conditionPredicate, taskType, subject))
	require.NoError(t, rig.p.Start(t.Context()))
	id := drone("001")
	rig.awaitIndexed(t, rig.put(t, id, 3))

	// The entry completes after its actions, and the processor publishes on the rig's
	// connection, so a marker published now arrives after the task; go test -timeout is the
	// deadline for either to arrive.
	require.NoError(t, rig.client.Publish(t.Context(), subject, []byte("marker")))
	msg := <-received
	require.NotEqual(t, "marker", string(msg.Data), "no task was published")
	assert.JSONEq(t, fmt.Sprintf(`{"entity_id": %q, "level": "3"}`, id), string(msg.Data))
}

// An entity write the rule matches sends one rule-event notification naming the rule, the pack
// and the entity on the rule_events port.
func TestEntityWriteNotifies(t *testing.T) {
	rig := newEntityRig(t)
	const events = "rule.events.entity"
	received := subscribeEvents(t, rig.client, events)
	rig.build(t, nil, map[string]any{"ports": map[string]any{
		"inputs": []any{entityPort("entities", nil)}, "outputs": []any{eventsOutput(events)},
	}}, entityLevelRule("low", testEntityPattern, map[string]string{"on_enter": "enter"}))
	require.NoError(t, rig.p.Start(t.Context()))
	id := drone("001")
	rig.awaitIndexed(t, rig.put(t, id, 3))

	// The notification is sent before the entry completes; go test -timeout is the deadline.
	msg := <-received
	var fields map[string]any
	require.NoError(t, json.Unmarshal(msg.Data, &fields), "a notification, not %q", msg.Data)
	delete(fields, "timestamp")
	assert.Equal(t, map[string]any{"rule_id": "low", "pack_id": testPackID, "entity_id": id, "event_type": "triggered"},
		fields)
}

// A transition condition fires on a change from an allowed earlier value, which the record kept,
// and its update_kv merges into the product's bucket, filling $entity.id and $now. The first
// write only records the earlier value.
func TestEntityTransitionUpdatesKV(t *testing.T) {
	rig := newEntityRig(t)
	_, err := rig.client.CreateKeyValueBucket(t.Context(), jetstream.KeyValueConfig{Bucket: productBucket})
	require.NoError(t, err)
	plans, err := rig.client.GetKeyValueBucket(t.Context(), productBucket)
	require.NoError(t, err)
	_, err = plans.Put(t.Context(), "my-plan", []byte(`{"status": "created", "owner": "alice"}`))
	require.NoError(t, err)
	rig.start(t, fmt.Sprintf(`{"id": "drafting", "type": "expression", "entity": {"pattern": %q},
	  "conditions": [{"field": %q, "operator": "transition", "value": "drafting", "from": ["created", "rejected"]}],
	  "on_enter": [{"type": "update_kv", "bucket": %q, "key": "my-plan", "merge": true,
	    "payload": {"status": "drafting", "drafted_by": "rule_engine", "entity_ref": "$entity.id", "drafted_at": "$now"}}]}`,
		testEntityPattern, conditionPredicate, productBucket))
	id := drone("001")

	rig.awaitIndexed(t, rig.put(t, id, "created"))
	assert.JSONEq(t, `{"status": "created", "owner": "alice"}`, storedDoc(t, rig.client, productBucket, "my-plan"),
		"the first value only records what the transition starts from")

	before := time.Now()
	rig.awaitIndexed(t, rig.put(t, id, "drafting"))
	var plan map[string]any
	require.NoError(t, json.Unmarshal([]byte(storedDoc(t, rig.client, productBucket, "my-plan")), &plan))
	draftedAt, ok := plan["drafted_at"].(string)
	require.True(t, ok, "drafted_at is a string: %v", plan)
	at, err := time.Parse(time.RFC3339, draftedAt)
	require.NoError(t, err)
	assert.False(t, at.Before(before.Truncate(time.Second)), "drafted_at %s is the firing's time", draftedAt)
	delete(plan, "drafted_at")
	assert.Equal(t, map[string]any{"status": "drafting", "owner": "alice", "drafted_by": "rule_engine", "entity_ref": id},
		plan, "merged, keeping the stored owner")
}

// An action's firing cap counts per entity: one entity entering five times runs its capped
// on_enter three times, and each of four other entities runs it once.
func TestEntityFiringCapPerEntity(t *testing.T) {
	rig := newEntityRig(t)
	rig.start(t, fmt.Sprintf(`{"id": "retry", "type": "expression", "entity": {"pattern": %q},
	  "conditions": [{"field": %q, "operator": "gte", "value": 2}],
	  "on_enter": [{"type": %q, "label": "retry", "max_iterations": 3}]}`, testEntityPattern, conditionPredicate, scriptType))
	same := drone("000")
	for range 5 {
		rig.awaitIndexed(t, rig.put(t, same, 3))
		rig.awaitIndexed(t, rig.put(t, same, 0))
	}
	assert.Len(t, rig.script.recorded(), 3, "one entity's re-entries stop at its cap")

	for i := 1; i <= 4; i++ {
		rig.awaitIndexed(t, rig.put(t, drone(fmt.Sprintf("00%d", i)), 3))
	}
	assert.Len(t, rig.script.recorded(), 7, "each other entity starts with its own count")
}

// Match history lives in RULE_STATE: a restarted processor replays the matched entity and runs
// nothing for the revision it already handled, and a later write that stops the match runs the
// exit the saved match calls for.
func TestEntityMatchHistorySurvivesRestart(t *testing.T) {
	rig := newEntityRig(t)
	rule := entityLevelRule("history", testEntityPattern, map[string]string{"on_enter": "enter", "on_exit": "exit"})
	rig.start(t, rule)
	id := drone("001")
	rig.awaitIndexed(t, rig.put(t, id, 3))
	require.NoError(t, rig.p.Stop(t.Context()))

	rig.metrics = metric.NewMetricsRegistry()
	rig.start(t, rule)
	rig.awaitReplayed(t)
	assert.Equal(t, []actionRun{{"enter", id}}, rig.script.recorded(), "the replayed revision ran again")
	rig.awaitIndexed(t, rig.put(t, id, 0))
	assert.Equal(t, []actionRun{{"enter", id}, {"exit", id}}, rig.script.recorded())
}

// startEntityProcessor builds and starts buildEntityProcessor's processor.
func startEntityProcessor(t *testing.T, client *natsclient.Client, ext Extensions, extra map[string]any,
	rules ...string,
) *Processor {
	t.Helper()
	p := buildEntityProcessor(t, client, ext, extra, rules...)
	require.NoError(t, p.Start(t.Context()))
	return p
}

// buildEntityProcessor builds, unstarted, a rule processor of pack testPackID on client with the
// entity input, each key of extra, the given extensions and the inline rules. RULE_STATE is
// created first, as its owner would.
func buildEntityProcessor(t *testing.T, client *natsclient.Client, ext Extensions, extra map[string]any,
	rules ...string,
) *Processor {
	t.Helper()
	_, err := kvcatalog.EnsureCatalogBucket(t.Context(), client, graph.BucketRuleState)
	require.NoError(t, err)
	inline := make([]any, 0, len(rules))
	for _, rule := range rules {
		inline = append(inline, rawRule(t, rule))
	}
	cfg := map[string]any{"pack_id": testPackID, "ports": inputs(entityPort("entities", nil)), "inline_rules": inline}
	for key, value := range extra {
		cfg[key] = value
	}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	return onServerWithMetrics(t, client, metric.NewMetricsRegistry(),
		func(registry *component.Registry) error { return RegisterWith(registry, ext) }, string(raw))
}

// awaitStatements waits until id's statements of predicate, as graph-ingest stored them, hold
// exactly the objects want, in order.
func awaitStatements(t *testing.T, s graphStack, id, predicate string, want ...any) {
	t.Helper()
	expected := append([]any{}, want...)
	_, err := probe.Await(t.Context(), func(context.Context) ([]any, error) {
		var held []any
		for _, statement := range s.statementsOf(t, id, predicate) {
			held = append(held, statement.Object)
		}
		return held, nil
	}, func(held []any) bool { return fmt.Sprint(held) == fmt.Sprint(expected) })
	require.NoError(t, err, "%s never held %v for %s", id, expected, predicate)
}

// Entity rules write triples through graph-ingest and see the writes as later entity updates: one
// rule adds a statement to the entity it matched, and a second rule, matching only once that
// statement is stored, removes it, exiting when the removal is stored.
func TestEntityRuleTripleActions(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t)
	id := semantictest.EntityID(t, "c360", "platform1", "robotics", "mav1", "drone", "201")
	p := startEntityProcessor(t, s.client, Extensions{}, map[string]any{"enable_graph_integration": true},
		fmt.Sprintf(`{"id": "mark", "type": "expression", "entity": {"pattern": %q},
		  "conditions": [{"field": %q, "operator": "eq", "value": "seeded"}],
		  "on_enter": [{"type": "add_triple", "subject": "$entity.id", "predicate": %q, "object": "marked"}]}`,
			testEntityPattern, conditionPredicate, declaredPredicate),
		fmt.Sprintf(`{"id": "unmark", "type": "expression", "entity": {"pattern": %q},
		  "conditions": [{"field": %q, "operator": "eq", "value": "marked"}],
		  "on_enter": [{"type": "remove_triple", "subject": "$entity.id", "predicate": %q}]}`,
			testEntityPattern, declaredPredicate, declaredPredicate))
	s.create(t, id)

	bucket, err := s.client.GetKeyValueBucket(t.Context(), graph.BucketRuleState)
	require.NoError(t, err)
	states := NewStateTracker(s.client.NewKVStore(bucket), testPackID)
	record, err := probe.Await(t.Context(), func(ctx context.Context) (MatchState, error) {
		record, err := states.Get(ctx, "unmark", id)
		if err != nil {
			return MatchState{}, nil
		}
		return record, nil
	}, func(record MatchState) bool { return record.LastTransition == string(transitionExited) })
	require.NoError(t, err, "unmark never entered and exited")
	assert.False(t, record.IsMatching)
	awaitStatements(t, s, id, declaredPredicate)
	marked, err := states.Get(t.Context(), "mark", id)
	require.NoError(t, err)
	assert.True(t, marked.IsMatching, "mark still matches the seeded entity")
	assert.Empty(t, entityFailuresCounted(p))
}

// An entity rule moves a lifecycle participant through a real lifecycle manager: a mission
// created in planning is moved to flying by the rule its planning phase matches.
func TestEntityRuleLifecycleTransition(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t, lifecycle.RegisterPayloads)
	manager := lifecycle.NewManager(s.client, nil)
	require.NoError(t, manager.Register(ruleMissionWorkflow()))
	p := startEntityProcessor(t, s.client, Extensions{LifecycleManager: manager}, nil,
		fmt.Sprintf(`{"id": "launch", "type": "expression", "entity": {"pattern": "c360.platform1.lifecycle.rule.mission.*"},
		  "conditions": [{"field": %q, "operator": "eq", "value": "planning"}],
		  "on_enter": [{"type": "lifecycle_transition", "workflow": "rule-mission", "phase": "flying", "reason": "cleared"}]}`,
			missionPhasePredicate))
	id := "c360.platform1.lifecycle.rule.mission.m-1"
	require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: id, PhaseF: "planning"}))

	awaitStatements(t, s, id, missionPhasePredicate, "flying")
	assert.Empty(t, entityFailuresCounted(p))
}
