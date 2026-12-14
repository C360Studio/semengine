//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/internal/revcoalesce"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// Requirement: rule-processor/"An entity update reaches every matching entity rule", scenario
// "A write fires a rule". A write of an entity the rule's pattern and conditions match runs its
// on_enter once, and the record is saved at the write's revision.
func TestEntityRuleFiresOnEntityWrite(t *testing.T) {
	rig := newEntityRig(t)
	rig.start(t, entityLevelRule("fires", testEntityPattern, map[string]string{"on_enter": "enter"}))
	id := drone("001")
	rev := rig.put(t, id, 3)
	rig.awaitIndexed(t, rev)
	assert.Equal(t, []actionRun{{"enter", id}}, rig.script.recorded())
	record, err := rig.states(t).Get(t.Context(), "fires", id)
	require.NoError(t, err)
	assert.True(t, record.IsMatching)
	assert.Equal(t, rev, record.SourceRevision)
}

// Requirement: rule-processor/"Every entity entry is completed once", scenario "Unmatched entries
// and replay". The store holds two entities no rule matches, a tombstone of a third, and one a
// rule matches, in a pack with no message input: the replay completes, so the envelope reports
// the build complete, and by then the matching entity's rule has run and nothing was evaluated
// or saved for the others. A later unmatched write completes too.
func TestUnmatchedEntryCompletes(t *testing.T) {
	rig := newEntityRig(t)
	rig.put(t, tower("001"), 3)
	rig.put(t, tower("002"), 3)
	rig.put(t, tower("003"), 3)
	rig.del(t, tower("003"))
	matched := drone("001")
	matchedRev := rig.put(t, matched, 3)
	rig.start(t, entityLevelRule("only-drones", testEntityPattern, map[string]string{"on_enter": "enter"}))

	// Deliver completes each unmatched entry before it submits the next, so once the matched
	// entity's job has been counted every revision up to it is complete.
	awaitEntityUpdates(t, rig.p, 1)
	require.GreaterOrEqual(t, rig.follower(t).Indexed(), matchedRev, "an unmatched entry was left incomplete")
	status := awaitBootstrap(t, rig.client, readiness.RuleKey(testPackID))
	assert.True(t, status.Ready, "%+v", status)
	assert.Equal(t, []actionRun{{"enter", matched}}, rig.script.recorded())
	assert.Equal(t, []string{testPackID + ".only-drones." + matched}, rig.records(t))

	rig.put(t, tower("004"), 3)
	later := rig.put(t, drone("002"), 3)
	awaitEntityUpdates(t, rig.p, 2)
	assert.GreaterOrEqual(t, rig.follower(t).Indexed(), later, "the later unmatched write was left incomplete")
	assert.Equal(t, []actionRun{{"enter", matched}, {"enter", drone("002")}}, rig.script.recorded())
}

// Requirement: rule-processor/"Every entity entry is completed once", scenario "Unmatched entries
// and replay". While the matching entity's action holds at startup, its revision is not
// complete, so the build is not; once released, the envelope reports the build complete.
func TestEnvelopeCompletesAfterEvaluation(t *testing.T) {
	rig := newEntityRig(t)
	rig.put(t, tower("001"), 3)
	id := drone("001")
	rev := rig.put(t, id, 3)
	held := newHold(t)
	rig.script.on("hold", held.do)
	rig.start(t, entityLevelRule("held", testEntityPattern, map[string]string{"on_enter": "hold"}))
	rig.awaitHeld(t, held, rev)

	assert.Less(t, rig.follower(t).Indexed(), rev, "the held entity's revision is complete before its action returned")
	held.free()
	status := awaitBootstrap(t, rig.client, readiness.RuleKey(testPackID))
	assert.GreaterOrEqual(t, status.IndexedRevision, rev)
	assert.Equal(t, []actionRun{{"hold", id}}, rig.script.recorded())
}

// Requirement: rule-processor/"An entity update reaches every matching entity rule" and "A put
// evaluates only its delivered revision". The job reads the entity when it runs: with the lane
// held, two later writes are made, and only the last one's job evaluates, over the stored
// value; a put whose read finds the key deleted evaluates nothing, and the delete exits. The
// read's errors after a delete and after a purge are recorded at the pinned nats.go.
func TestEntityReadsCurrentState(t *testing.T) {
	t.Run("reads after a delete and after a purge", func(t *testing.T) {
		rig := newEntityRig(t)
		reader, err := kvcatalog.OpenCatalogReader(t.Context(), rig.client, graph.BucketEntityStates)
		require.NoError(t, err)
		deleted, purged := drone("001"), drone("002")
		rig.put(t, deleted, 3)
		rig.del(t, deleted)
		rig.put(t, purged, 3)
		rig.purge(t, purged)
		for name, id := range map[string]string{"delete": deleted, "purge": purged} {
			_, err := reader.Get(t.Context(), id)
			t.Logf("Get after a %s: %T %v", name, err, err)
			assert.ErrorIs(t, err, jetstream.ErrKeyNotFound, "Get after a %s", name)
			assert.True(t, natsclient.IsKVNotFoundError(err), "Get after a %s", name)
		}
	})

	t.Run("a superseded put evaluates nothing", func(t *testing.T) {
		rig := newEntityRig(t)
		held := newHold(t)
		rig.script.on("hold", held.do)
		rig.start(t, `{"id": "current", "type": "expression", "entity": {"pattern": "`+testEntityPattern+`"},
		  "conditions": [{"field": "`+conditionPredicate+`", "operator": "gte", "value": 2}],
		  "on_enter": `+script("hold")+`, "while_true": [{"type": "`+seenType+`", "max_iterations": 0}]}`)
		id := drone("001")
		rig.awaitHeld(t, held, rig.put(t, id, 2))
		rig.put(t, id, 3)
		last := rig.put(t, id, 4)
		held.free()
		rig.awaitIndexed(t, last)
		assert.Equal(t, []string{"4"}, rig.seen.seen(), "one evaluation, over the value stored at its revision")
	})

	t.Run("a put read as deleted evaluates nothing", func(t *testing.T) {
		rig := newEntityRig(t)
		held := newHold(t)
		rig.script.on("hold", held.do)
		rig.start(t, `{"id": "current", "type": "expression", "entity": {"pattern": "`+testEntityPattern+`"},
		  "conditions": [{"field": "`+conditionPredicate+`", "operator": "gte", "value": 2}],
		  "on_enter": `+script("hold")+`, "while_true": [{"type": "`+seenType+`", "max_iterations": 0}],
		  "on_exit": `+script("exit")+`}`)
		id := drone("001")
		rig.awaitHeld(t, held, rig.put(t, id, 2))
		rig.put(t, id, 3)
		gone := rig.del(t, id)
		held.free()
		rig.awaitIndexed(t, gone)
		assert.Empty(t, rig.seen.seen(), "the put read as deleted was evaluated")
		assert.Equal(t, []actionRun{{"hold", id}, {"exit", id}}, rig.script.recorded())
		assert.Empty(t, rig.records(t))
	})
}

