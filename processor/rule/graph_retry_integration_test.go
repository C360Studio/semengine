//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/lifecycle"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semengine/vocabulary"
)

// droneInput is what a producer sends graph-ingest: an entity and its
// statements.
type droneInput struct {
	ID         string           `json:"entity_id"`
	Statements []message.Triple `json:"statements"`
}

func (d *droneInput) EntityID() string          { return d.ID }
func (d *droneInput) Triples() []message.Triple { return d.Statements }
func (d *droneInput) Validate() error           { return nil }
func (d *droneInput) Schema() message.Type {
	return message.Type{Domain: "test", Category: "drone_input", Version: "v1"}
}

func (d *droneInput) MarshalJSON() ([]byte, error) {
	type fields droneInput
	return json.Marshal((*fields)(d))
}

func (d *droneInput) UnmarshalJSON(data []byte) error {
	type fields droneInput
	return json.Unmarshal(data, (*fields)(d))
}

func registerDroneInput(registry *payloadregistry.Registry) error {
	return registry.Register(&payloadregistry.Registration{
		Domain: "test", Category: "drone_input", Version: "v1", Description: "a drone as its producer sends it",
		Factory: func() any { return &droneInput{} },
	})
}

// flagSubject is where flagRule's first action publishes.
const flagSubject = "rule.out.flag"

// flagRule is a rule on the drones of condition value "seeded" whose on_enter
// publishes to flagSubject and then runs action.
func flagRule(action string) string {
	return fmt.Sprintf(`{"id": "flag", "type": "expression", "entity": {"pattern": %q},
	  "conditions": [{"field": %q, "operator": "eq", "value": "seeded"}],
	  "on_enter": [{"type": "publish", "subject": %q}, %s]}`, testEntityPattern, conditionPredicate, flagSubject, action)
}

// flagsSent counts, by entity, the messages the processor, which publishes on
// client, has sent to sub so far.
func flagsSent(t *testing.T, client *natsclient.Client, sub *nats.Subscription) map[string]int {
	t.Helper()
	require.NoError(t, client.GetConnection().Flush())
	pending, _, err := sub.Pending()
	require.NoError(t, err)
	counts := map[string]int{}
	for range pending {
		msg, err := sub.NextMsgWithContext(t.Context())
		require.NoError(t, err)
		var envelope struct {
			EntityID string `json:"entity_id"`
		}
		require.NoError(t, json.Unmarshal(msg.Data, &envelope))
		counts[envelope.EntityID]++
	}
	return counts
}

// awaitListRun waits until rule's record for key says it matches: the record is
// saved once the rule's list has run.
func awaitListRun(t *testing.T, client *natsclient.Client, rule, key string) {
	t.Helper()
	bucket, err := client.GetKeyValueBucket(t.Context(), graph.BucketRuleState)
	require.NoError(t, err)
	states := NewStateTracker(client.NewKVStore(bucket), testPackID)
	_, err = probe.Await(t.Context(), func(ctx context.Context) (MatchState, error) { return states.Get(ctx, rule, key) },
		func(record MatchState) bool { return record.IsMatching })
	require.NoError(t, err)
}

