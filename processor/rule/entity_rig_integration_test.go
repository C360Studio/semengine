//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/lifecycle"
)

// gatePattern is the entity pattern of the rules on gates, which no drone rule matches.
const gatePattern = "c360.platform1.robotics.mav1.gate.*"

// drone and gate are entity IDs of the two types the tests' rules watch; tower is one no rule
// watches.
func drone(instance string) string { return "c360.platform1.robotics.mav1.drone." + instance }
func gate(instance string) string  { return "c360.platform1.robotics.mav1.gate." + instance }
func tower(instance string) string { return "c360.platform1.robotics.mav1.tower." + instance }

// laneOf is the lane the keyed pool gives key: FNV-1a over the key, modulo the lane count, as
// its documentation states. It is computed here with the standard library's FNV-1a.
func laneOf(key string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	return h.Sum64() % ruleLanes
}

// gateOnLaneOf returns a gate whose entity ID shares key's lane, so a job of the gate held on
// that lane holds every later job of key behind it.
func gateOnLaneOf(t *testing.T, key string) string {
	t.Helper()
	for n := range 1000 {
		candidate := gate(fmt.Sprintf("g%d", n))
		if laneOf(candidate) == laneOf(key) {
			return candidate
		}
	}
	t.Fatalf("no gate shares the lane of %s", key)
	return ""
}

// entityLevelRule is an enabled entity rule on pattern, matching while test.status.level is 2 or
// more, with each list named in lists (on_enter, on_exit, while_true, on_recovery) running
// one scriptType action labelled as given, uncapped.
func entityLevelRule(id, pattern string, lists map[string]string) string {
	var parts []string
	for _, list := range []string{"on_enter", "on_exit", "while_true", "on_recovery"} {
		if label, ok := lists[list]; ok {
			parts = append(parts, fmt.Sprintf("%q: %s", list, script(label)))
		}
	}
	return fmt.Sprintf(`{"id": %q, "type": "expression", "entity": {"pattern": %q},
	  "conditions": [{"field": %q, "operator": "gte", "value": 2}], %s}`,
		id, pattern, conditionPredicate, strings.Join(parts, ", "))
}

// entityValue is the stored value of entity id whose test.status.level is level, as
// graph-ingest writes it.
func entityValue(t *testing.T, id string, level any) []byte {
	t.Helper()
	now := time.Now()
	data, err := graph.MarshalEntityState(&graph.EntityState{ID: id, UpdatedAt: now, Triples: []message.Triple{{
		Subject: id, Predicate: conditionPredicate, Object: level, Source: "test", Timestamp: now,
	}}})
	require.NoError(t, err)
	return data
}

// seenType is a product action type that records, for each run, the entity's
// test.status.level as the action was given it.
const seenType = "test_seen"

// seenAction is the seenType handler. Safe for concurrent use.
type seenAction struct {
	mu     sync.Mutex
	levels []string
}

func (s *seenAction) Check(Action) error { return nil }

func (s *seenAction) Run(_ context.Context, _ Action, ec *ExecutionContext, _ Outputs) error {
	level := "no entity"
	if ec.Entity != nil {
		if triple := ec.Entity.GetTriple(conditionPredicate); triple != nil {
			level = fmt.Sprint(triple.Object)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.levels = append(s.levels, level)
	return nil
}

func (s *seenAction) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.levels...)
}

// entityRig is a rule processor of pack testPackID following ENTITY_STATES on the package's
// shared server, with the scriptType and seenType action types, and the test writing
// ENTITY_STATES as graph-ingest would.
type entityRig struct {
	client   *natsclient.Client
	js       jetstream.JetStream
	entities jetstream.KeyValue
	script   *scriptAction
	seen     *seenAction
	log      *lockedLog
	metrics  *metric.MetricsRegistry
	// lifecycle is the lifecycle manager the processor is built with, nil for none.
	lifecycle LifecycleManager
	// handlers are product action types the processor is built with beside the rig's own.
	handlers map[string]ActionHandler
	p        *Processor
}

// newEntityRig resets the shared server and creates ENTITY_STATES and RULE_STATE, with no
// processor yet.
func newEntityRig(t *testing.T) *entityRig {
	t.Helper()
	log := captureLog(t)
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	createEntityStates(t, client)
	_, err := kvcatalog.EnsureCatalogBucket(t.Context(), client, graph.BucketRuleState)
	require.NoError(t, err)
	js, err := client.JetStream()
	require.NoError(t, err)
	entities, err := js.KeyValue(t.Context(), graph.BucketEntityStates)
	require.NoError(t, err)
	return &entityRig{client: client, js: js, entities: entities, script: &scriptAction{}, seen: &seenAction{},
		log: log, metrics: metric.NewMetricsRegistry()}
}