// Requirement: rule-processor/"A restart recovers each entity once", scenario "A key replayed
// twice". The follower is stopped and the processor's Deliver is given one key's entry twice
// before the end of the replay, over a saved match and a recovery list: recovery runs once,
// and a later live entry of the key runs while_true.
func TestBootstrapAdmitsOnePerKey(t *testing.T) {
	rig := newEntityRig(t)
	rig.start(t, entityLevelRule("recovers", testEntityPattern, map[string]string{"on_recovery": "recover", "while_true": "while"}))
	run := rig.run(t)
	require.NoError(t, run.stopEntityInput(t.Context()))
	awaitStreamConsumers(t, rig.client, entityStatesStream, 0)

	id := drone("001")
	rev := rig.put(t, id, 3)
	rig.seedMatch(t, "recovers", id, rev)
	run.entity.deliver(t.Context(), follower.Entry{Key: id, Revision: rev, Replay: true})
	run.entity.deliver(t.Context(), follower.Entry{Key: id, Revision: rev, Replay: true})
	// Both replay jobs read the entity at rev before it is written again.
	awaitEntityUpdates(t, rig.p, 2)
	assert.Equal(t, []actionRun{{"recover", id}}, rig.script.recorded())
	live := rig.put(t, id, 3)
	run.entity.deliver(t.Context(), follower.Entry{Key: id, Revision: live})

	awaitEntityUpdates(t, rig.p, 3)
	assert.Equal(t, []actionRun{{"recover", id}, {"while", id}}, rig.script.recorded())
}

// Requirement: rule-processor/"A transient failure is retried alone", scenario "Two rules, one
// transient lookup", and "A transient read is retried before any rule acts", scenario "A read
// that fails once". Rules A and B hold saved matches of one entity at revision 7, with recovery
// lists. At startup the entity's job waits behind a gate on its lane; its first read then fails
// as while the server restarts, with no action run yet; the second read succeeds. B's first
// lifecycle lookup fails transiently, and before it fails the entity is written again, not
// matching: B's second attempt evaluates the snapshot read at 7 and recovers. A and B each
// recover once, and each exits once at the later write.
func TestBootstrapRetryPublishesOnce(t *testing.T) {
	rig := newEntityRig(t)
	lookups := newScriptedLookups()
	rig.lifecycle = lookups
	id := drone("007")
	gated := gateOnLaneOf(t, id)
	for n := range 5 {
		rig.put(t, tower(fmt.Sprintf("t%d", n)), 3)
	}
	rig.put(t, gated, 3)
	require.Equal(t, uint64(7), rig.put(t, id, 3))
	rig.seedMatch(t, "a", id, 7)
	rig.seedMatch(t, "b", id, 7)

	gateEntered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	releaseOnce := func() { once.Do(func() { close(release) }) }
	lookups.on(gated, func(_ context.Context, n int) error {
		if n == 1 {
			close(gateEntered)
			<-release
		}
		return nil
	})
	rewritten := make(chan error, 1)
	notMatching := entityValue(t, id, 1)
	lookups.on(id, func(ctx context.Context, n int) error {
		if n != 2 {
			return nil
		}
		_, err := rig.entities.Put(ctx, id, notMatching)
		rewritten <- err
		return errs.WrapTransient(errors.New("the lifecycle store is unavailable"), "test", "LookupByEntityID", "lookup")
	})
	rig.start(t,
		entityLevelRule("a", testEntityPattern, map[string]string{"on_recovery": "recover-a", "on_exit": "exit-a"}),
		entityLevelRule("b", testEntityPattern, map[string]string{"on_recovery": "recover-b", "on_exit": "exit-b"}),
		entityLevelRule("gate", gatePattern, map[string]string{"on_enter": "gate"}))
	t.Cleanup(releaseOnce)
	<-gateEntered

	var actedAtFailedRead atomic.Int64
	actedAtFailedRead.Store(-1)
	rig.failGets(t, id, func(int) bool {
		actedAtFailedRead.Store(int64(len(rig.script.recorded())))
		return false
	})
	releaseOnce()
	rig.awaitIndexed(t, 7)
	// B's lookup writes the entity again before it fails, inside the job that completes 7.
	select {
	case err := <-rewritten:
		require.NoError(t, err)
	default:
		t.Fatalf("revision 7 completed and B's lookup never failed: %v", rig.script.recorded())
	}
	rig.awaitIndexed(t, 8)

	assert.Equal(t, int64(1), actedAtFailedRead.Load(), "only the gate's action ran before the entity's first read")
	assert.Equal(t, []actionRun{{"gate", gated}, {"recover-a", id}, {"recover-b", id}, {"exit-a", id}, {"exit-b", id}},
		rig.script.recorded())
	assert.Equal(t, 5, lookups.count(id), "A and B at 7, B again, then A and B at 8")
	assert.Empty(t, entityFailuresCounted(rig.p))
}

