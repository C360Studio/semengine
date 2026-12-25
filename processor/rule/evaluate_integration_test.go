//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/vocabulary"
)

// hookType is a product action type whose run calls the test's hook, with
// the context and execution context the action was given. Its body names a
// label, which the handler records.
const hookType = "test_hook"

// hookHandler runs the hook it holds, nil for none, and records the label of
// each action it runs. Safe for concurrent use.
type hookHandler struct {
	mu   sync.Mutex
	hook func(ctx context.Context, ec *ExecutionContext) error
	ran  []string
}

func (h *hookHandler) Check(Action) error { return nil }

func (h *hookHandler) Run(ctx context.Context, a Action, ec *ExecutionContext, _ Outputs) error {
	var body struct {
		Label string `json:"label"`
	}
	if err := json.Unmarshal(a.Body, &body); err != nil {
		return err
	}
	h.mu.Lock()
	h.ran = append(h.ran, body.Label)
	hook := h.hook
	h.mu.Unlock()
	if hook == nil {
		return nil
	}
	return hook(ctx, ec)
}

// set replaces the hook.
func (h *hookHandler) set(hook func(ctx context.Context, ec *ExecutionContext) error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hook = hook
}

// take returns the labels run since the last take.
func (h *hookHandler) take() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ran := h.ran
	h.ran = nil
	return ran
}

// ruleStateConfig is the RULE_STATE bucket the evaluation tests save to.
var ruleStateConfig = jetstream.KeyValueConfig{Bucket: "RULE_STATE"}

// storedRules is the evaluation over a real RULE_STATE bucket on the
// package's shared server: one process's executor and state tracker, with the
// step and hook handlers its set holds.
type storedRules struct {
	client   *natsclient.Client
	steps    *stepHandler
	hooks    *hookHandler
	handlers Handlers
	executor *actionExecutor
	states   *StateTracker
	bucket   jetstream.KeyValue
}

// newStoredRules resets the shared server, creates RULE_STATE and builds the
// first process.
func newStoredRules(t *testing.T) *storedRules {
	t.Helper()
	declareTestPredicates()
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	_, err := client.CreateKeyValueBucket(t.Context(), ruleStateConfig)
	require.NoError(t, err)
	s := &storedRules{client: client, steps: &stepHandler{}, hooks: &hookHandler{}}
	s.restart(t)
	return s
}

// restart is a new process over the same bucket and handlers: a new handler
// set, executor and state tracker over a bucket handle opened again by name.
// Nothing carries over but what the bucket holds.
func (s *storedRules) restart(t *testing.T) {
	t.Helper()
	handlers, err := NewHandlers(map[string]ActionHandler{stepType: s.steps, hookType: s.hooks}, HandlerConfig{})
	require.NoError(t, err)
	executor, err := newActionExecutor(handlers, executorDeps{publisher: &standInPublisher{}, kv: &standInKV{}})
	require.NoError(t, err)
	js, err := s.client.JetStream()
	require.NoError(t, err)
	bucket, err := js.KeyValue(t.Context(), ruleStateConfig.Bucket)
	require.NoError(t, err)
	s.handlers, s.executor, s.bucket = handlers, executor, bucket
	s.states = NewStateTracker(s.client.NewKVStore(bucket), testPackID)
}

func (s *storedRules) load(t *testing.T, rule string) *Rule {
	t.Helper()
	def, err := DecodeDefinition([]byte(rule), decodeSource)
	require.NoError(t, err)
	loaded, err := Load(def, decodeSource, s.handlers)
	require.NoError(t, err)
	return loaded
}

// evaluate runs the evaluation under t's context.
func (s *storedRules) evaluate(t *testing.T, r *Rule, ev evaluation) (recorded, error) {
	t.Helper()
	return s.executor.evaluate(t.Context(), s.states, r, ev)
}

func (s *storedRules) mustEvaluate(t *testing.T, r *Rule, ev evaluation) recorded {
	t.Helper()
	got, err := s.evaluate(t, r, ev)
	require.NoError(t, err)
	return got
}

// record reads the stored record for r and key through the tracker.
func (s *storedRules) record(t *testing.T, r *Rule, key string) MatchState {
	t.Helper()
	got, err := s.states.Get(t.Context(), r.def.ID, key)
	require.NoError(t, err)
	return got
}