// Requirement: rule-processor/"A graph request graph-ingest did not take is
// sent again", scenario "graph-ingest restarts alone". The rules run
// throughout; 20 entities wait for graph-ingest when it starts again. Each gets
// the rule's statement, and the publish before it in the list ran once for each.
func TestGraphIngestRestartedAloneLosesNoWrite(t *testing.T) {
	declareTestPredicates()
	for _, action := range []string{"add_triple", "update_triple"} {
		t.Run(action, func(t *testing.T) {
			s := startGraphStack(t, registerDroneInput)
			sent, err := s.client.GetConnection().SubscribeSync(flagSubject)
			require.NoError(t, err)
			defer func() { _ = sent.Unsubscribe() }()
			p := startEntityProcessor(t, s.client, Extensions{}, graphWrites,
				flagRule(fmt.Sprintf(`{"type": %q, "predicate": %q, "object": "raised"}`, action, declaredPredicate)))

			s.stopIngest()
			js, err := s.client.JetStream()
			require.NoError(t, err)
			ids := make([]string, 0, 20)
			for i := range 20 {
				id := drone(fmt.Sprintf("%03d", i))
				ids = append(ids, id)
				_, err := js.Publish(t.Context(), "entity."+id, wireMessage(t, &droneInput{ID: id, Statements: []message.Triple{{
					Subject: id, Predicate: conditionPredicate, Object: "seeded", Source: otherSource, Timestamp: time.Now(), Confidence: 1,
				}}}))
				require.NoError(t, err)
			}
			startGraphIngest(t, s.client, registerDroneInput)

			for _, id := range ids {
				awaitListRun(t, s.client, "flag", id)
			}
			require.NoError(t, p.Stop(t.Context()))
			var missing []string
			once := map[string]int{}
			for _, id := range ids {
				once[id] = 1
				if len(s.statementsOf(t, id, declaredPredicate)) != 1 {
					missing = append(missing, id)
				}
			}
			assert.Empty(t, missing, "%d of %d entities never got the rule's statement", len(missing), len(ids))
			assert.Equal(t, once, flagsSent(t, s.client, sent), "the publish runs once for each entity")
		})
	}
}

// messagePorts are the entity input and a stream input for the messages of
// flagMessageRule.
func messagePorts() map[string]any {
	return map[string]any{"ports": inputs(entityPort("entities", nil),
		streamPort("events", "rule.input.events", map[string]any{"deliver_policy": "all"})), "enable_graph_integration": true}
}

// flagMessageRule is a rule on messages of level 2 and above whose on_enter
// publishes to flagSubject and then runs action.
func flagMessageRule(id, action string) string {
	return fmt.Sprintf(`{"id": %q, "type": "expression", "conditions": [{"field": "$message.level", "operator": "gte", "value": 2}],
	  "on_enter": [{"type": "publish", "subject": %q, "max_iterations": 0}, %s]}`, id, flagSubject, action)
}

// Requirement: rule-processor/"A graph request graph-ingest did not take is
// sent again", scenario "A first graph-writing rule applied live". Start waited
// for nothing, as no rule could write the graph; the first one that can is
// applied and fires while graph-ingest is down.
func TestFirstGraphWriterAppliedLiveKeepsItsWrite(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t)
	js, err := s.client.JetStream()
	require.NoError(t, err)
	createInputStream(t, js)
	log := captureLog(t)
	sent, err := s.client.GetConnection().SubscribeSync(flagSubject)
	require.NoError(t, err)
	defer func() { _ = sent.Unsubscribe() }()
	id := drone("001")
	s.create(t, id)
	s.stopIngest()
	idle := `{"type": "publish", "subject": "rule.out.idle", "max_iterations": 0}`
	p := startEntityProcessor(t, s.client, Extensions{}, messagePorts(),
		fmt.Sprintf(`{"id": "idle", "type": "expression", "entity": {"pattern": %q},
		  "conditions": [{"field": %q, "operator": "eq", "value": "never"}], "on_enter": [%s]}`, testEntityPattern, conditionPredicate, idle),
		flagMessageRule("flag", idle))
	require.NoError(t, p.ApplyRules(append(p.Rules()[:1:1], decoded(t,
		flagMessageRule("flag", fmt.Sprintf(`{"type": "add_triple", "predicate": %q, "object": "raised"}`, declaredPredicate)))...)))
	_, err = js.Publish(t.Context(), "rule.input.events", wireMessage(t, levelFor(id, 5)))
	require.NoError(t, err)
	awaitRefused(t, log)

	startGraphIngest(t, s.client)
	awaitListRun(t, s.client, "flag", id)
	require.NoError(t, p.Stop(t.Context()))
	assert.Len(t, s.statementsOf(t, id, declaredPredicate), 1)
	assert.Equal(t, map[string]int{id: 1}, flagsSent(t, s.client, sent), "the publish runs once")
}

// text is what has been logged so far.
func (l *lockedLog) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// The lines the wait for a graph request logs.
const (
	waitBeganLine  = "they wait and are sent again"
	waitPassedLine = "graph-ingest still does not take"
)