// register registers the rule processor with the rig's action types and lifecycle manager.
func (r *entityRig) register(registry *component.Registry) error {
	handlers := map[string]ActionHandler{scriptType: r.script, seenType: r.seen}
	for name, handler := range r.handlers {
		handlers[name] = handler
	}
	return RegisterWith(registry, Extensions{Handlers: handlers, LifecycleManager: r.lifecycle})
}

// build builds, unstarted, the rig's processor with the entity input entities, the given
// other input ports, each key of extra and the inline rules.
func (r *entityRig) build(t *testing.T, ports []map[string]any, extra map[string]any, rules ...string) *Processor {
	t.Helper()
	declareTestPredicates()
	inline := make([]any, 0, len(rules))
	for _, rule := range rules {
		inline = append(inline, rawRule(t, rule))
	}
	all := append([]map[string]any{entityPort("entities", nil)}, ports...)
	cfg := map[string]any{"pack_id": testPackID, "ports": inputs(all...), "inline_rules": inline}
	for key, value := range extra {
		cfg[key] = value
	}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	r.p = onServerWithMetrics(t, r.client, r.metrics, r.register, string(raw))
	return r.p
}

// start builds and starts the rig's processor with only the entity input.
func (r *entityRig) start(t *testing.T, rules ...string) *Processor {
	t.Helper()
	p := r.build(t, nil, nil, rules...)
	require.NoError(t, p.Start(t.Context()))
	return p
}

// put stores id at level and returns the write's revision.
func (r *entityRig) put(t *testing.T, id string, level any) uint64 {
	t.Helper()
	return r.putRaw(t, id, entityValue(t, id, level))
}

// putRaw stores data under id and returns the write's revision.
func (r *entityRig) putRaw(t *testing.T, id string, data []byte) uint64 {
	t.Helper()
	revision, err := r.entities.Put(t.Context(), id, data)
	require.NoError(t, err)
	return revision
}

// del deletes id and returns the delete marker's revision: the stream's last sequence, as only
// the test writes ENTITY_STATES.
func (r *entityRig) del(t *testing.T, id string) uint64 {
	t.Helper()
	require.NoError(t, r.entities.Delete(t.Context(), id))
	return r.lastRevision(t)
}

// purge purges id and returns the purge marker's revision.
func (r *entityRig) purge(t *testing.T, id string) uint64 {
	t.Helper()
	require.NoError(t, r.entities.Purge(t.Context(), id))
	return r.lastRevision(t)
}

// lastRevision is ENTITY_STATES' last revision.
func (r *entityRig) lastRevision(t *testing.T) uint64 {
	t.Helper()
	info := streamInfo(t, r.client, entityStatesStream)
	require.NotNil(t, info)
	return info.State.LastSeq
}

// run is the started processor's run state.
func (r *entityRig) run(t *testing.T) *runState {
	t.Helper()
	r.p.mu.Lock()
	defer r.p.mu.Unlock()
	require.NotNil(t, r.p.run, "the processor has started")
	return r.p.run
}

// follower is the started processor's entity follower.
func (r *entityRig) follower(t *testing.T) *follower.Follower {
	t.Helper()
	run := r.run(t)
	require.NotNil(t, run.entity, "the processor has an entity input")
	return run.entity.follower
}

// awaitIndexed waits until every delivered revision up to rev is complete: the processor
// completes an entry once its rules, actions and saves have run.
func (r *entityRig) awaitIndexed(t *testing.T, rev uint64) {
	t.Helper()
	f := r.follower(t)
	_, err := probe.Await(t.Context(), func(context.Context) (uint64, error) { return f.Indexed(), nil },
		func(indexed uint64) bool { return indexed >= rev })
	require.NoError(t, err, "revision %d never completed", rev)
}

// awaitReplayed waits until the started processor has completed its replay of ENTITY_STATES, so
// every later write is live. It asks the follower itself: the readiness record the pack publishes
// says the same, up to a heartbeat later.
func (r *entityRig) awaitReplayed(t *testing.T) {
	t.Helper()
	f := r.follower(t)
	_, err := probe.Await(t.Context(), func(ctx context.Context) (bool, error) { return true, f.QueryReady(ctx) },
		func(ready bool) bool { return ready })
	require.NoError(t, err, "the replay never completed")
}