// writes is the bucket's revision of the record for r and key, read from
// nats.go's own handle: it moves at every write and at nothing else.
func (s *storedRules) writes(t *testing.T, r *Rule, key string) uint64 {
	t.Helper()
	entry, err := s.bucket.Get(t.Context(), testPackID+"."+r.def.ID+"."+key)
	require.NoError(t, err)
	return entry.Revision()
}

// levelAt is an evaluation of the drone whose test.status.level is level, at
// revision rev and time now.
func levelAt(t *testing.T, level int, rev uint64, now time.Time) evaluation {
	t.Helper()
	id := droneID(t)
	return evaluation{key: id, entity: entityWith(id, message.Triple{Predicate: conditionPredicate, Object: level}),
		revision: rev, now: now}
}

// stepsRule matches while test.status.level is 2 or more, with a hook and a
// step on entry and on exit. %s adds top-level keys, such as a cooldown.
const stepsRule = `{"id": "stored", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"}, %s
  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
  "on_enter": [{"type": "test_hook", "id": "enter-hook", "label": "enter-hook", "max_iterations": 0},
    {"type": "test_step", "id": "enter", "label": "enter", "max_iterations": 0}],
  "on_exit": [{"type": "test_hook", "id": "exit-hook", "label": "exit-hook", "max_iterations": 0},
    {"type": "test_step", "id": "exit", "label": "exit", "max_iterations": 0}],
  "on_recovery": [{"type": "test_step", "id": "recover", "label": "recover", "max_iterations": 0}]}`

// Requirement: rule-firing/"The record is saved after the actions", and "A
// gated entry waits for a later evaluation" (a held call saves nothing),
// against a real bucket.
func TestEvaluatorSavesAfterActions(t *testing.T) {
	t.Run("an action sees the record as it was; the evaluation saves what it did", func(t *testing.T) {
		s := newStoredRules(t)
		r := s.load(t, fmt.Sprintf(stepsRule, ""))
		id := droneID(t)
		var seen []MatchState
		var seenErr []error
		s.hooks.set(func(ctx context.Context, _ *ExecutionContext) error {
			got, err := s.states.Get(ctx, "stored", id)
			seen, seenErr = append(seen, got), append(seenErr, err)
			return nil
		})

		s.mustEvaluate(t, r, levelAt(t, 3, 1, at(0)))
		require.Len(t, seenErr, 1)
		require.ErrorIs(t, seenErr[0], ErrStateNotFound, "no record while on_enter runs")
		assert.Equal(t, []string{"enter"}, s.steps.take())
		assert.Equal(t, MatchState{
			RuleID: "stored", EntityKey: id, IsMatching: true, LastTransition: "entered", TransitionAt: at(0),
			SourceRevision: 1, LastChecked: at(0), Iteration: 1,
			FireState: FireState{FiredAt: at(0), ActionIterations: map[string]int{"enter-hook": 1, "enter": 1}},
		}, s.record(t, r, id))

		s.mustEvaluate(t, r, levelAt(t, 1, 2, at(time.Second)))
		require.Len(t, seenErr, 2)
		require.NoError(t, seenErr[1])
		assert.True(t, seen[1].IsMatching, "on_exit sees the record the entry saved")
		assert.Equal(t, uint64(1), seen[1].SourceRevision)
		assert.Equal(t, []string{"exit"}, s.steps.take())
		got := s.record(t, r, id)
		assert.False(t, got.IsMatching)
		assert.Equal(t, uint64(2), got.SourceRevision)
		assert.Equal(t, "exited", got.LastTransition)
		assert.Equal(t, map[string]int{"enter-hook": 1, "enter": 1, "exit-hook": 1, "exit": 1}, got.ActionIterations)
	})

	t.Run("a held call and a replay write nothing", func(t *testing.T) {
		s := newStoredRules(t)
		r := s.load(t, fmt.Sprintf(stepsRule, `"cooldown": "1m",`))
		id := droneID(t)
		s.mustEvaluate(t, r, levelAt(t, 3, 1, at(0)))
		s.mustEvaluate(t, r, levelAt(t, 1, 2, at(time.Second)))
		assert.Equal(t, []string{"enter", "exit"}, s.steps.take())
		before := s.writes(t, r, id)

		held := s.mustEvaluate(t, r, levelAt(t, 3, 3, at(2*time.Second)))
		assert.Equal(t, gateCooldown, held.fired.heldBy)
		s.mustEvaluate(t, r, levelAt(t, 3, 2, at(3*time.Second)))
		assert.Empty(t, s.steps.take())
		assert.Equal(t, before, s.writes(t, r, id), "neither wrote the record")
	})
}

