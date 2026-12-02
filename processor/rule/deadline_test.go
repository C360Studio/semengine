package rule

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
)

// armedTimer is one timer the fake armer was asked to publish, with the
// labels of the steps that had run when it was.
type armedTimer struct {
	rule, entity string
	pending      PendingDeadline
	ranBefore    []string
}

// fakeArmer records each arm and fails while fail is set. Safe for
// concurrent use.
type fakeArmer struct {
	mu    sync.Mutex
	steps *stepHandler
	armed []armedTimer
	fail  error
}

func (a *fakeArmer) arm(_ context.Context, ruleID, entityID string, pending PendingDeadline, _ time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fail != nil {
		return a.fail
	}
	a.steps.mu.Lock()
	ran := append([]string(nil), a.steps.ran...)
	a.steps.mu.Unlock()
	a.armed = append(a.armed, armedTimer{rule: ruleID, entity: entityID, pending: pending, ranBefore: ran})
	return nil
}

func (a *fakeArmer) take() []armedTimer {
	a.mu.Lock()
	defer a.mu.Unlock()
	armed := a.armed
	a.armed = nil
	return armed
}

// newDeadlineHarness is newEvalHarness with a fake armer as the executor's
// deadline publisher.
func newDeadlineHarness(t *testing.T) (*evalHarness, *fakeArmer) {
	t.Helper()
	h := newEvalHarness(t, HandlerConfig{}, nil)
	armer := &fakeArmer{steps: h.steps}
	deps := h.executor.deps
	deps.deadlines = armer
	executor, err := newActionExecutor(h.handlers, deps)
	require.NoError(t, err)
	h.executor = executor
	return h, armer
}

// lingerRule matches while test.status.level is 2 or more, with a ten-minute
// deadline; each list holds one uncapped step labelled for its list, and the
// deadline list a capped one.
const lingerRule = `{"id": "linger", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
  "deadline": "10m",
  "on_enter": [{"type": "test_step", "id": "enter", "label": "enter", "max_iterations": 0}],
  "while_true": [{"type": "test_step", "id": "while", "label": "while", "max_iterations": 0}],
  "on_exit": [{"type": "test_step", "id": "exit", "label": "exit", "max_iterations": 0}],
  "on_recovery": [{"type": "test_step", "id": "recover", "label": "recover", "max_iterations": 0}],
  "on_deadline": [{"type": "test_step", "id": "late", "label": "late", "max_iterations": 1}]}`