// awaitRefused waits until a rule's request has been refused: the wait's Warn,
// or the action's Error line, follows the refusal.
func awaitRefused(t *testing.T, log *lockedLog) {
	t.Helper()
	_, err := probe.Await(t.Context(), func(context.Context) (string, error) { return log.text(), nil },
		func(text string) bool {
			return strings.Contains(text, waitBeganLine) || strings.Contains(text, `"level":"ERROR"`)
		})
	require.NoError(t, err)
}

// failingMissionWorkflow is ruleMissionWorkflow with a failed phase, which
// lifecycle_fail needs.
func failingMissionWorkflow() lifecycle.Workflow {
	w := ruleMissionWorkflow()
	w.Phases = append(w.Phases, "failed")
	w.Transitions = lifecycle.Transitions{
		"planning": {"flying", "failed"}, "flying": {"completed"}, "completed": {}, "failed": {},
	}
	return w
}

// addTripleAction is a product action that writes the graph with
// Outputs.AddTriple.
type addTripleAction struct{}

func (addTripleAction) Check(Action) error { return nil }

func (addTripleAction) Run(ctx context.Context, _ Action, ec *ExecutionContext, out Outputs) error {
	return out.AddTriple(ctx, ec.EntityID, declaredPredicate, "raised")
}

// streamOnly is a pack with graph integration on, contracts and only the
// stream input for the messages of flagMessageRule.
func streamOnly(contracts []projection.Contract) map[string]any {
	return map[string]any{"enable_graph_integration": true, "projection_contracts": contracts,
		"ports": inputs(streamPort("events", "rule.input.events", map[string]any{"deliver_policy": "all"}))}
}