// Requirement: rule-firing/"The record is saved after the actions",
// "Cancelled during an action".
func TestEvaluatorSavesWhenCancelled(t *testing.T) {
	s := newStoredRules(t)
	r := s.load(t, fmt.Sprintf(stepsRule, ""))
	id := droneID(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.hooks.set(func(context.Context, *ExecutionContext) error {
		cancel()
		return nil
	})

	_, err := s.executor.evaluate(ctx, s.states, r, levelAt(t, 3, 1, at(0)))
	require.NoError(t, err)
	require.Error(t, ctx.Err(), "the caller's context ended during the action")
	assert.Equal(t, []string{"enter-hook"}, s.hooks.take())
	got := s.record(t, r, id)
	assert.True(t, got.IsMatching)
	assert.Equal(t, "entered", got.LastTransition)
	assert.Equal(t, uint64(1), got.SourceRevision)
	assert.Equal(t, at(0), got.FiredAt)
}

// dropHook deletes RULE_STATE the first time it runs, so the save after its
// action fails, and does nothing after.
func dropHook(t *testing.T, s *storedRules) func(context.Context, *ExecutionContext) error {
	var once sync.Once
	return func(ctx context.Context, _ *ExecutionContext) error {
		var err error
		once.Do(func() {
			js, jsErr := s.client.JetStream()
			if jsErr != nil {
				err = jsErr
				return
			}
			err = js.DeleteKeyValue(ctx, ruleStateConfig.Bucket)
		})
		if err != nil {
			t.Errorf("delete RULE_STATE: %v", err)
		}
		return nil
	}
}

// recreate creates RULE_STATE again, empty.
func (s *storedRules) recreate(t *testing.T) {
	t.Helper()
	_, err := s.client.CreateKeyValueBucket(t.Context(), ruleStateConfig)
	require.NoError(t, err)
}

// Requirement: rule-firing/"The record is saved after the actions", "A save
// that fails", and "No action runs more than its cap", "A lost save".
func TestEvaluatorSaveFailure(t *testing.T) {
	t.Run("the error returns with the store's class and a rerun fires again", func(t *testing.T) {
		s := newStoredRules(t)
		r := s.load(t, fmt.Sprintf(stepsRule, ""))
		id := droneID(t)
		s.hooks.set(dropHook(t, s))

		got, err := s.evaluate(t, r, levelAt(t, 3, 1, at(0)))
		require.Error(t, err)
		assert.ErrorContains(t, err, `"stored"`)
		assert.True(t, got.fired.attempted(), "the actions ran before the save failed")
		assert.Equal(t, []string{"enter"}, s.steps.take())
		// The store's own answer to the same write, a create of the record: at
		// the pinned nats.go a write to a deleted bucket gets no response from
		// its stream. The evaluation's error wraps it, so its class is the
		// store's.
		storeErr := s.states.save(t.Context(), MatchState{RuleID: "stored", EntityKey: id}, 0)
		require.ErrorIs(t, storeErr, jetstream.ErrNoStreamResponse)
		assert.ErrorIs(t, err, jetstream.ErrNoStreamResponse)
		assert.Equal(t, errs.Classify(storeErr), errs.Classify(err), "save error %v, store error %v", err, storeErr)

		s.recreate(t)
		s.mustEvaluate(t, r, levelAt(t, 3, 1, at(time.Second)))
		assert.Equal(t, []string{"enter"}, s.steps.take(), "with nothing saved, the same match enters again")
		assert.True(t, s.record(t, r, id).IsMatching)
	})

	t.Run("a read that fails runs nothing", func(t *testing.T) {
		s := newStoredRules(t)
		r := s.load(t, fmt.Sprintf(stepsRule, ""))
		js, err := s.client.JetStream()
		require.NoError(t, err)
		require.NoError(t, js.DeleteKeyValue(t.Context(), ruleStateConfig.Bucket))

		got, err := s.evaluate(t, r, levelAt(t, 3, 1, at(0)))
		require.Error(t, err)
		assert.ErrorContains(t, err, "read the record")
		// The bucket's stream is gone, so the read finds no responder: a
		// failure a later read can outlive, as while the server restarts.
		assert.True(t, errs.IsTransient(err), "a failed read is transient: %v", err)
		assert.False(t, got.fired.attempted())
		assert.Empty(t, s.steps.take())
		assert.Empty(t, s.hooks.take())
	})

	t.Run("a stored record that does not decode is invalid and runs nothing", func(t *testing.T) {
		s := newStoredRules(t)
		r := s.load(t, fmt.Sprintf(stepsRule, ""))
		_, err := s.bucket.Put(t.Context(), testPackID+".stored."+droneID(t), []byte("not a record"))
		require.NoError(t, err)

		got, err := s.evaluate(t, r, levelAt(t, 3, 1, at(0)))
		require.Error(t, err)
		assert.True(t, errs.IsInvalid(err), "reading it again gives the same answer: %v", err)
		assert.False(t, errs.IsTransient(err))
		assert.False(t, got.fired.attempted())
		assert.Empty(t, s.steps.take())
	})

	t.Run("with a cap of 3 and two attempts saved, a lost third save lets that attempt run again", func(t *testing.T) {
		s := newStoredRules(t)
		r := s.load(t, `{"id": "capped", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "on_enter": [{"type": "test_hook", "id": "steer", "label": "steer", "max_iterations": 3}]}`)
		id := droneID(t)
		for rev := uint64(1); rev <= 4; rev++ {
			s.mustEvaluate(t, r, levelAt(t, []int{3, 1}[(rev-1)%2], rev, at(time.Duration(rev)*time.Second)))
		}
		assert.Equal(t, []string{"steer", "steer"}, s.hooks.take())
		twoSaved, err := s.bucket.Get(t.Context(), testPackID+".capped."+id)
		require.NoError(t, err)
		require.Equal(t, 2, s.record(t, r, id).ActionIterations["steer"])

		s.hooks.set(dropHook(t, s))
		_, err = s.evaluate(t, r, levelAt(t, 3, 5, at(5*time.Second)))
		require.Error(t, err)
		assert.Equal(t, []string{"steer"}, s.hooks.take(), "the third attempt ran")

		// The bucket as a lost last save leaves it: the record two attempts
		// saved.
		s.recreate(t)
		_, err = s.bucket.Put(t.Context(), testPackID+".capped."+id, twoSaved.Value())
		require.NoError(t, err)
		s.mustEvaluate(t, r, levelAt(t, 3, 5, at(6*time.Second)))
		assert.Equal(t, []string{"steer"}, s.hooks.take(), "the third attempt runs again")
		assert.Equal(t, 3, s.record(t, r, id).ActionIterations["steer"])

		s.mustEvaluate(t, r, levelAt(t, 1, 6, at(7*time.Second)))
		s.mustEvaluate(t, r, levelAt(t, 3, 7, at(8*time.Second)))
		assert.Empty(t, s.hooks.take(), "the saved count has reached the cap")
	})
}

// secondProcess is another process running the same pack over s's bucket: its
// own handlers, executor and state tracker, sharing only what the bucket
// holds.
func secondProcess(t *testing.T, s *storedRules) *storedRules {
	t.Helper()
	other := &storedRules{client: s.client, steps: &stepHandler{}, hooks: &hookHandler{}}
	other.restart(t)
	return other
}

// Requirement: rule-state/"A save does not overwrite a record changed since it
// was read", scenario "Another writer saved first". A second process on the
// same pack evaluates the same rule and key while the first one's actions
// run, between its read and its save. The first save writes nothing, its
// error is the revision conflict, classified invalid and never transient, and
// the stored record is the second process's.
func TestStateTrackerRefusesChangedRecord(t *testing.T) {
	for _, tc := range []struct {
		name string
		// before are the levels evaluated, one revision each, before the
		// interleaved evaluation.
		before []int
		// level is the first process's level in the interleaved evaluation;
		// the second process evaluates the same level one revision later.
		level int
		// ran is what the first process's step ran in it.
		ran string
	}{
		{name: "nothing was read, so the save is a create", level: 3, ran: "enter"},
		{name: "a record was read, so the save is at its revision", before: []int{3}, level: 1, ran: "exit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStoredRules(t)
			other := secondProcess(t, s)
			r := s.load(t, fmt.Sprintf(stepsRule, ""))
			otherRule := other.load(t, fmt.Sprintf(stepsRule, ""))
			id := droneID(t)
			for i, level := range tc.before {
				s.mustEvaluate(t, r, levelAt(t, level, uint64(i+1), at(time.Duration(i)*time.Second)))
			}
			s.steps.take()
			rev := uint64(len(tc.before) + 1)

			var otherSaved MatchState
			var afterOther uint64
			s.hooks.set(func(ctx context.Context, _ *ExecutionContext) error {
				// The first process has read the record and is running its
				// actions; the second evaluates the same key to completion.
				got := other.mustEvaluate(t, otherRule, levelAt(t, tc.level, rev+1, at(time.Minute)))
				require.NotNil(t, got.save, "the second process saves a record")
				otherSaved = *got.save
				afterOther = s.writes(t, r, id)
				return nil
			})
			_, err := s.evaluate(t, r, levelAt(t, tc.level, rev, at(time.Duration(rev)*time.Second)))

			require.Error(t, err)
			assert.ErrorIs(t, err, errs.ErrRevisionMismatch)
			assert.True(t, natsclient.IsKVConflictError(err), "IsKVConflictError(%v)", err)
			assert.True(t, errs.IsInvalid(err), "classified invalid: %v", err)
			assert.False(t, errs.IsTransient(err), "never transient, so no redelivery runs the actions again: %v", err)
			assert.Equal(t, errs.ErrorInvalid, errs.Classify(err))
			assert.ErrorContains(t, err, `"stored"`)
			assert.Equal(t, []string{tc.ran}, s.steps.take(), "the first process's actions ran")
			assert.Equal(t, []string{tc.ran}, other.steps.take(), "the second process's actions ran")

			assert.Equal(t, afterOther, s.writes(t, r, id), "the first save wrote nothing")
			assert.Equal(t, otherSaved, s.record(t, r, id), "the stored record is the second process's")
			assert.Equal(t, rev+1, s.record(t, r, id).SourceRevision)
		})
	}
}