// Requirement: rule-state/"The record keeps the pending deadline" and
// rule-firing/"An entry arms its deadline before its actions".
func TestDeadlineRecordStep(t *testing.T) {
	const deadline = 10 * time.Minute

	t.Run("an entry arms the pair before on_enter and records it", func(t *testing.T) {
		h, armer := newDeadlineHarness(t)
		r := h.load(t, lingerRule)
		ev := atLevel(t, 3, 5)
		h.mustEvaluate(t, r, ev)

		want := PendingDeadline{EntityRevision: 5, Due: ev.now.Add(deadline)}
		armed := armer.take()
		require.Len(t, armed, 1)
		assert.Equal(t, "linger", armed[0].rule)
		assert.Equal(t, ev.key, armed[0].entity)
		assert.True(t, want.Due.Equal(armed[0].pending.Due))
		assert.Equal(t, want.EntityRevision, armed[0].pending.EntityRevision)
		assert.Empty(t, armed[0].ranBefore, "no on_enter action ran before the timer was armed")
		assert.Equal(t, []string{"enter"}, h.steps.take())

		rec, ok := h.record(t, r, ev.key)
		require.True(t, ok)
		require.NotNil(t, rec.PendingDeadline)
		assert.Equal(t, uint64(5), rec.PendingDeadline.EntityRevision)
		assert.True(t, want.Due.Equal(rec.PendingDeadline.Due))
	})

	t.Run("while-true and recovery keep the pair; an exit clears it", func(t *testing.T) {
		h, armer := newDeadlineHarness(t)
		r := h.load(t, lingerRule)
		entry := atLevel(t, 3, 5)
		h.mustEvaluate(t, r, entry)
		armed := armer.take()
		require.Len(t, armed, 1)
		pending := armed[0].pending

		h.mustEvaluate(t, r, atLevel(t, 4, 6))
		rec, _ := h.record(t, r, entry.key)
		require.NotNil(t, rec.PendingDeadline)
		assert.Equal(t, pending.EntityRevision, rec.PendingDeadline.EntityRevision, "while-true keeps the pair")
		assert.True(t, pending.Due.Equal(rec.PendingDeadline.Due))

		recovery := atLevel(t, 4, 6)
		recovery.bootstrap = true
		got := h.mustEvaluate(t, r, recovery)
		require.Equal(t, fireRecovery, got.kind, "the bootstrap snapshot recovers")
		rec, _ = h.record(t, r, entry.key)
		require.NotNil(t, rec.PendingDeadline)
		assert.Equal(t, pending.EntityRevision, rec.PendingDeadline.EntityRevision, "recovery keeps the pair")
		assert.True(t, pending.Due.Equal(rec.PendingDeadline.Due))
		assert.Empty(t, armer.take(), "neither while-true nor recovery arms a timer")

		h.mustEvaluate(t, r, atLevel(t, 1, 7))
		rec, _ = h.record(t, r, entry.key)
		assert.Nil(t, rec.PendingDeadline, "an exit clears the pending deadline")
		assert.Empty(t, armer.take(), "an exit sends nothing")

		reentry := atLevel(t, 3, 8)
		h.mustEvaluate(t, r, reentry)
		armed = armer.take()
		require.Len(t, armed, 1, "entering again arms a fresh timer")
		assert.Equal(t, uint64(8), armed[0].pending.EntityRevision)
		rec, _ = h.record(t, r, entry.key)
		require.NotNil(t, rec.PendingDeadline)
		assert.Equal(t, uint64(8), rec.PendingDeadline.EntityRevision)
	})

	t.Run("a failed arm runs no action and saves nothing", func(t *testing.T) {
		h, armer := newDeadlineHarness(t)
		r := h.load(t, lingerRule)
		armer.fail = errs.WrapTransient(errors.New("no responders"), "test", "arm", "publish")
		ev := atLevel(t, 3, 5)
		got, err := h.evaluate(t, r, ev)
		require.Error(t, err)
		assert.True(t, errs.IsTransient(err), "a failed arm is transient: %v", err)
		assert.Nil(t, got.save)
		assert.False(t, got.fired.attempted())
		assert.Empty(t, h.steps.take(), "no on_enter action ran")
		_, ok := h.record(t, r, ev.key)
		assert.False(t, ok, "no record was saved")
	})

	t.Run("a rule without a deadline arms nothing and stores no pair", func(t *testing.T) {
		h, armer := newDeadlineHarness(t)
		r := h.load(t, listsRule)
		ev := atLevel(t, 3, 5)
		h.mustEvaluate(t, r, ev)
		assert.Empty(t, armer.take())
		rec, _ := h.record(t, r, ev.key)
		assert.Nil(t, rec.PendingDeadline)
	})

	t.Run("a retried entry replaces the pair; the first try's firing is stale", func(t *testing.T) {
		// A save that fails after the arm leaves the timer armed and no
		// record. The retry evaluates the same revision later and arms
		// again: the pair differs only in its due time, and the first try's
		// firing must not run on_deadline before the recorded entry's
		// deadline.
		h, armer := newDeadlineHarness(t)
		r := h.load(t, lingerRule)
		first := atLevel(t, 3, 5)
		got, err := h.executor.recordStep(t.Context(), r, nil, first)
		require.NoError(t, err)
		require.NotNil(t, got.save, "the try had a record to save; the test drops it, as a failed save does")

		retry := first
		retry.now = first.now.Add(time.Minute)
		h.mustEvaluate(t, r, retry)
		armed := armer.take()
		require.Len(t, armed, 2, "the try and the retry each armed a timer")
		rec, ok := h.record(t, r, first.key)
		require.True(t, ok)

		earlier := deadlineFiring{RuleID: "linger", EntityID: first.key, EntityRevision: 5, Due: armed[0].pending.Due}
		recorded := deadlineFiring{RuleID: "linger", EntityID: first.key, EntityRevision: 5, Due: armed[1].pending.Due}
		assert.Equal(t, outcomeStale, deadlineVerdict(r, &rec, earlier, 5), "the first try's firing is stale")
		assert.Equal(t, outcomeFire, deadlineVerdict(r, &rec, recorded, 5), "the recorded entry's firing fires")
		assert.Equal(t, outcomeStale, deadlineVerdict(r, &rec, recorded, 0),
			"a firing for an entity that is gone is stale, its delete evaluated or not")
	})

	t.Run("a capped deadline action is skipped and FiredAt is unchanged", func(t *testing.T) {
		h, _ := newDeadlineHarness(t)
		r := h.load(t, lingerRule)
		runDue := func(now time.Time) {
			t.Helper()
			rec, ok := h.record(t, r, droneID(t))
			require.True(t, ok)
			var attempted bool
			entity := entityWith(rec.EntityKey, message.Triple{Predicate: conditionPredicate, Object: 3})
			next, _, err := h.executor.runDeadline(t.Context(), r, rec, entity, now, &attempted)
			require.NoError(t, err)
			assert.Nil(t, next.PendingDeadline, "running on_deadline clears the pending deadline")
			assert.True(t, rec.FiredAt.Equal(next.FiredAt), "on_deadline leaves FiredAt as the entry set it")
			h.put(t, next)
		}

		h.mustEvaluate(t, r, atLevel(t, 3, 5))
		h.steps.take()
		runDue(at(time.Hour))
		assert.Equal(t, []string{"late"}, h.steps.take(), "the first deadline runs the capped action")

		h.mustEvaluate(t, r, atLevel(t, 1, 6))
		h.mustEvaluate(t, r, atLevel(t, 3, 7))
		assert.Equal(t, []string{"exit", "enter"}, h.steps.take())
		runDue(at(2 * time.Hour))
		assert.Empty(t, h.steps.take(), "the next deadline skips the action at its cap")
	})

	t.Run("a record copy shares no pending deadline", func(t *testing.T) {
		rec := MatchState{PendingDeadline: &PendingDeadline{EntityRevision: 3, Due: at(time.Minute)}}
		copied := cloneRecord(rec)
		copied.PendingDeadline.EntityRevision = 9
		assert.Equal(t, uint64(3), rec.PendingDeadline.EntityRevision)
	})

}