// Requirement: rule-processor/"A transient failure is retried alone", scenario "A permanent
// failure". A lifecycle lookup that fails with a decode error is not tried again: the rule is
// evaluated once, nothing runs, the failure is counted invalid and nothing is saved.
func TestPermanentLookupNotRetried(t *testing.T) {
	rig := newEntityRig(t)
	lookups := newScriptedLookups()
	rig.lifecycle = lookups
	id := drone("001")
	lookups.on(id, func(context.Context, int) error {
		var participant struct{}
		return errs.WrapInvalid(fmt.Errorf("decode the participant: %w", json.Unmarshal([]byte("{"), &participant)),
			"test", "LookupByEntityID", "decode")
	})
	rig.start(t, entityLevelRule("permanent", testEntityPattern, map[string]string{"on_enter": "enter"}))
	rig.awaitIndexed(t, rig.put(t, id, 3))

	assert.Equal(t, 1, lookups.count(id))
	assert.Empty(t, rig.script.recorded())
	assert.Equal(t, map[string]float64{reasonInvalid: 1}, entityFailuresCounted(rig.p))
	assert.Empty(t, rig.records(t))
}

// Requirement: rule-processor/"A transient failure is retried alone", scenario "Stopping during a
// retry". The rule's lookup fails transiently once Stop has begun, which the lookup waits for by
// the entity watch leaving the stream (Stop stops taking input before it stops the watch): no
// second attempt runs, the failure is counted exhausted, Stop returns nil and nothing is saved.
func TestNoRetryAfterStop(t *testing.T) {
	rig := newEntityRig(t)
	lookups := newScriptedLookups()
	rig.lifecycle = lookups
	id := drone("001")
	stopped := make(chan error, 1)
	lookups.on(id, func(ctx context.Context, n int) error {
		if n == 1 {
			go func() { stopped <- rig.p.Stop(t.Context()) }()
			_, err := probe.Await(ctx, func(ctx context.Context) (int, error) {
				info, err := rig.js.Stream(ctx, entityStatesStream)
				if err != nil {
					return -1, err
				}
				return info.CachedInfo().State.Consumers, nil
			}, func(consumers int) bool { return consumers == 0 })
			if err != nil {
				t.Errorf("the entity watch never left the stream: %v", err)
			}
		}
		return errs.WrapTransient(errors.New("the lifecycle store is unavailable"), "test", "LookupByEntityID", "lookup")
	})
	rig.start(t, entityLevelRule("stopping", testEntityPattern, map[string]string{"on_enter": "enter"}))
	rev := rig.put(t, id, 3)
	f := rig.follower(t)
	_, err := probe.Await(t.Context(), func(context.Context) (bool, error) {
		return lookups.count(id) > 0 || f.Indexed() >= rev, nil
	}, func(done bool) bool { return done })
	require.NoError(t, err)
	require.Positive(t, lookups.count(id), "revision %d completed with no lookup", rev)

	require.NoError(t, <-stopped)
	assert.Equal(t, 1, lookups.count(id), "a second attempt ran after Stop began")
	assert.Empty(t, rig.script.recorded())
	assert.Equal(t, map[string]float64{reasonExhausted: 1}, entityFailuresCounted(rig.p))
	assert.Empty(t, rig.records(t))
}

// Requirement: rule-processor/"A transient failure is retried alone", scenario "Stopping during a
// retry", for a delete. The rule's record read fails transiently once Stop has begun: nothing ran,
// so the delete deletes no record and stays incomplete, and the next start's replay of the
// tombstone runs the rule's on_exit and then clears the record.
func TestStoppedDeleteKeepsRecords(t *testing.T) {
	rig := newEntityRig(t)
	rule := entityLevelRule("x", testEntityPattern, map[string]string{"on_enter": "enter", "on_exit": "exit"})
	rig.start(t, rule)
	id := drone("001")
	rig.awaitIndexed(t, rig.put(t, id, 3))
	require.Equal(t, []string{testPackID + ".x." + id}, rig.records(t))

	stopped := make(chan error, 1)
	restore := rig.failBucketGets(t, graph.BucketRuleState, testPackID+".x."+id, func(n int) bool {
		if n == 1 {
			go func() { stopped <- rig.p.Stop(t.Context()) }()
			// The read is answered once Stop has stopped taking input, which it does before it
			// stops the watch.
			_, err := probe.Await(t.Context(), func(ctx context.Context) (int, error) {
				info, err := rig.js.Stream(ctx, entityStatesStream)
				if err != nil {
					return -1, err
				}
				return info.CachedInfo().State.Consumers, nil
			}, func(consumers int) bool { return consumers == 0 })
			if err != nil {
				t.Errorf("the entity watch never left the stream: %v", err)
			}
		}
		return n == 1
	})
	f := rig.follower(t)
	deleted := rig.del(t, id)
	require.NoError(t, <-stopped)
	assert.Less(t, f.Indexed(), deleted, "the delete completed though its rule never ran")
	assert.Equal(t, []string{testPackID + ".x." + id}, rig.records(t), "the cut-short delete deleted the record")
	assert.Equal(t, map[string]float64{reasonExhausted: 1}, entityFailuresCounted(rig.p))
	restore()

	rig.metrics = metric.NewMetricsRegistry()
	rig.start(t, rule)
	rig.awaitIndexed(t, deleted)
	assert.Equal(t, []actionRun{{"enter", id}, {"exit", id}}, rig.script.recorded(),
		"the replayed tombstone runs the exit the cut-short delete did not")
	assert.Empty(t, rig.records(t))
}