// Requirement: rule-state/"A save does not overwrite a record changed since it
// was read": a key whose record was deleted reads as having none, so its next
// save is a create, which writes over the deletion.
func TestEvaluatorSavesAfterDelete(t *testing.T) {
	s := newStoredRules(t)
	r := s.load(t, fmt.Sprintf(stepsRule, ""))
	id := droneID(t)
	s.mustEvaluate(t, r, levelAt(t, 3, 1, at(0)))
	require.NoError(t, s.states.DeleteAllForEntity(t.Context(), id))
	_, err := s.states.Get(t.Context(), r.def.ID, id)
	require.ErrorIs(t, err, ErrStateNotFound)
	s.steps.take()

	s.mustEvaluate(t, r, levelAt(t, 3, 2, at(time.Second)))
	assert.Equal(t, []string{"enter"}, s.steps.take(), "with no record the match enters again")
	got := s.record(t, r, id)
	assert.True(t, got.IsMatching)
	assert.Equal(t, uint64(2), got.SourceRevision)
}

// Requirement: rule-firing/"Cooldown holds back entries per rule and entity",
// "A held entry across a restart".
func TestCooldownSurvivesRestart(t *testing.T) {
	s := newStoredRules(t)
	r := s.load(t, fmt.Sprintf(stepsRule, `"cooldown": "1m",`))
	id := droneID(t)
	s.mustEvaluate(t, r, levelAt(t, 3, 7, at(0)))
	s.mustEvaluate(t, r, levelAt(t, 1, 8, at(time.Second)))
	assert.Equal(t, []string{"enter", "exit"}, s.steps.take())

	s.restart(t)
	r = s.load(t, fmt.Sprintf(stepsRule, `"cooldown": "1m",`))
	before := s.writes(t, r, id)
	s.mustEvaluate(t, r, levelAt(t, 3, 9, at(2*time.Second)))
	assert.Empty(t, s.steps.take(), "inside the window the entry is held")
	assert.Equal(t, before, s.writes(t, r, id), "and saves nothing")

	s.mustEvaluate(t, r, levelAt(t, 3, 9, at(time.Minute)))
	assert.Equal(t, []string{"enter"}, s.steps.take(), "after the window it enters")
	got := s.record(t, r, id)
	assert.True(t, got.IsMatching)
	assert.Equal(t, uint64(9), got.SourceRevision)
	assert.Equal(t, at(time.Minute), got.FiredAt)
}