// Requirement: rule-processor/"Which graph operations wait", scenario "Each
// kind of graph write", and "A call the processor repeats is safe to repeat",
// scenario "The write after a read is refused". A message fires a list of a
// publish and one graph write while graph-ingest is down. Once it is back the
// entity holds the write, made by one revision, and the publish ran once.
func TestEachGraphWriteWaitsForGraphIngest(t *testing.T) {
	declareTestPredicates()
	mission := "c360.platform1.lifecycle.rule.mission.m-1"
	raised := []any{"raised"}
	for _, tc := range []struct {
		name, action string
		id           string // the entity, a drone when empty
		phase        string // the mission's phase before the action
		held         any    // the rules' statement of declaredPredicate before it
		predicate    string // what the action writes
		want         []any
		// answersReads: the write's read is answered, and only the write is
		// refused.
		answersReads bool
		// reachesCap: the list has run before, and its second action is at
		// its cap.
		reachesCap bool
	}{
		{name: "add_triple", action: `{"type": "add_triple", "predicate": "test.alert.active", "object": "raised"}`,
			predicate: declaredPredicate, want: raised},
		{name: "remove_triple", action: `{"type": "remove_triple", "predicate": "test.alert.active"}`,
			held: "old", predicate: declaredPredicate},
		{name: "update_triple", action: `{"type": "update_triple", "predicate": "test.alert.active", "object": "raised"}`,
			held: "old", predicate: declaredPredicate, want: raised},
		{name: "update_triple after an answered read", answersReads: true,
			action: `{"type": "update_triple", "predicate": "test.alert.active", "object": "raised"}`,
			held:   "old", predicate: declaredPredicate, want: raised},
		{name: "reconcile_predicates", action: reconcileAction(reconcilePredicate, "raised"),
			predicate: reconcilePredicate, want: raised},
		{name: "lifecycle_transition", id: mission, phase: "planning",
			action:    `{"type": "lifecycle_transition", "workflow": "rule-mission", "phase": "flying"}`,
			predicate: missionPhasePredicate, want: []any{"flying"}},
		{name: "lifecycle_transition naming no workflow", id: mission, phase: "planning",
			action:    `{"type": "lifecycle_transition", "phase": "flying"}`,
			predicate: missionPhasePredicate, want: []any{"flying"}},
		{name: "lifecycle_transition after an answered read", id: mission, phase: "planning", answersReads: true,
			action:    `{"type": "lifecycle_transition", "workflow": "rule-mission", "phase": "flying"}`,
			predicate: missionPhasePredicate, want: []any{"flying"}},
		{name: "lifecycle_complete", id: mission, phase: "flying",
			action:    `{"type": "lifecycle_complete", "workflow": "rule-mission"}`,
			predicate: missionPhasePredicate, want: []any{"completed"}},
		{name: "lifecycle_fail", id: mission, phase: "planning",
			action:    `{"type": "lifecycle_fail", "workflow": "rule-mission", "reason": "lost"}`,
			predicate: missionPhasePredicate, want: []any{"failed"}},
		{name: "a product action's AddTriple", action: `{"type": "product_add"}`, predicate: declaredPredicate, want: raised},
		{name: "the statement about a reached cap", reachesCap: true,
			action:    `{"type": "publish", "id": "once", "subject": "rule.out.once", "max_iterations": 1}`,
			predicate: vocabulary.RuleActionCapped, want: []any{"flag:once"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := startGraphStack(t, lifecycle.RegisterPayloads)
			log := captureLog(t)
			js, err := s.client.JetStream()
			require.NoError(t, err)
			createInputStream(t, js)
			manager := lifecycle.NewManager(s.client, nil)
			require.NoError(t, manager.Register(failingMissionWorkflow()))
			id := tc.id
			if id == "" {
				id = drone("001")
				s.create(t, id)
			} else {
				require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: id, PhaseF: tc.phase}))
			}
			if tc.held != nil {
				require.NoError(t, s.writer.add(t.Context(), "r1", id, declaredPredicate, tc.held))
			}
			sent, err := s.client.GetConnection().SubscribeSync(flagSubject)
			require.NoError(t, err)
			defer func() { _ = sent.Unsubscribe() }()

			contracts := reconcileTestContracts()
			p := buildEntityProcessor(t, s.client, Extensions{
				LifecycleManager: manager, Handlers: map[string]ActionHandler{"product_add": addTripleAction{}},
			}, streamOnly(contracts), flagMessageRule("flag", tc.action))
			reconciler, err := projection.NewMutationClient(projection.MutationClientConfig{NATS: s.client, Contracts: contracts})
			require.NoError(t, err)
			require.NoError(t, p.SetPredicateReconciler(reconciler))
			require.NoError(t, p.Start(t.Context()))
			send := func(level int) {
				t.Helper()
				_, err := js.Publish(t.Context(), "rule.input.events", wireMessage(t, levelFor(id, level)))
				require.NoError(t, err)
			}
			runs := 1
			if tc.reachesCap {
				runs = 2
				send(5)
				awaitListRun(t, s.client, "flag", id)
				send(1)
				awaitRecord(t, s.client, "flag", id, func(record MatchState) bool { return !record.IsMatching })
			}
			before := s.read(t, id).KVRevision

			s.stopIngest()
			stopReads := func() {}
			if tc.answersReads {
				stopReads = answerStoredReads(t, s.client)
			}
			send(5)
			awaitRefused(t, log)
			stopReads()
			startGraphIngest(t, s.client, lifecycle.RegisterPayloads)
			awaitListRun(t, s.client, "flag", id)
			require.NoError(t, p.Stop(t.Context()))

			var got []any
			for _, statement := range s.statementsOf(t, id, tc.predicate) {
				got = append(got, statement.Object)
			}
			assert.Equal(t, tc.want, got)
			assert.Equal(t, before+1, s.read(t, id).KVRevision, "one write")
			require.NoError(t, s.client.GetConnection().Flush())
			published, _, err := sent.Pending()
			require.NoError(t, err)
			assert.Equal(t, runs, published, "the publish ran again")
			assert.NotContains(t, log.text(), actionFailedMsg)
		})
	}
}

// awaitRecord waits until accept accepts rule's record for key.
func awaitRecord(t *testing.T, client *natsclient.Client, rule, key string, accept func(MatchState) bool) {
	t.Helper()
	bucket, err := client.GetKeyValueBucket(t.Context(), graph.BucketRuleState)
	require.NoError(t, err)
	states := NewStateTracker(client.NewKVStore(bucket), testPackID)
	_, err = probe.Await(t.Context(), func(ctx context.Context) (MatchState, error) { return states.Get(ctx, rule, key) }, accept)
	require.NoError(t, err)
}

