//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/internal/revcoalesce"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/errs"
)

// oneWaiting is how Health names one waiting entity update.
const oneWaiting = "1 unresolved failures: exhausted 1"

// errLifecycleDown is a lifecycle lookup failure classified transient, as while the store
// restarts.
func errLifecycleDown() error {
	return errs.WrapTransient(errors.New("the lifecycle store is unavailable"), "test", "LookupByEntityID", "lookup")
}

// failWhile scripts id's lookups to fail transiently while failing is set, except the first
// skip lookups.
func failWhile(lookups *scriptedLookups, id string, skip int, failing *atomic.Bool) {
	lookups.on(id, func(_ context.Context, n int) error {
		if n > skip && failing.Load() {
			return errLifecycleDown()
		}
		return nil
	})
}

// awaitEntityFailures waits until the processor has counted n entity failures for reason.
func awaitEntityFailures(t *testing.T, p *Processor, reason string, n float64) {
	t.Helper()
	_, err := probe.Await(t.Context(), func(context.Context) (float64, error) { return entityFailures(p, reason), nil },
		func(got float64) bool { return got >= n })
	require.NoError(t, err, "%s was never counted %v times", reason, n)
}

// awaitEnvelope reads the envelopes the pack writes to GRAPH_STATUS until one satisfies ok, and
// returns it. Each envelope is a write the test receives, so the wait is on the pack's publish.
func awaitEnvelope(t *testing.T, rig *entityRig, ok func(graph.IndexStatusResponse) bool) graph.IndexStatusResponse {
	t.Helper()
	key := readiness.RuleKey(testPackID)
	reader, err := kvcatalog.OpenCatalogReader(t.Context(), rig.client, graph.BucketGraphStatus)
	require.NoError(t, err)
	watch, err := reader.Watch(t.Context(), key)
	require.NoError(t, err)
	defer func() { _ = watch.Stop() }()
	for entry := range watch.Updates() {
		if entry == nil {
			continue
		}
		var status graph.IndexStatusResponse
		require.NoError(t, json.Unmarshal(entry.Value(), &status), "envelope at %s", key)
		if ok(status) {
			return status
		}
	}
	t.Fatalf("the watch of %s/%s closed before a matching envelope", graph.BucketGraphStatus, key)
	return graph.IndexStatusResponse{}
}

// waitingEnvelope says whether an envelope reports one waiting update.
func waitingEnvelope(s graph.IndexStatusResponse) bool {
	return s.FailedCount == 1 && s.FailedReasons[reasonExhausted] == 1 && s.State == graph.IndexStateDegraded
}

// clearEnvelope says whether an envelope reports nothing failed, with every revision up to rev
// complete.
func clearEnvelope(rev uint64) func(graph.IndexStatusResponse) bool {
	return func(s graph.IndexStatusResponse) bool {
		return s.FailedCount == 0 && s.State == graph.IndexStateReady && s.IndexedRevision >= rev
	}
}

// requireWaiting requires Health and the envelope to report one waiting update.
func requireWaiting(t *testing.T, rig *entityRig) graph.IndexStatusResponse {
	t.Helper()
	health := rig.p.Health()
	require.False(t, health.Healthy, "%+v", health)
	require.Contains(t, health.LastError, oneWaiting)
	return awaitEnvelope(t, rig, waitingEnvelope)
}

// requireClear requires Health and the envelope to report nothing waiting, with rev complete.
func requireClear(t *testing.T, rig *entityRig, rev uint64) {
	t.Helper()
	health := rig.p.Health()
	assert.True(t, health.Healthy, "%+v", health)
	awaitEnvelope(t, rig, clearEnvelope(rev))
}

// Requirement: rule-processor/"An update whose retries ran out waits", scenario "A read that
// fails through an outage". Every read of the entity fails: once its tries ran out the update
// waits, unevaluated and incomplete, and Health and the envelope say so; once reads succeed
// again its rule enters with no new write.
func TestExhaustedReadEvaluatedAgain(t *testing.T) {
	rig := newEntityRig(t)
	rig.start(t, entityLevelRule("x", testEntityPattern, map[string]string{"on_enter": "enter"}))
	id := drone("001")
	restore := rig.failGets(t, id, nil)
	rev := rig.put(t, id, 3)
	awaitEntityFailures(t, rig.p, reasonExhausted, 1)

	requireWaiting(t, rig)
	assert.Less(t, rig.follower(t).Indexed(), rev, "the waiting revision is complete")
	assert.Empty(t, rig.script.recorded())
	assert.Empty(t, rig.records(t))

	restore()
	rig.awaitIndexed(t, rev)
	assert.Equal(t, []actionRun{{"enter", id}}, rig.script.recorded())
	assert.Equal(t, []string{testPackID + ".x." + id}, rig.records(t))
	requireClear(t, rig, rev)
	assert.Equal(t, map[string]float64{reasonExhausted: 1}, entityFailuresCounted(rig.p))
}