// Requirement: rule-firing/"Cooldown holds back entries per rule and entity",
// "Recovery inside the window", and "A replayed revision changes nothing",
// "Controls for recovery at the saved revision".
func TestRecoveryNotHeld(t *testing.T) {
	s := newStoredRules(t)
	r := s.load(t, fmt.Sprintf(stepsRule, `"cooldown": "1m",`))
	id := droneID(t)
	s.mustEvaluate(t, r, levelAt(t, 3, 7, at(0)))
	assert.Equal(t, []string{"enter"}, s.steps.take())

	s.restart(t)
	r = s.load(t, fmt.Sprintf(stepsRule, `"cooldown": "1m",`))
	before := s.writes(t, r, id)

	s.mustEvaluate(t, r, levelAt(t, 3, 7, at(10*time.Second)))
	assert.Empty(t, s.steps.take(), "a live delivery of revision 7 runs nothing")
	older := levelAt(t, 3, 6, at(11*time.Second))
	older.bootstrap = true
	s.mustEvaluate(t, r, older)
	assert.Empty(t, s.steps.take(), "a bootstrap snapshot of revision 6 runs nothing")
	assert.Equal(t, before, s.writes(t, r, id), "neither control wrote the record")

	snapshot := levelAt(t, 3, 7, at(12*time.Second))
	snapshot.bootstrap = true
	got := s.mustEvaluate(t, r, snapshot)
	assert.Equal(t, fireRecovery, got.kind)
	assert.Equal(t, []string{"recover"}, s.steps.take(), "on_recovery runs once inside the window")
	saved := s.record(t, r, id)
	assert.True(t, saved.IsMatching)
	assert.Equal(t, uint64(7), saved.SourceRevision)
	assert.Equal(t, at(12*time.Second), saved.FiredAt)
}