// Requirement: rule-processor/"A deleted entity exits and loses its records", scenario "Delete
// after a match". Two rules hold matching records of an entity; its delete runs each rule's
// on_exit once and leaves no record of the pack for it.
func TestEntityDeleteExitsAndClearsRecords(t *testing.T) {
	rig := newEntityRig(t)
	rig.start(t,
		entityLevelRule("x", testEntityPattern, map[string]string{"on_enter": "enter-x", "on_exit": "exit-x"}),
		entityLevelRule("y", testEntityPattern, map[string]string{"on_enter": "enter-y", "on_exit": "exit-y"}))
	id, other := drone("001"), drone("002")
	rig.awaitIndexed(t, rig.put(t, other, 3))
	rig.awaitIndexed(t, rig.put(t, id, 3))
	require.Len(t, rig.records(t), 4)

	rig.awaitIndexed(t, rig.del(t, id))
	assert.Equal(t, []actionRun{
		{"enter-x", other}, {"enter-y", other}, {"enter-x", id}, {"enter-y", id}, {"exit-x", id}, {"exit-y", id},
	}, rig.script.recorded())
	assert.Equal(t, []string{testPackID + ".x." + other, testPackID + ".y." + other}, rig.records(t),
		"the deleted entity's records are gone and no other's")
}

// Requirement: rule-processor/"A deleted entity exits and loses its records", scenario "A message
// rule's record outlives no entity". A pack with a message input holds a message rule's record
// keyed by a gate no entity rule watches; the gate's delete removes it.
func TestDeleteClearsMessageRuleRecords(t *testing.T) {
	rig := newEntityRig(t)
	createInputStream(t, rig.js)
	const subject = "rule.input.events"
	p := rig.build(t, []map[string]any{streamPort("in", subject, defaultTiming)}, nil,
		scriptRule("on-messages", "message", ""),
		entityLevelRule("on-drones", testEntityPattern, map[string]string{"on_enter": "enter"}))
	require.NoError(t, p.Start(t.Context()))
	id := gate("001")
	rig.awaitIndexed(t, rig.put(t, id, 3))
	_, err := rig.js.Publish(t.Context(), subject, wireMessage(t, levelFor(id, 5)))
	require.NoError(t, err)
	_, err = probe.Await(t.Context(), func(ctx context.Context) (bool, error) {
		_, err := rig.states(t).Get(ctx, "on-messages", id)
		return err == nil, nil
	}, func(saved bool) bool { return saved })
	require.NoError(t, err)

	rig.awaitIndexed(t, rig.del(t, id))
	_, err = rig.states(t).Get(t.Context(), "on-messages", id)
	assert.ErrorIs(t, err, ErrStateNotFound)
	assert.Equal(t, []actionRun{{"message", id}}, rig.script.recorded())
}

// Requirement: rule-processor/"A deleted entity exits and loses its records", scenario "A
// replayed tombstone with no state". A pack with no message input starts over a deleted drone
// its rule holds no record for: no listing of RULE_STATE runs for it. The probe is shown to see
// listings: the test's own listing on the processor's connection, made once the build is
// complete, is the only one seen, and the delete of a drone with a record lists.
func TestReplayedTombstoneListsNothing(t *testing.T) {
	rig := newEntityRig(t)
	gone := drone("001")
	rig.put(t, gone, 3)
	rig.del(t, gone)
	listings := watchAPI(t, rig.client, ruleStateListings...)
	rig.start(t, entityLevelRule("r", testEntityPattern, map[string]string{"on_enter": "enter"}))
	awaitBootstrap(t, rig.client, readiness.RuleKey(testPackID))

	// The processor shares the test's connection, so a listing it made before the build
	// completed reaches the API watch before this one.
	_, err := rig.states(t).kv.KeysByFilter(t.Context(), testPackID+".*."+gone)
	require.NoError(t, err)
	_, err = probe.Await(t.Context(), func(context.Context) (int, error) { return listings.count(), nil },
		func(n int) bool { return n >= 1 })
	require.NoError(t, err)
	assert.Equal(t, 1, listings.count(), "a listing ran for the replayed tombstone: %v", listings.subjects())

	held := drone("002")
	rig.awaitIndexed(t, rig.put(t, held, 3))
	require.Len(t, rig.records(t), 1)
	rig.awaitIndexed(t, rig.del(t, held))
	assert.Greater(t, listings.count(), 1, "the delete of a drone with a record ran no listing")
	assert.Empty(t, rig.records(t))
}

// Requirement: rule-processor/"A deleted entity exits and loses its records", scenario "Delete
// after a match". With the follower stopped, Deliver is given the delete again at its revision,
// a second delete, and the put at a revision below the delete: none runs an action. A later
// recreation enters, and its record is the only one.
func TestDuplicateDeliveryFiresOnce(t *testing.T) {
	rig := newEntityRig(t)
	rig.start(t, entityLevelRule("once", testEntityPattern, map[string]string{"on_enter": "enter", "on_exit": "exit"}))
	id := drone("001")
	put := rig.put(t, id, 3)
	rig.awaitIndexed(t, put)
	gone := rig.del(t, id)
	rig.awaitIndexed(t, gone)
	require.Equal(t, []actionRun{{"enter", id}, {"exit", id}}, rig.script.recorded())

	run := rig.run(t)
	require.NoError(t, run.stopEntityInput(t.Context()))
	run.entity.deliver(t.Context(), follower.Entry{Key: id, Revision: gone, Deleted: true})
	again := rig.del(t, id)
	run.entity.deliver(t.Context(), follower.Entry{Key: id, Revision: again, Deleted: true})
	run.entity.deliver(t.Context(), follower.Entry{Key: id, Revision: put})
	recreated := rig.put(t, id, 3)
	run.entity.deliver(t.Context(), follower.Entry{Key: id, Revision: recreated})

	awaitEntityUpdates(t, rig.p, 6)
	assert.Equal(t, []actionRun{{"enter", id}, {"exit", id}, {"enter", id}}, rig.script.recorded())
	record, err := rig.states(t).Get(t.Context(), "once", id)
	require.NoError(t, err)
	assert.Equal(t, recreated, record.SourceRevision)
	assert.Equal(t, []string{testPackID + ".once." + id}, rig.records(t))
}