// awaitHeld waits until h holds a run, or until rev is complete without it, and requires the
// first: a processor that completes the revision without running the action fails here at
// once rather than at the go test deadline.
func (r *entityRig) awaitHeld(t *testing.T, h *hold, rev uint64) {
	t.Helper()
	f := r.follower(t)
	held, err := probe.Await(t.Context(), func(context.Context) (bool, error) {
		select {
		case <-h.entered:
			return true, nil
		default:
			return false, nil
		}
	}, func(held bool) bool { return held || f.Indexed() >= rev })
	require.NoError(t, err)
	require.True(t, held, "revision %d completed and the held action never ran: %v", rev, r.script.recorded())
}

// states is the pack's record store over RULE_STATE.
func (r *entityRig) states(t *testing.T) *StateTracker {
	t.Helper()
	bucket, err := r.js.KeyValue(t.Context(), graph.BucketRuleState)
	require.NoError(t, err)
	return NewStateTracker(r.client.NewKVStore(bucket), testPackID)
}

// records is every RULE_STATE key, sorted.
func (r *entityRig) records(t *testing.T) []string {
	t.Helper()
	bucket, err := r.js.KeyValue(t.Context(), graph.BucketRuleState)
	require.NoError(t, err)
	return storedKeys(t, bucket)
}

// seedMatch saves rule's record for key as matching at revision, as an earlier run of the
// processor would have.
func (r *entityRig) seedMatch(t *testing.T, rule, key string, revision uint64) {
	t.Helper()
	require.NoError(t, r.states(t).save(t.Context(), MatchState{
		RuleID: rule, EntityKey: key, IsMatching: true, LastTransition: string(transitionEntered),
		SourceRevision: revision, LastChecked: time.Now(), Iteration: 1,
	}, 0))
}

// entityFailures is the processor's count of entity failures for reason.
func entityFailures(p *Processor, reason string) float64 {
	return testutil.ToFloat64(p.metrics.entityFailures.WithLabelValues(p.packID, reason))
}

// awaitEntityUpdates waits until the processor has counted n entity updates: each is counted
// once its job's rules, actions and saves have run.
func awaitEntityUpdates(t *testing.T, p *Processor, n float64) {
	t.Helper()
	_, err := probe.Await(t.Context(), func(context.Context) (float64, error) {
		return testutil.ToFloat64(p.metrics.entityUpdates.WithLabelValues(p.packID)), nil
	}, func(got float64) bool { return got >= n })
	require.NoError(t, err)
}

// entityReasons are every reason of the entity failures counter.
var entityReasons = []string{reasonExhausted, reasonInvalid, reasonConflict, reasonSave, reasonPanic, reasonDamaged,
	reasonNotification}

// entityFailuresCounted is each entity failure reason the processor counted, with its count.
func entityFailuresCounted(p *Processor) map[string]float64 {
	counted := map[string]float64{}
	for _, reason := range entityReasons {
		if n := entityFailures(p, reason); n > 0 {
			counted[reason] = n
		}
	}
	return counted
}

// failGets has every read of key in ENTITY_STATES fail as while the server restarts, for a
// reader bound while direct reads were allowed: direct reads are turned off and a subscriber
// the test owns answers each with no responders. Each answer runs before (when not nil), the
// answer's number from 1 passed; once before returns false the subscriber answers nothing
// more and direct reads are on again, so the server answers. restore turns direct reads on
// and stops the subscriber.
func (r *entityRig) failGets(t *testing.T, key string, before func(n int) bool) (restore func()) {
	t.Helper()
	return r.failBucketGets(t, graph.BucketEntityStates, key, before)
}