// Requirement: rule-firing/"A capped action is reported", "A second rule
// reacts", against a real graph-ingest. The test does not declare the cap
// predicate: the vocabulary package does.
func TestCapFactFiresSecondRule(t *testing.T) {
	declareTestPredicates()
	stack := startGraphStack(t)
	_, err := stack.client.CreateKeyValueBucket(t.Context(), ruleStateConfig)
	require.NoError(t, err)
	js, err := stack.client.JetStream()
	require.NoError(t, err)
	bucket, err := js.KeyValue(t.Context(), ruleStateConfig.Bucket)
	require.NoError(t, err)
	states := NewStateTracker(stack.client.NewKVStore(bucket), testPackID)

	steps := &stepHandler{}
	handlers, err := NewHandlers(map[string]ActionHandler{stepType: steps}, HandlerConfig{TripleWrites: true})
	require.NoError(t, err)
	registry := metric.NewMetricsRegistry()
	executor, err := newActionExecutor(handlers, executorDeps{publisher: &standInPublisher{}, kv: &standInKV{},
		triples: stack.writer, registry: registry, packID: testPackID})
	require.NoError(t, err)
	f := firing{testExecutor: testExecutor{actionExecutor: executor}, handlers: handlers, steps: steps, registry: registry}
	capper := f.load(t, `{"id": "capper", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
	  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
	  "on_enter": [{"type": "test_step", "id": "steer", "label": "steer", "max_iterations": 1}]}`)
	watcher := f.load(t, `{"id": "watcher", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
	  "conditions": [{"field": "rule.action.capped", "operator": "eq", "value": "capper:steer"}],
	  "on_enter": [{"type": "test_step", "id": "reacted", "label": "reacted", "max_iterations": 0}]}`)

	id := droneID(t)
	stack.create(t, id)
	evaluateEntity := func(t *testing.T, r *Rule, now time.Time) {
		t.Helper()
		exact := stack.read(t, id)
		_, err := executor.evaluate(t.Context(), states, r, evaluation{key: id, entity: exact.Entity,
			revision: exact.KVRevision, now: now})
		require.NoError(t, err)
	}
	evaluateEntity(t, watcher, at(0))
	assert.Empty(t, steps.take(), "before any skip the watcher does not match")

	// The capper reads a level the test hands it; its one write is the cap
	// fact, through graph-ingest.
	for rev := uint64(1); rev <= 3; rev++ {
		ev := levelAt(t, []int{3, 1, 3}[rev-1], rev, at(time.Duration(rev)*time.Second))
		_, err := executor.evaluate(t.Context(), states, capper, ev)
		require.NoError(t, err)
	}
	assert.Equal(t, []string{"steer"}, steps.take(), "the second entry is skipped at the cap")
	assert.InDelta(t, 1, f.counter(t, cappedTotal, map[string]string{"rule_id": "capper", "action_type": stepType}), 0)
	facts := stack.statementsOf(t, id, vocabulary.RuleActionCapped)
	require.Len(t, facts, 1)
	assert.Equal(t, "capper:steer", facts[0].Object)
	assert.Equal(t, "rule_engine", facts[0].Source)

	evaluateEntity(t, watcher, at(10*time.Second))
	assert.Equal(t, []string{"reacted"}, steps.take(), "the watcher's on_enter runs on the fact")
}