// A firing's body is the decoder's whole input from the stream: it is
// refused unless it is exactly one object of the declared keys, each present.
func TestDeadlineFiringDecode(t *testing.T) {
	const valid = `{"rule_id": "linger", "entity_id": "c360.platform1.robotics.mav1.drone.001", "entity_revision": 7,
	  "due": "2026-11-29T12:10:00.5Z"}`
	f, err := decodeDeadlineFiring([]byte(valid))
	require.NoError(t, err)
	assert.Equal(t, deadlineFiring{RuleID: "linger", EntityID: "c360.platform1.robotics.mav1.drone.001",
		EntityRevision: 7, Due: at(10*time.Minute + 500*time.Millisecond)}, f)

	for name, body := range map[string]string{
		"an undeclared key":   `{"rule_id": "linger", "entity_id": "e", "entity_revision": 7, "due": "2026-11-29T12:10:00Z", "x": 1}`,
		"data after":          valid + ` {}`,
		"no rule":             `{"entity_id": "e", "entity_revision": 7, "due": "2026-11-29T12:10:00Z"}`,
		"no entity":           `{"rule_id": "linger", "entity_revision": 7, "due": "2026-11-29T12:10:00Z"}`,
		"no revision":         `{"rule_id": "linger", "entity_id": "e", "due": "2026-11-29T12:10:00Z"}`,
		"no due time":         `{"rule_id": "linger", "entity_id": "e", "entity_revision": 7}`,
		"not an object":       `"linger"`,
		"a negative revision": `{"rule_id": "linger", "entity_id": "e", "entity_revision": -1, "due": "2026-11-29T12:10:00Z"}`,
	} {
		_, err := decodeDeadlineFiring([]byte(body))
		assert.Error(t, err, name)
	}
}

// Requirement: rule-processor/"A deadline rule that becomes live re-arms its
// pending deadlines": a re-armed timer is scheduled at its due time or one
// second from now, whichever is later; an entry's timer at its due time.
func TestArmTime(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 800_000_000, time.UTC)
	floor := now.Add(time.Second) // 12:00:01.800
	for _, tc := range []struct {
		name           string
		due, notBefore time.Time
		want           time.Time
	}{
		{"a re-arm due just ahead waits a second", now.Add(100 * time.Millisecond), floor,
			time.Date(2026, 12, 2, 12, 0, 2, 0, time.UTC)},
		{"a re-arm already overdue waits a second", now.Add(-time.Hour), floor,
			time.Date(2026, 12, 2, 12, 0, 2, 0, time.UTC)},
		{"a re-arm due later keeps its due time", now.Add(5 * time.Second), floor,
			time.Date(2026, 12, 2, 12, 0, 6, 0, time.UTC)},
		{"an entry keeps its due time", now.Add(100 * time.Millisecond), time.Time{},
			time.Date(2026, 12, 2, 12, 0, 1, 0, time.UTC)},
		{"a whole-second due time is not moved", time.Date(2026, 12, 2, 12, 0, 9, 0, time.UTC), floor,
			time.Date(2026, 12, 2, 12, 0, 9, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, armTime(tc.due, tc.notBefore).UTC())
		})
	}
}