// recoveryRules are two entity rules with recovery lists, a before b.
func recoveryRules() []string {
	return []string{
		entityLevelRule("a", testEntityPattern,
			map[string]string{"on_recovery": "recover-a", "while_true": "while-a", "on_exit": "exit-a"}),
		entityLevelRule("b", testEntityPattern,
			map[string]string{"on_recovery": "recover-b", "while_true": "while-b", "on_exit": "exit-b"}),
	}
}

// startOwingRecovery starts a pack over one entity both recoveryRules hold saved matches for,
// whose lookups fail transiently after the first while failing is set: at bootstrap a recovers
// and b's tries run out. It returns the entity and its revision once b's failure is counted.
func startOwingRecovery(t *testing.T, rig *entityRig, failing *atomic.Bool) (string, uint64) {
	t.Helper()
	lookups := newScriptedLookups()
	rig.lifecycle = lookups
	id := drone("007")
	rev := rig.put(t, id, 3)
	rig.seedMatch(t, "a", id, rev)
	rig.seedMatch(t, "b", id, rev)
	failing.Store(true)
	failWhile(lookups, id, 1, failing)
	rig.start(t, recoveryRules()...)
	awaitEntityFailures(t, rig.p, reasonExhausted, 1)
	require.Equal(t, []actionRun{{"recover-a", id}}, rig.script.recorded())
	return id, rev
}

// Requirement: rule-processor/"A retry repeats only what is owed", scenario "One rule of a
// bootstrap update runs out". At bootstrap a recovers and b's lookups fail: the update waits and
// bootstrap is not complete; once lookups succeed only b is evaluated again, so each recovery
// list runs once.
func TestExhaustedRuleEvaluatedAgain(t *testing.T) {
	rig := newEntityRig(t)
	var failing atomic.Bool
	id, rev := startOwingRecovery(t, rig, &failing)

	status := requireWaiting(t, rig)
	assert.False(t, status.BootstrapComplete, "bootstrap completed while a recovery is owed")

	failing.Store(false)
	awaitBootstrap(t, rig.client, readiness.RuleKey(testPackID))
	assert.Equal(t, []actionRun{{"recover-a", id}, {"recover-b", id}}, rig.script.recorded())
	assert.Len(t, rig.records(t), 2)
	requireClear(t, rig, rev)
	assert.Equal(t, map[string]float64{reasonExhausted: 1}, entityFailuresCounted(rig.p))
}

// Requirement: rule-processor/"Bootstrap recovery follows its key", scenario "A later write while
// a recovery is owed". b owes its recovery when a still-matching write arrives, whose evaluation
// fails too; once lookups succeed, b recovers on the later value in place of its while_true, a
// runs while_true and does not recover again, and bootstrap completes only then.
func TestOwedRecoveryFollowsLaterWrite(t *testing.T) {
	rig := newEntityRig(t)
	var failing atomic.Bool
	id, _ := startOwingRecovery(t, rig, &failing)

	later := rig.put(t, id, 4)
	// The later write's job counts its update once its rules ran out too.
	awaitEntityUpdates(t, rig.p, 2)
	status := requireWaiting(t, rig)
	assert.False(t, status.BootstrapComplete, "bootstrap completed while a recovery is owed")
	assert.Equal(t, []actionRun{{"recover-a", id}}, rig.script.recorded())

	failing.Store(false)
	awaitBootstrap(t, rig.client, readiness.RuleKey(testPackID))
	rig.awaitIndexed(t, later)
	assert.Equal(t, []actionRun{{"recover-a", id}, {"while-a", id}, {"recover-b", id}}, rig.script.recorded())
	requireClear(t, rig, later)
	assert.Equal(t, map[string]float64{reasonExhausted: 1}, entityFailuresCounted(rig.p),
		"the failures while the key already waited are not counted again")
}