// answerStoredReads answers graph-ingest's entity reads from what it stored,
// while nothing answers a mutation, until stop is called.
func answerStoredReads(t *testing.T, client *natsclient.Client) (stop func()) {
	t.Helper()
	bucket, err := client.GetKeyValueBucket(t.Context(), graph.BucketEntityStates)
	require.NoError(t, err)
	sub, err := client.SubscribeForRequests(t.Context(), entityReadSubject(t), func(ctx context.Context, data []byte) ([]byte, error) {
		var request graph.EntityRequest
		if err := json.Unmarshal(data, &request); err != nil {
			return nil, err
		}
		entry, err := bucket.Get(ctx, request.ID)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"entity": json.RawMessage(entry.Value()), "kv_revision": entry.Revision()})
	})
	require.NoError(t, err)
	return func() { require.NoError(t, sub.Unsubscribe()) }
}

// Requirement: rule-processor/"Which graph operations wait", scenario "A lookup
// for a rule's conditions": an entity rule that reads the lifecycle phase is
// evaluated while graph-ingest is down, and fires once when it is back.
func TestLifecycleLookupWaitsForGraphIngest(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t, lifecycle.RegisterPayloads)
	log := captureLog(t)
	manager := lifecycle.NewManager(s.client, nil)
	require.NoError(t, manager.Register(ruleMissionWorkflow()))
	id := "c360.platform1.lifecycle.rule.mission.m-1"
	require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: id, PhaseF: "planning"}))
	sent, err := s.client.GetConnection().SubscribeSync(flagSubject)
	require.NoError(t, err)
	defer func() { _ = sent.Unsubscribe() }()

	s.stopIngest()
	// The rule cannot write the graph, so Start does not wait.
	p := startEntityProcessor(t, s.client, Extensions{LifecycleManager: manager}, nil, fmt.Sprintf(`{"id": "flag", "type": "expression",
	  "entity": {"pattern": "c360.platform1.lifecycle.rule.mission.*"},
	  "conditions": [{"field": "$entity.lifecycle.phase", "operator": "eq", "value": "planning"}],
	  "on_enter": [{"type": "publish", "subject": %q, "max_iterations": 0}]}`, flagSubject))
	awaitRefused(t, log)
	require.NotContains(t, log.text(), `"level":"ERROR"`, "the lookup was given up")
	startGraphIngest(t, s.client, lifecycle.RegisterPayloads)
	awaitListRun(t, s.client, "flag", id)
	require.NoError(t, p.Stop(t.Context()))
	assert.Equal(t, map[string]int{id: 1}, flagsSent(t, s.client, sent))
}

// managerAction is a product action that keeps the lifecycle manager it is
// given.
type managerAction struct{ got chan LifecycleManager }

func (managerAction) Check(Action) error { return nil }

func (a managerAction) Run(_ context.Context, _ Action, ec *ExecutionContext, _ Outputs) error {
	a.got <- ec.Lifecycle
	return nil
}

// Requirement: rule-processor/"Which graph operations wait", scenario "A
// product action asks for its manager": a product that asserts its manager's
// type finds it.
func TestProductActionGetsItsOwnManager(t *testing.T) {
	rig := newEntityRig(t)
	manager := lifecycle.NewManager(rig.client, nil)
	action := managerAction{got: make(chan LifecycleManager, 1)}
	rig.lifecycle, rig.handlers = manager, map[string]ActionHandler{"product_manager": action}
	rig.start(t, fmt.Sprintf(`{"id": "flag", "type": "expression", "entity": {"pattern": %q},
	  "conditions": [{"field": %q, "operator": "gte", "value": 2}],
	  "on_enter": [{"type": "product_manager", "max_iterations": 0}]}`, testEntityPattern, conditionPredicate))
	rig.put(t, drone("001"), 3)
	assert.Same(t, manager, <-action.got)
}

// twoWriteReconciler is a product's reconciler that writes the group and then
// clears otherSource's statements of it, one request each, as the revision of
// the write before allows. between runs after its first write, once.
type twoWriteReconciler struct {
	client  *projection.MutationClient
	between chan func()
}