// Requirement: rule-processor/"A damaged entity is skipped and reported until repaired",
// scenario "Damage and repair". One entity's stored value does not decode: it is counted
// damaged once and Health names it, while another entity's rule fires. A valid write of it
// clears Health with no restart, and its rule fires.
func TestDamagedEntitySkippedAndCleared(t *testing.T) {
	rig := newEntityRig(t)
	rig.start(t, entityLevelRule("damage", testEntityPattern, map[string]string{"on_enter": "enter"}))
	damaged, healthy := drone("001"), drone("002")
	rig.awaitIndexed(t, rig.putRaw(t, damaged, []byte("not an entity")))
	rig.awaitIndexed(t, rig.put(t, healthy, 3))

	health := rig.p.Health()
	assert.Equal(t, component.HealthDegraded, health.Status)
	assert.Contains(t, health.LastError, damaged)
	assert.Equal(t, []actionRun{{"enter", healthy}}, rig.script.recorded())
	assert.Equal(t, map[string]float64{reasonDamaged: 1}, entityFailuresCounted(rig.p))

	rig.awaitIndexed(t, rig.put(t, damaged, 3))
	health = rig.p.Health()
	assert.True(t, health.Healthy, "%+v", health)
	assert.Equal(t, []actionRun{{"enter", healthy}, {"enter", damaged}}, rig.script.recorded())
}

// Requirement: rule-processor/"A failed read keeps known damage", scenarios "Damage, then an
// exhausted read" and "A superseded read over newer damage".
func TestFailedReadKeepsDamage(t *testing.T) {
	for _, repair := range []string{"a valid write", "a deletion"} {
		t.Run("an exhausted read, then "+repair, func(t *testing.T) {
			rig := newEntityRig(t)
			rig.start(t, entityLevelRule("damage", testEntityPattern, map[string]string{"on_enter": "enter"}))
			id := drone("001")
			rig.awaitIndexed(t, rig.putRaw(t, id, []byte("not an entity")))
			require.Contains(t, rig.p.Health().LastError, id)

			restore := rig.failGets(t, id, nil)
			failed := rig.put(t, id, 3)
			awaitEntityFailures(t, rig.p, reasonExhausted, 1)
			health := rig.p.Health()
			assert.Contains(t, health.LastError, id, "the failed read cleared the damage: %+v", health)
			assert.Contains(t, health.LastError, oneWaiting, "the failed read does not wait: %+v", health)
			assert.Less(t, rig.follower(t).Indexed(), failed, "the failed read completed its revision")
			assert.Equal(t, map[string]float64{reasonDamaged: 1, reasonExhausted: 1}, entityFailuresCounted(rig.p))
			assert.Empty(t, rig.script.recorded())
			restore()

			if repair == "a valid write" {
				rig.awaitIndexed(t, rig.put(t, id, 3))
				assert.Equal(t, []actionRun{{"enter", id}}, rig.script.recorded())
			} else {
				rig.awaitIndexed(t, rig.del(t, id))
			}
			health = rig.p.Health()
			assert.True(t, health.Healthy, "%+v", health)
		})
	}

	t.Run("a superseded read over newer damage", func(t *testing.T) {
		rig := newEntityRig(t)
		id := drone("001")
		gated := gateOnLaneOf(t, id)
		first, second := newHold(t), newHold(t)
		rig.script.on("first", first.do)
		rig.script.on("second", second.do)
		rig.start(t,
			entityLevelRule("damage", testEntityPattern, map[string]string{"on_enter": "enter"}),
			entityLevelRule("gate", gatePattern, map[string]string{"on_enter": "first", "while_true": "second"}))
		rig.awaitIndexed(t, rig.putRaw(t, id, []byte("not an entity")))
		require.Contains(t, rig.p.Health().LastError, id)

		// The gate's lane is the drone's: while the gate's entry holds it, a valid write of the
		// drone, a second gate write and a newer damaged drone write queue behind it in order.
		rig.awaitHeld(t, first, rig.put(t, gated, 3))
		rig.put(t, id, 3)
		rig.put(t, gated, 3)
		newest := rig.putRaw(t, id, []byte("still not an entity"))
		first.free()
		// The second gate job runs after the valid write's job, which read the newest write and
		// was superseded, and before the newest write's own job.
		<-second.entered
		health := rig.p.Health()
		assert.Contains(t, health.LastError, id, "the superseded read cleared the damage: %+v", health)
		second.free()

		rig.awaitIndexed(t, newest)
		assert.Contains(t, rig.p.Health().LastError, id)
		rig.awaitIndexed(t, rig.put(t, id, 3))
		health = rig.p.Health()
		assert.True(t, health.Healthy, "%+v", health)
		assert.Equal(t, []actionRun{{"first", gated}, {"second", gated}, {"enter", id}}, rig.script.recorded())
	})
}