// Requirement: rule-processor/"Bootstrap recovery follows its key", scenario "A tombstone while a
// recovery is owed". b owes its recovery when the entity is deleted: both rules exit, b never
// recovers, no record remains and bootstrap completes, with lookups still failing.
func TestOwedRecoveryEndsAtTombstone(t *testing.T) {
	rig := newEntityRig(t)
	var failing atomic.Bool
	id, _ := startOwingRecovery(t, rig, &failing)
	status := requireWaiting(t, rig)
	assert.False(t, status.BootstrapComplete, "bootstrap completed while a recovery is owed")

	deleted := rig.del(t, id)
	awaitBootstrap(t, rig.client, readiness.RuleKey(testPackID))
	rig.awaitIndexed(t, deleted)
	assert.Equal(t, []actionRun{{"recover-a", id}, {"exit-a", id}, {"exit-b", id}}, rig.script.recorded())
	assert.Empty(t, rig.records(t))
	requireClear(t, rig, deleted)
}

// Requirement: rule-processor/"An update whose retries ran out waits", scenario "A recreate
// behind a waiting delete". The rule's record cannot be read when its entity is deleted: the
// delete waits with the record kept, and the entity's recreation waits behind it. Once reads
// succeed the delete exits and clears the record, then the recreated entity enters afresh.
func TestExhaustedDeleteEvaluatedAgain(t *testing.T) {
	rig := newEntityRig(t)
	rig.start(t, entityLevelRule("x", testEntityPattern, map[string]string{"on_enter": "enter", "on_exit": "exit"}))
	id := drone("001")
	rig.awaitIndexed(t, rig.put(t, id, 3))
	record := testPackID + ".x." + id
	require.Equal(t, []string{record}, rig.records(t))

	restore := rig.failBucketGets(t, graph.BucketRuleState, record, nil)
	deleted := rig.del(t, id)
	awaitEntityFailures(t, rig.p, reasonExhausted, 1)
	requireWaiting(t, rig)
	assert.Less(t, rig.follower(t).Indexed(), deleted)
	assert.Equal(t, []string{record}, rig.records(t), "the waiting delete cleared the record its exit needs")

	recreated := rig.put(t, id, 3)
	restore()
	rig.awaitIndexed(t, recreated)
	assert.Equal(t, []actionRun{{"enter", id}, {"exit", id}, {"enter", id}}, rig.script.recorded())
	assert.Equal(t, []string{record}, rig.records(t))
	requireClear(t, rig, recreated)
	assert.Equal(t, map[string]float64{reasonExhausted: 1}, entityFailuresCounted(rig.p))
}

// moveRuleState points RULE_STATE's stream at other subjects, so every write and listing of the
// bucket fails while the records already stored stay; the returned func points it back.
func moveRuleState(ctx context.Context, rig *entityRig) (back func(context.Context) error, err error) {
	stream, err := rig.js.Stream(ctx, ruleStateStream)
	if err != nil {
		return nil, err
	}
	cfg := stream.CachedInfo().Config
	subjects := cfg.Subjects
	cfg.Subjects = []string{"moved." + graph.BucketRuleState + ".>"}
	if _, err := rig.js.UpdateStream(ctx, cfg); err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		cfg.Subjects = subjects
		_, err := rig.js.UpdateStream(ctx, cfg)
		return err
	}, nil
}