func (r *twoWriteReconciler) Reconcile(ctx context.Context, request projection.ReconcileMutation) (projection.MutationReceipt, error) {
	receipt, err := r.client.Reconcile(ctx, request)
	if err != nil {
		return receipt, err
	}
	select {
	case between := <-r.between:
		between()
	default:
	}
	request.ExpectedRevision, request.Desired, request.Metadata.Source = receipt.KVRevision, nil, otherSource
	return r.client.Reconcile(ctx, request)
}

// Requirement: rule-processor/"A call the processor repeats is safe to repeat",
// scenario "A product's reconciler that writes twice": graph-ingest goes away
// between its two writes.
func TestReconcilerOfTwoWritesIsRepeated(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t)
	log := captureLog(t)
	js, err := s.client.JetStream()
	require.NoError(t, err)
	createInputStream(t, js)
	contracts := reconcileTestContracts()
	id := drone("001")
	s.create(t, id, message.Triple{Predicate: reconcilePredicate, Object: "theirs"})
	client, err := projection.NewMutationClient(projection.MutationClientConfig{NATS: s.client, Contracts: contracts})
	require.NoError(t, err)
	reconciler := &twoWriteReconciler{client: client, between: make(chan func(), 1)}
	wrote, stopped := make(chan struct{}), make(chan struct{})
	reconciler.between <- func() { close(wrote); <-stopped }

	p := buildEntityProcessor(t, s.client, Extensions{}, streamOnly(contracts), flagMessageRule("flag", reconcileAction(reconcilePredicate, "ours")))
	require.NoError(t, p.SetPredicateReconciler(reconciler))
	require.NoError(t, p.Start(t.Context()))
	_, err = js.Publish(t.Context(), "rule.input.events", wireMessage(t, levelFor(id, 5)))
	require.NoError(t, err)
	<-wrote
	s.stopIngest()
	close(stopped)
	awaitRefused(t, log)
	startGraphIngest(t, s.client)
	awaitListRun(t, s.client, "flag", id)
	require.NoError(t, p.Stop(t.Context()))

	held := s.statementsOf(t, id, reconcilePredicate)
	require.Len(t, held, 1)
	assert.Equal(t, "ours", held[0].Object)
	assert.Equal(t, graph.SourceRule, held[0].Source)
	assert.NotContains(t, log.text(), actionFailedMsg)
}

// Requirement: rule-processor/"A graph request stops waiting when input stops",
// scenario "Stopping during an outage". Stop returns with graph-ingest still
// away: the waiting write fails, counted, and the record is saved.
func TestStopEndsTheWaitForGraphIngest(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t)
	log := captureLog(t)
	id := drone("001")
	s.create(t, id)
	p := startEntityProcessor(t, s.client, Extensions{}, graphWrites,
		fmt.Sprintf(`{"id": "flag", "type": "expression", "entity": {"pattern": %q},
		  "conditions": [{"field": %q, "operator": "eq", "value": "raise"}],
		  "on_enter": [{"type": "add_triple", "predicate": %q, "object": "raised"}]}`,
			testEntityPattern, conditionPredicate, declaredPredicate))
	failures := p.executor.metrics.failures
	s.stopIngest()
	entities, err := s.client.GetKeyValueBucket(t.Context(), graph.BucketEntityStates)
	require.NoError(t, err)
	_, err = entities.Put(t.Context(), id, entityValue(t, id, "raise"))
	require.NoError(t, err)
	awaitRefused(t, log)
	require.NoError(t, p.Stop(t.Context()))

	text := log.text()
	assert.NotContains(t, text, waitPassedLine, "Stop waited until the limit had passed")
	assert.Contains(t, text, actionFailedMsg)
	assert.InDelta(t, 1, testutil.ToFloat64(failures), 0)
	awaitListRun(t, s.client, "flag", id)
	startGraphIngest(t, s.client)
	assert.Empty(t, s.statementsOf(t, id, declaredPredicate))
}