// Requirement: rule-processor/"A put evaluates only its delivered revision", "Bootstrap recovery
// follows its key" and "A delete applies before a recreated entity". Each case holds the drone's
// lane while later writes queue behind it in order.
//
// The last case folds the puts: a batch of them taken before the delete is handed to the batch
// callback only after the delete and the recreation.
func TestPutDeleteRecreateOrder(t *testing.T) {
	lists := map[string]string{"on_enter": "enter", "on_exit": "exit", "on_recovery": "recover"}

	t.Run("live put, delete and recreate", func(t *testing.T) {
		// The puts queue behind the gate while the delete and the recreation are written, so each
		// reads the recreation: superseded, they evaluate nothing, the delete finds no record and
		// the recreation enters once.
		rig := newEntityRig(t)
		id := drone("001")
		gated := gateOnLaneOf(t, id)
		gateHeld := newHold(t)
		rig.script.on("gate", gateHeld.do)
		rig.start(t, entityLevelRule("order", testEntityPattern, lists),
			entityLevelRule("gate", gatePattern, map[string]string{"on_enter": "gate"}))
		rig.awaitHeld(t, gateHeld, rig.put(t, gated, 3))
		rig.put(t, id, 3)
		rig.put(t, id, 3)
		rig.del(t, id)
		recreated := rig.put(t, id, 3)
		gateHeld.free()
		rig.awaitIndexed(t, recreated)

		assert.Equal(t, []actionRun{{"gate", gated}, {"enter", id}}, rig.script.recorded(),
			"the superseded puts evaluate nothing and the recreation enters once")
		record, err := rig.states(t).Get(t.Context(), "order", id)
		require.NoError(t, err, "the recreated record was erased")
		assert.Equal(t, recreated, record.SourceRevision)
		assert.True(t, record.IsMatching)
	})

	t.Run("a replayed put superseded by a delete and a recreation", func(t *testing.T) {
		rig := newEntityRig(t)
		id := drone("001")
		gated := gateOnLaneOf(t, id)
		gateHeld, exitHeld := newHold(t), newHold(t)
		rig.script.on("gate", gateHeld.do)
		rig.script.on("exit", exitHeld.do)
		gateRev := rig.put(t, gated, 3)
		replayed := rig.put(t, id, 3)
		rig.seedMatch(t, "order", id, replayed)
		rig.start(t, entityLevelRule("order", testEntityPattern, lists),
			entityLevelRule("gate", gatePattern, map[string]string{"on_enter": "gate"}))
		rig.awaitHeld(t, gateHeld, gateRev)

		rig.del(t, id)
		recreated := rig.put(t, id, 3)
		gateHeld.free()
		// The delete's exit runs after the replayed put's job, which read the recreation and was
		// superseded: the replayed revision's recovery is still owed, so it is not complete.
		<-exitHeld.entered
		assert.Less(t, rig.follower(t).Indexed(), replayed, "the superseded replayed put completed before its recovery settled")
		exitHeld.free()

		awaitBootstrap(t, rig.client, readiness.RuleKey(testPackID))
		rig.awaitIndexed(t, recreated)
		assert.Equal(t, []actionRun{{"gate", gated}, {"exit", id}, {"enter", id}}, rig.script.recorded(),
			"the recovery ends at the tombstone, and the recreation enters")
		record, err := rig.states(t).Get(t.Context(), "order", id)
		require.NoError(t, err, "the recreated record was erased")
		assert.Equal(t, recreated, record.SourceRevision)
	})

	t.Run("a replayed put superseded by a write of the same entity", func(t *testing.T) {
		rig := newEntityRig(t)
		id := drone("001")
		gated := gateOnLaneOf(t, id)
		gateHeld := newHold(t)
		rig.script.on("gate", gateHeld.do)
		gateRev := rig.put(t, gated, 3)
		replayed := rig.put(t, id, 3)
		rig.seedMatch(t, "order", id, replayed)
		rig.start(t, entityLevelRule("order", testEntityPattern, lists),
			entityLevelRule("gate", gatePattern, map[string]string{"on_enter": "gate"}))
		rig.awaitHeld(t, gateHeld, gateRev)

		written := rig.put(t, id, 4)
		gateHeld.free()
		awaitBootstrap(t, rig.client, readiness.RuleKey(testPackID))
		rig.awaitIndexed(t, written)
		assert.Equal(t, []actionRun{{"gate", gated}, {"recover", id}}, rig.script.recorded(),
			"the recovery follows the key to the first value it can evaluate")
	})

	t.Run("a detached debounce batch", func(t *testing.T) {
		// A batch holding a write is taken before the entity's delete, as the end of a window does,
		// and handed to the processor's batch callback only after the delete and the recreation
		// were delivered: the callback submits nothing for the deleted write, so its revision is
		// neither read nor counted again. A gate's delete, on the entity's lane after everything the
		// callback submitted, holds its exit while the updates are read: every job before it on the
		// lane has returned and been counted by then.
		rig := newEntityRig(t)
		id := drone("001")
		gated := gateOnLaneOf(t, id)
		rig.seedMatch(t, "gate", gated, 1)
		exitHeld := newHold(t)
		rig.script.on("gate-exit", exitHeld.do)
		in := rig.startDebounced(t, noWindow, entityLevelRule("order", testEntityPattern, lists),
			entityLevelRule("gate", gatePattern, map[string]string{"on_exit": "gate-exit"}))

		first := rig.put(t, id, 3)
		awaitFolded(t, rig, drone("900"), 1)
		in.submitBatch(t.Context(), []revcoalesce.Entry{{Key: id, Revision: first}})
		awaitEntityUpdates(t, rig.p, 2)

		detached := []revcoalesce.Entry{{Key: id, Revision: rig.put(t, id, 3)}}
		rig.del(t, id)
		recreated := rig.put(t, id, 3)
		// Counted: the first sentinel, the first write, the delete and this sentinel.
		awaitFolded(t, rig, drone("901"), 4)
		in.submitBatch(t.Context(), detached)
		in.submitBatch(t.Context(), []revcoalesce.Entry{{Key: id, Revision: recreated}})
		gateDeleted := rig.del(t, gated)
		<-exitHeld.entered
		assert.Equal(t, 5.0, testutil.ToFloat64(rig.p.metrics.entityUpdates.WithLabelValues(testPackID)),
			"the detached write was submitted after its entity's delete")
		exitHeld.free()

		rig.awaitIndexed(t, gateDeleted)
		assert.Equal(t, []actionRun{{"enter", id}, {"exit", id}, {"enter", id}, {"gate-exit", gated}}, rig.script.recorded(),
			"the old match exits once and the recreated one enters once")
		record, err := rig.states(t).Get(t.Context(), "order", id)
		require.NoError(t, err, "the recreated record was erased")
		assert.Equal(t, recreated, record.SourceRevision)
		assert.True(t, record.IsMatching)
	})
}