// Requirement: rule-processor/"A retry repeats only what is owed", scenario "A cleanup-only
// retry". When the entity is deleted a exits and saves; b's exit moves RULE_STATE off its
// subjects, so b's save and the cleanup fail while both records stay. The recreated entity
// waits behind the delete. Once the bucket is back the retry deletes the records and runs no
// exit again, then the recreated entity enters afresh and its new records stay.
func TestCleanupOnlyRetry(t *testing.T) {
	rig := newEntityRig(t)
	moved := make(chan func(context.Context) error, 1)
	rig.script.on("exit-b", func(ctx context.Context) error {
		back, err := moveRuleState(ctx, rig)
		if err != nil {
			return err
		}
		moved <- back
		return nil
	})
	rig.start(t,
		entityLevelRule("a", testEntityPattern, map[string]string{"on_enter": "enter-a", "on_exit": "exit-a"}),
		entityLevelRule("b", testEntityPattern, map[string]string{"on_enter": "enter-b", "on_exit": "exit-b"}))
	id := drone("001")
	rig.awaitIndexed(t, rig.put(t, id, 3))
	records := []string{testPackID + ".a." + id, testPackID + ".b." + id}
	require.Equal(t, records, rig.records(t))

	deleted := rig.del(t, id)
	// b's save, then the cleanup.
	awaitEntityFailures(t, rig.p, reasonSave, 2)
	back := <-moved
	requireWaiting(t, rig)
	assert.Less(t, rig.follower(t).Indexed(), deleted)

	// The second save failure, awaited above, is counted once the cleanup has failed. Read what it
	// left before back: until then no delete can land, and after it the processor's retry may
	// delete the records at any moment. A listing fails while the bucket is moved; a read by key
	// does not.
	ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
	defer cancel()
	bucket, err := rig.js.KeyValue(ctx, graph.BucketRuleState)
	require.NoError(t, err)
	for _, record := range records {
		_, err := bucket.Get(ctx, record)
		require.NoError(t, err, "the failed cleanup lost %s", record)
	}

	recreated := rig.put(t, id, 3)
	require.NoError(t, back(t.Context()))
	rig.awaitIndexed(t, recreated)
	assert.Equal(t, []actionRun{
		{"enter-a", id}, {"enter-b", id}, {"exit-a", id}, {"exit-b", id}, {"enter-a", id}, {"enter-b", id},
	}, rig.script.recorded(), "an exit ran again, or the recreated entity did not enter afresh")
	assert.Equal(t, records, rig.records(t))
	requireClear(t, rig, recreated)
	assert.Equal(t, map[string]float64{reasonSave: 2}, entityFailuresCounted(rig.p))
}

// seenRule is an enabled entity rule on the test pattern, matching while test.status.level is 2
// or more, whose on_enter records the level it was given.
func seenRule(id string) string {
	return fmt.Sprintf(`{"id": %q, "type": "expression", "entity": {"pattern": %q},
	  "conditions": [{"field": %q, "operator": "gte", "value": 2}],
	  "on_enter": [{"type": %q, "max_iterations": 0}]}`, id, testEntityPattern, conditionPredicate, seenType)
}

// Requirement: rule-processor/"An update whose retries ran out waits", scenario "A later write
// ends the wait". The update at level 3 waits; with the lane held, a write at level 4 is made
// and lookups succeed again. The later write is evaluated, a retry of the waiting one finds the
// entity newer and evaluates nothing, and the wait ends.
func TestLaterWriteEndsTheWait(t *testing.T) {
	rig := newEntityRig(t)
	lookups := newScriptedLookups()
	rig.lifecycle = lookups
	id := drone("001")
	gated := gateOnLaneOf(t, id)
	var failing atomic.Bool
	failing.Store(true)
	failWhile(lookups, id, 0, &failing)
	held := newHold(t)
	rig.script.on("hold", held.do)
	rig.start(t, seenRule("x"), entityLevelRule("gate", gatePattern, map[string]string{"on_enter": "hold"}))
	rig.put(t, id, 3)
	awaitEntityFailures(t, rig.p, reasonExhausted, 1)
	requireWaiting(t, rig)

	rig.awaitHeld(t, held, rig.put(t, gated, 3))
	later := rig.put(t, id, 4)
	failing.Store(false)
	held.free()
	rig.awaitIndexed(t, later)
	assert.Equal(t, []string{"4"}, rig.seen.seen(), "the waiting write was evaluated")
	requireClear(t, rig, later)
	assert.Equal(t, map[string]float64{reasonExhausted: 1}, entityFailuresCounted(rig.p))
}