// failBucketGets is failGets for key in bucket, whose reader was bound while direct reads were
// allowed.
func (r *entityRig) failBucketGets(t *testing.T, bucket, key string, before func(n int) bool) (restore func()) {
	t.Helper()
	streamName := natsclient.KVStreamPrefix + bucket
	stream, err := r.js.Stream(t.Context(), streamName)
	require.NoError(t, err)
	cfg := stream.CachedInfo().Config
	cfg.AllowDirect = false
	_, err = r.js.UpdateStream(t.Context(), cfg)
	require.NoError(t, err)
	var (
		mu      sync.Mutex
		n       int
		passing bool
	)
	allow := func(ctx context.Context) error {
		cfg.AllowDirect = true
		_, err := r.js.UpdateStream(ctx, cfg)
		return err
	}
	subject := "$JS.API.DIRECT.GET." + streamName + ".$KV." + bucket + "." + key
	subscription, err := r.client.Subscribe(t.Context(), subject, func(ctx context.Context, msg *nats.Msg) {
		mu.Lock()
		defer mu.Unlock()
		if passing {
			return
		}
		n++
		if before != nil && !before(n) {
			passing = true
			// Direct reads are on again before this read is answered, so the next is the server's.
			if err := allow(ctx); err != nil {
				t.Errorf("allow direct reads: %v", err)
			}
		}
		_ = msg.RespondMsg(&nats.Msg{Header: nats.Header{"Status": []string{"503"}}})
	})
	require.NoError(t, err)
	var once sync.Once
	undo := func(ctx context.Context) {
		once.Do(func() {
			if err := subscription.Drain(ctx); err != nil {
				t.Errorf("drain the failing reader: %v", err)
			}
			if err := allow(ctx); err != nil {
				t.Errorf("allow direct reads: %v", err)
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
	return restore
}

// scriptedLookups is a lifecycle manager whose lookups the test scripts per entity: each
// lookup of an entity runs that entity's script with the lookup's number for it from 1, and
// answers its error, or, when the script returns nil or there is none, that the entity is no
// lifecycle participant. It has no workflow and refuses every lifecycle action. Safe for
// concurrent use.
type scriptedLookups struct {
	mu      sync.Mutex
	scripts map[string]func(ctx context.Context, n int) error
	counts  map[string]int
}

func newScriptedLookups() *scriptedLookups {
	return &scriptedLookups{scripts: map[string]func(context.Context, int) error{}, counts: map[string]int{}}
}

// on scripts entityID's lookups.
func (l *scriptedLookups) on(entityID string, script func(ctx context.Context, n int) error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.scripts[entityID] = script
}

// count is how many lookups of entityID were made.
func (l *scriptedLookups) count(entityID string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.counts[entityID]
}

func (l *scriptedLookups) LookupByEntityID(ctx context.Context, entityID string) (lifecycle.Participant, error) {
	l.mu.Lock()
	l.counts[entityID]++
	n, script := l.counts[entityID], l.scripts[entityID]
	l.mu.Unlock()
	if script != nil {
		if err := script(ctx, n); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("%w: %s", lifecycle.ErrEntityNotFound, entityID)
}

func (l *scriptedLookups) GetWorkflowDefinition(workflow string) (lifecycle.WorkflowDef, error) {
	return lifecycle.WorkflowDef{}, fmt.Errorf("%w: %s", lifecycle.ErrWorkflowNotRegistered, workflow)
}

func (l *scriptedLookups) AssertRuleWritable(workflow, _ string) error {
	return fmt.Errorf("%w: %s", lifecycle.ErrWorkflowNotRegistered, workflow)
}

func (l *scriptedLookups) TransitionWith(context.Context, string, string, string, lifecycle.TransitionSource,
	string, func(lifecycle.Participant) error,
) error {
	return errors.New("scriptedLookups moves no participant")
}

func (l *scriptedLookups) Complete(context.Context, string, string) error {
	return errors.New("scriptedLookups moves no participant")
}

func (l *scriptedLookups) Fail(context.Context, string, string, string) error {
	return errors.New("scriptedLookups moves no participant")
}

// apiRequests counts the JetStream API requests on subjects, as the server routes them to a
// subscriber of the test's own: a listing of RULE_STATE creates a consumer on its stream.
type apiRequests struct {
	mu   sync.Mutex
	seen []string
}

// watchAPI subscribes to subjects for the rest of the test.
func watchAPI(t *testing.T, client *natsclient.Client, subjects ...string) *apiRequests {
	t.Helper()
	requests := &apiRequests{}
	for _, subject := range subjects {
		subscription, err := client.Subscribe(t.Context(), subject, func(_ context.Context, msg *nats.Msg) {
			requests.mu.Lock()
			defer requests.mu.Unlock()
			requests.seen = append(requests.seen, msg.Subject)
		})
		require.NoError(t, err)
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := subscription.Drain(ctx); err != nil {
				t.Errorf("drain the API watch: %v", err)
			}
		})
	}
	return requests
}

func (a *apiRequests) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.seen)
}

func (a *apiRequests) subjects() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.seen...)
}

// ruleStateListings are the subjects a consumer on RULE_STATE's stream is created on.
var ruleStateListings = []string{
	"$JS.API.CONSUMER.CREATE." + ruleStateStream, "$JS.API.CONSUMER.CREATE." + ruleStateStream + ".>",
}