// Requirement: rule-processor/"A rule's own write is bounded by its cap", scenario "A rule
// writing its own entity". A while_true rule whose action writes its own entity, with the
// default cap, runs that action three times and is then skipped at the cap.
func TestOwnWriteStopsAtCap(t *testing.T) {
	rig := newEntityRig(t)
	id := drone("001")
	value := entityValue(t, id, 3)
	write := func(ctx context.Context) error {
		_, err := rig.entities.Put(ctx, id, value)
		return err
	}
	rig.script.on("start", write)
	rig.script.on("bump", write)
	rig.start(t, `{"id": "loop", "type": "expression", "entity": {"pattern": "`+testEntityPattern+`"},
	  "conditions": [{"field": "`+conditionPredicate+`", "operator": "gte", "value": 2}],
	  "on_enter": `+script("start")+`,
	  "while_true": [{"type": "`+scriptType+`", "id": "bump", "label": "bump"}]}`)
	rig.awaitIndexed(t, rig.put(t, id, 3))
	require.NotEmpty(t, rig.script.recorded(), "the write was not evaluated")

	capped := func() float64 {
		return testutil.ToFloat64(rig.p.executor.metrics.capped.WithLabelValues("loop", scriptType))
	}
	_, err := probe.Await(t.Context(), func(context.Context) (float64, error) { return capped(), nil },
		func(n float64) bool { return n >= 1 })
	require.NoError(t, err)
	rig.awaitIndexed(t, rig.lastRevision(t))
	assert.Equal(t, []actionRun{{"start", id}, {"bump", id}, {"bump", id}, {"bump", id}}, rig.script.recorded())
	assert.Equal(t, 1.0, capped())
}

// Requirement: rule-processor/"The entity path is counted", scenario "An update that fires". An
// entity write that fires one rule raises the updates counter and the rule's firings counter by
// one each, on the metrics registry; a damaged value is counted under its reason.
func TestEntityMetrics(t *testing.T) {
	rig := newEntityRig(t)
	rig.start(t, entityLevelRule("counted", testEntityPattern, map[string]string{"on_enter": "enter"}))
	rig.awaitIndexed(t, rig.put(t, drone("001"), 3))
	// The update is counted once its job has returned, after its completion: wait for the count.
	awaitEntityUpdates(t, rig.p, 1)

	assert.Equal(t, map[string]float64{testPackID: 1}, gathered(t, rig.metrics, "semengine_rule_entity_updates_total", "pack_id"))
	assert.Equal(t, map[string]float64{"counted": 1}, gathered(t, rig.metrics, "semengine_rule_firings_total", "rule_id"))
	assert.Empty(t, gathered(t, rig.metrics, "semengine_rule_entity_failures_total", "reason"))

	rig.awaitIndexed(t, rig.putRaw(t, drone("002"), []byte("not an entity")))
	awaitEntityUpdates(t, rig.p, 2)
	assert.Equal(t, map[string]float64{reasonDamaged: 1},
		gathered(t, rig.metrics, "semengine_rule_entity_failures_total", "reason"))
	assert.Equal(t, map[string]float64{testPackID: 2}, gathered(t, rig.metrics, "semengine_rule_entity_updates_total", "pack_id"))
}