// Requirement: rule-processor/"The wait for a graph request is limited for each
// outage", scenario "A start without graph-ingest": Start has waited its limit
// in vain, so a rule's write does not wait again.
func TestStartGivenUpSendsWritesOnce(t *testing.T) {
	rig := newEntityRig(t)
	p := rig.build(t, nil, map[string]any{"enable_graph_integration": true, "startup_attempts": 2, "startup_interval_ms": 50},
		fmt.Sprintf(`{"id": "flag", "type": "expression", "entity": {"pattern": %q},
		  "conditions": [{"field": %q, "operator": "gte", "value": 2}],
		  "on_enter": [{"type": "add_triple", "predicate": %q, "object": "raised"}]}`,
			testEntityPattern, conditionPredicate, declaredPredicate))
	require.NoError(t, p.Start(t.Context()))
	id := drone("001")
	rig.put(t, id, 3)
	awaitListRun(t, rig.client, "flag", id)
	text := rig.log.text()
	assert.Contains(t, text, actionFailedMsg)
	assert.InDelta(t, 1, testutil.ToFloat64(p.executor.metrics.failures), 0)
	assert.NotContains(t, text, waitBeganLine)
	assert.NotContains(t, text, waitPassedLine)
}

// Requirement: rule-processor/"The wait for a graph request is limited for each
// outage", scenario "A later outage", for each operation the engine sends with
// a client that the composition or the writer holds. The operation is refused
// past the limit: graph-ingest has replied to it, or nothing was sent. Only a
// reply lets the request after it wait again.
func TestEachOperationTellsTheWaitOfItsReply(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t, lifecycle.RegisterPayloads)
	manager := lifecycle.NewManager(s.client, nil)
	require.NoError(t, manager.Register(failingMissionWorkflow()))
	const missions = "c360.platform1.lifecycle.rule.mission."
	planning, done, plain := missions+"m-1", missions+"m-2", missions+"m-3"
	require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: planning, PhaseF: "planning"}))
	require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: done, PhaseF: "completed"}))
	s.create(t, plain) // an entity with no phase
	id, absent := drone("001"), drone("002")
	s.create(t, id, message.Triple{Predicate: declaredPredicate, Object: "theirs"})

	contracts := reconcileTestContracts()
	contracts[0].MessageType = message.Type{Domain: "test", Category: "tower", Version: "v1"}
	reconciler, err := projection.NewMutationClient(projection.MutationClientConfig{NATS: s.client, Contracts: contracts})
	require.NoError(t, err)
	reconcile := func(entityID, group string) func(context.Context, *graphRetry) error {
		return func(ctx context.Context, retry *graphRetry) error {
			out := &ruleOutputs{reconciler: reconciler, retry: retry}
			return out.reconcile(ctx, projection.ReconcileMutation{
				Contract: reconcileContract, Group: group, EntityID: entityID,
				Metadata: projection.MutationMetadata{Source: graph.SourceRule},
			})
		}
	}
	triples := func(op func(context.Context, *tripleWriter) error) func(context.Context, *graphRetry) error {
		return func(ctx context.Context, retry *graphRetry) error {
			writer := *s.writer
			writer.retry = retry
			return op(ctx, &writer)
		}
	}
	workflow := func(op func(context.Context, LifecycleManager) error) func(context.Context, *graphRetry) error {
		return func(ctx context.Context, retry *graphRetry) error { return op(ctx, retryingLifecycle{manager, retry}) }
	}
	lookup := func(entityID string) func(context.Context, *graphRetry) error {
		return workflow(func(ctx context.Context, m LifecycleManager) error {
			_, err := m.LookupByEntityID(ctx, entityID)
			return err
		})
	}
	transition := func(phase string) func(context.Context, *graphRetry) error {
		return workflow(func(ctx context.Context, m LifecycleManager) error {
			return m.TransitionWith(ctx, "rule-mission", planning, phase, lifecycle.TransitionSourceRule, "", nil)
		})
	}

	for _, tc := range []struct {
		name    string
		run     func(context.Context, *graphRetry) error
		says    string
		replied bool
	}{
		{"an add to an entity that is not there", triples(func(ctx context.Context, w *tripleWriter) error {
			return w.add(ctx, "r1", absent, declaredPredicate, "on")
		}), "not found", true},
		{"an update of an entity that is not there", triples(func(ctx context.Context, w *tripleWriter) error {
			return w.replace(ctx, "r1", absent, declaredPredicate, "on")
		}), "not found", true},
		{"a remove of another source's statement", triples(func(ctx context.Context, w *tripleWriter) error {
			return w.remove(ctx, "r1", id, declaredPredicate)
		}), "holds no rule statement", true},
		{"a remove of an undeclared predicate", triples(func(ctx context.Context, w *tripleWriter) error {
			return w.remove(ctx, "r1", id, "not.declared.here")
		}), "not.declared.here", false},
		{"a reconcile of an entity outside its contract", reconcile(id, reconcileGroup), "does not match contract", true},
		{"a reconcile of an unknown group", reconcile(id, "none"), "is not reconcile mode", false},
		{"a lookup of an entity with no phase", lookup(plain), "not lifecycle-managed", true},
		{"a lookup of an entity of no workflow", lookup(id), "no registered EntityIDPattern matches", false},
		{"a transition the workflow does not have", transition("completed"), "not a declared edge", true},
		{"a transition to an unknown phase", transition("lost"), "not declared in transitions table", false},
		{"the completion of a finished mission", workflow(func(ctx context.Context, m LifecycleManager) error {
			return m.Complete(ctx, "rule-mission", done)
		}), "terminal", true},
		{"the failure of a finished mission", workflow(func(ctx context.Context, m LifecycleManager) error {
			return m.Fail(ctx, "rule-mission", done, "lost")
		}), "terminal", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			retry := &graphRetry{packID: testPackID, limit: 2 * graphProbeInterval}
			retry.giveUp()
			require.ErrorContains(t, tc.run(t.Context(), retry), tc.says)

			sends := 0
			require.ErrorIs(t, retry.do(t.Context(), func() error { sends++; return nats.ErrNoResponders }), nats.ErrNoResponders)
			assert.Equal(t, tc.replied, sends > 1, "sent %d times", sends)
		})
	}
}