// Requirement: rule-processor/"Waiting updates get a retry every five seconds", scenario "A busy
// lane, a later write, then a stop". An update waits; a later write's on_enter holds the lane,
// and a retry pass queues the waiting update behind it. The later write completes the wait, so
// the retry reads nothing and runs nothing. A further update then waits when Stop begins: Stop
// returns, and the next start evaluates it once. The later write is made, and lookups succeed,
// while a gate holds the lane, so a retry the driver queues meanwhile finds the entity newer.
func TestRetryBehindBusyLaneAndStop(t *testing.T) {
	rig := newEntityRig(t)
	lookups := newScriptedLookups()
	rig.lifecycle = lookups
	id := drone("001")
	gated := gateOnLaneOf(t, id)
	var failing atomic.Bool
	failing.Store(true)
	failWhile(lookups, id, 0, &failing)
	gateHeld, held := newHold(t), newHold(t)
	rig.script.on("gate", gateHeld.do)
	rig.script.on("enter", held.do)
	rule := entityLevelRule("x", testEntityPattern, map[string]string{"on_enter": "enter", "while_true": "while"})
	gateRule := entityLevelRule("gate", gatePattern, map[string]string{"on_enter": "gate"})
	rig.start(t, rule, gateRule)
	first := rig.put(t, id, 3)
	awaitEntityFailures(t, rig.p, reasonExhausted, 1)
	requireWaiting(t, rig)

	rig.awaitHeld(t, gateHeld, rig.put(t, gated, 3))
	later := rig.put(t, id, 3)
	failing.Store(false)
	gateHeld.free()
	rig.awaitHeld(t, held, later)
	// The retry pass, made now, queues the waiting update behind the held write on its lane.
	rig.run(t).entity.submitRetries(t.Context(), []revcoalesce.Entry{{Key: id, Revision: first}})
	reads := watchAPI(t, rig.client, "$JS.API.DIRECT.GET."+entityStatesStream+".$KV."+graph.BucketEntityStates+"."+id)
	held.free()
	// A write after the retry: its job runs after the retry on the lane.
	marker := rig.put(t, id, 3)
	rig.awaitIndexed(t, marker)
	assert.Equal(t, 1, reads.count(), "the stale retry read the entity: %v", reads.subjects())
	assert.Equal(t, []actionRun{{"gate", gated}, {"enter", id}, {"while", id}}, rig.script.recorded())
	requireClear(t, rig, marker)

	failing.Store(true)
	pending := rig.put(t, id, 3)
	awaitEntityFailures(t, rig.p, reasonExhausted, 2)
	require.NoError(t, rig.p.Stop(t.Context()))
	assert.Equal(t, []actionRun{{"gate", gated}, {"enter", id}, {"while", id}}, rig.script.recorded())

	failing.Store(false)
	rig.metrics = metric.NewMetricsRegistry()
	rig.start(t, rule, gateRule)
	awaitBootstrap(t, rig.client, readiness.RuleKey(testPackID))
	rig.awaitIndexed(t, pending)
	assert.Equal(t, []actionRun{{"gate", gated}, {"enter", id}, {"while", id}, {"while", id}}, rig.script.recorded(),
		"the next start evaluates the update left waiting once")
}

// Requirement: rule-processor/"A retry repeats only what is owed", scenario "A retry's read runs
// out". a attempts its action but its save is refused (another writer saved the record), and
// b's lookups fail, so the update waits owing b alone. A later retry's three reads of the entity
// all fail; the update keeps owing b alone, so once lookups succeed b enters and a's action does
// not run again for the same snapshot.
func TestRetryReadKeepsOwedRules(t *testing.T) {
	rig := newEntityRig(t)
	id := drone("001")
	other := rig.states(t)
	rig.script.on("conflict", func(ctx context.Context) error {
		// Another writer saves a's record while its action runs, so a's save is refused.
		return other.save(ctx, MatchState{RuleID: "a", EntityKey: id}, 0)
	})
	lookups := newScriptedLookups()
	rig.lifecycle = lookups
	var failing atomic.Bool
	failing.Store(true)
	failWhile(lookups, id, 1, &failing)
	rig.start(t,
		entityLevelRule("a", testEntityPattern, map[string]string{"on_enter": "conflict"}),
		entityLevelRule("b", testEntityPattern, map[string]string{"on_enter": "enter-b"}))
	rev := rig.put(t, id, 3)
	awaitEntityFailures(t, rig.p, reasonExhausted, 1)
	require.Equal(t, []actionRun{{"conflict", id}}, rig.script.recorded())
	require.Equal(t, map[string]float64{reasonConflict: 1, reasonExhausted: 1}, entityFailuresCounted(rig.p))

	// The next retry's reads fail: each of its entityAttempts tries, then the server answers.
	readsFailed := make(chan struct{})
	rig.failGets(t, id, func(n int) bool {
		if n == entityAttempts {
			close(readsFailed)
		}
		return n < entityAttempts
	})
	<-readsFailed
	requireWaiting(t, rig)
	failing.Store(false)
	rig.awaitIndexed(t, rev)
	assert.Equal(t, []actionRun{{"conflict", id}, {"enter-b", id}}, rig.script.recorded(),
		"a rule that attempted its action ran again for the same snapshot")
	assert.Equal(t, []string{testPackID + ".a." + id, testPackID + ".b." + id}, rig.records(t))
	requireClear(t, rig, rev)
	assert.Equal(t, map[string]float64{reasonConflict: 1, reasonExhausted: 1}, entityFailuresCounted(rig.p))
}