// Requirement: rule-processor/"The entity path is counted". Each failure on the entity path is
// counted under its reason in the entity failures counter, with one Error line naming the rule
// and the entity: a record another writer saved during the action (conflict), a record the
// store cannot take after the action ran (save), a deleted entity whose records cannot be
// deleted (save, naming no rule, once, as the delete waits), and a notification the rule_events
// port cannot send.
func TestEntityFailuresCounted(t *testing.T) {
	id := drone("001")

	t.Run("conflict", func(t *testing.T) {
		rig := newEntityRig(t)
		other := rig.states(t)
		rig.script.on("conflict", func(ctx context.Context) error {
			// Another writer saves the record while the action runs.
			return other.save(ctx, MatchState{RuleID: "acted", EntityKey: id}, 0)
		})
		rig.start(t, entityLevelRule("acted", testEntityPattern, map[string]string{"on_enter": "conflict"}))
		rig.awaitIndexed(t, rig.put(t, id, 3))

		assert.Equal(t, map[string]float64{reasonConflict: 1}, entityFailuresCounted(rig.p))
		requireOneError(t, rig.log, reasonConflict, "acted", id)
		assert.Equal(t, []actionRun{{"conflict", id}}, rig.script.recorded())
	})

	t.Run("save", func(t *testing.T) {
		rig := newEntityRig(t)
		rig.script.on("drop", func(ctx context.Context) error {
			// The record's bucket goes away while the action runs.
			return rig.js.DeleteKeyValue(ctx, graph.BucketRuleState)
		})
		rig.start(t, entityLevelRule("acted", testEntityPattern, map[string]string{"on_enter": "drop"}))
		rig.awaitIndexed(t, rig.put(t, id, 3))

		assert.Equal(t, map[string]float64{reasonSave: 1}, entityFailuresCounted(rig.p))
		requireOneError(t, rig.log, reasonSave, "acted", id)
		assert.Equal(t, []actionRun{{"drop", id}}, rig.script.recorded())
	})

	t.Run("a deleted entity's records cannot be deleted", func(t *testing.T) {
		rig := newEntityRig(t)
		rig.script.on("drop", func(ctx context.Context) error {
			// Purged first: the deleted bucket holds the entry's record, and on the shared server a
			// delete can leave the bucket's files in place while the server is still removing an
			// earlier deletion of the same name, so a later test's bucket of that name would read it
			// back (docs/test-infrastructure.md).
			stream, err := rig.js.Stream(ctx, "KV_"+graph.BucketRuleState)
			if err != nil {
				return err
			}
			if err := stream.Purge(ctx); err != nil {
				return err
			}
			return rig.js.DeleteKeyValue(ctx, graph.BucketRuleState)
		})
		rig.start(t, entityLevelRule("acted", testEntityPattern, map[string]string{"on_enter": "enter", "on_exit": "drop"}))
		rig.awaitIndexed(t, rig.put(t, id, 3))
		deleted := rig.del(t, id)

		// The exit's save fails, and so does the deletion of the entity's records that follows,
		// which leaves the delete waiting.
		awaitEntityFailures(t, rig.p, reasonSave, 2)
		assert.Less(t, rig.follower(t).Indexed(), deleted, "the delete completed with its records left")
		assert.Contains(t, rig.p.Health().LastError, oneWaiting)
		assert.Equal(t, map[string]float64{reasonSave: 2}, entityFailuresCounted(rig.p))
		lines := rig.log.declared(t)
		require.Len(t, lines, 2, "%+v", lines)
		assert.Equal(t, []string{"", "acted"}, []string{lines[0].RuleID, lines[1].RuleID},
			"the deletion's line names no rule, the exit's names its rule")
		for _, line := range lines {
			assert.Equal(t, reasonSave, line.Reason)
			assert.Equal(t, id, line.Key)
		}
		assert.Equal(t, []actionRun{{"enter", id}, {"drop", id}}, rig.script.recorded())
	})

	t.Run("notification", func(t *testing.T) {
		rig := newEntityRig(t)
		// The rule_events port is a stream port whose stream does not exist, so its send fails.
		rig.build(t, nil, map[string]any{"ports": map[string]any{
			"inputs": []any{entityPort("entities", nil)},
			"outputs": []any{map[string]any{"name": "rule_events", "config": map[string]any{
				"kind": "jetstream", "stream_name": "RULE_EVENTS", "subjects": []string{"rule.events.entity"}}}},
		}}, entityLevelRule("acted", testEntityPattern, map[string]string{"on_enter": "acted"}))
		require.NoError(t, rig.p.Start(t.Context()))
		rig.awaitIndexed(t, rig.put(t, id, 3))

		assert.Equal(t, map[string]float64{reasonNotification: 1}, entityFailuresCounted(rig.p))
		assert.Zero(t, failures(rig.p, reasonNotification), "an entity firing's notification is not a message failure")
		requireOneError(t, rig.log, reasonNotification, "acted", id)
		assert.Equal(t, []actionRun{{"acted", id}}, rig.script.recorded())
	})
}

// Requirement: rule-processor/"Interrupted work stops the processor's input", scenario "The
// entity input stops too". Once an interrupted jetstream delivery has stopped the processor's
// input, the entity watch leaves the stream, and an entity written after it runs no rule.
func TestHaltStopsEntityInput(t *testing.T) {
	rig := newEntityRig(t)
	createInputStream(t, rig.js)
	p := rig.build(t, []map[string]any{streamPort("in", "rule.input.events", defaultTiming)}, nil,
		scriptRule("on-messages", "message", ""),
		entityLevelRule("on-drones", testEntityPattern, map[string]string{"on_enter": "enter"}))
	require.NoError(t, p.Start(t.Context()))
	before := drone("001")
	rig.awaitIndexed(t, rig.put(t, before, 3))
	require.Equal(t, []actionRun{{"enter", before}}, rig.script.recorded())
	awaitStreamConsumers(t, rig.client, entityStatesStream, 1)

	run := rig.run(t)
	run.mu.Lock()
	in := run.inputs[0]
	run.mu.Unlock()
	in.accept(t.Context(), &recordingMsg{metaErr: errors.New("the delivery's metadata cannot be read")})
	awaitFailures(t, p, reasonInterrupted, 1)
	awaitStreamConsumers(t, rig.client, entityStatesStream, 0)

	rig.put(t, drone("002"), 3)
	assert.Equal(t, []actionRun{{"enter", before}}, rig.script.recorded())
	health := p.Health()
	assert.Equal(t, component.HealthDegraded, health.Status)
	assert.Contains(t, health.LastError, "input in")
}

// Requirement: rule-processor/"Stop finishes every accepted message before the run context
// ends", scenario "An entity update held in an action". A first Stop under a context the test
// cancels returns that error with the action still held and its context live; once released,
// the record reads back as saved and a second Stop returns nil.
func TestStopFinishesHeldEntityEvaluation(t *testing.T) {
	rig := newEntityRig(t)
	held := newHold(t)
	rig.script.on("hold", held.do)
	rig.start(t, entityLevelRule("held", testEntityPattern, map[string]string{"on_enter": "hold"}))
	id := drone("001")
	rig.awaitHeld(t, held, rig.put(t, id, 3))

	stopCtx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- rig.p.Stop(stopCtx) }()
	cancel()
	require.ErrorIs(t, <-stopped, context.Canceled, "Stop waits for the held action")

	held.free()
	require.NoError(t, rig.p.Stop(t.Context()))
	require.NoError(t, held.ctxErr, "the action saw its context live")
	record, err := rig.states(t).Get(t.Context(), "held", id)
	require.NoError(t, err)
	assert.True(t, record.IsMatching, "the record was saved")
	assert.Equal(t, []actionRun{{"hold", id}}, rig.script.recorded())
}