// Requirement: rule-processor/"The wait for a graph request is limited for each
// outage", scenario "A later outage", when an operation's read is answered and
// its write then finds no responder: the reply ended the outage before, so the
// write waits, though every request was sent once until then.
func TestWriteNotTakenAfterAnAnsweredReadWaits(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t, lifecycle.RegisterPayloads)
	manager := lifecycle.NewManager(s.client, nil)
	require.NoError(t, manager.Register(failingMissionWorkflow()))
	const missions = "c360.platform1.lifecycle.rule.mission."
	planning, flying := missions+"m-1", missions+"m-2"
	require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: planning, PhaseF: "planning"}))
	require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: flying, PhaseF: "flying"}))
	id := drone("001")
	s.create(t, id)
	reconciler, err := projection.NewMutationClient(projection.MutationClientConfig{NATS: s.client, Contracts: reconcileTestContracts()})
	require.NoError(t, err)
	s.stopIngest()
	defer answerStoredReads(t, s.client)()

	for name, run := range map[string]func(context.Context, *graphRetry) error{
		"reconcile": func(ctx context.Context, retry *graphRetry) error {
			out := &ruleOutputs{reconciler: reconciler, retry: retry}
			return out.reconcile(ctx, projection.ReconcileMutation{
				Contract: reconcileContract, Group: reconcileGroup, EntityID: id,
				Metadata: projection.MutationMetadata{Source: graph.SourceRule},
			})
		},
		"transition": func(ctx context.Context, retry *graphRetry) error {
			return retryingLifecycle{manager, retry}.TransitionWith(ctx, "rule-mission", planning, "flying",
				lifecycle.TransitionSourceRule, "", nil)
		},
		"complete": func(ctx context.Context, retry *graphRetry) error {
			return retryingLifecycle{manager, retry}.Complete(ctx, "rule-mission", flying)
		},
	} {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			retry := &graphRetry{packID: testPackID, limit: 2 * graphProbeInterval}
			retry.giveUp()
			require.ErrorIs(t, run(t.Context(), retry), nats.ErrNoResponders)
			assert.Equal(t, 1, strings.Count(log.text(), waitBeganLine), "one outage: %s", log.text())
		})
	}
}
