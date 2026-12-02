package rule

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

func (a *fakeArmer) arm(_ context.Context, ruleID, entityID string, pending PendingDeadline) error {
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

	t.Run("a record copy shares no pending deadline", func(t *testing.T) {
		rec := MatchState{PendingDeadline: &PendingDeadline{EntityRevision: 3, Due: at(time.Minute)}}
		copied := cloneRecord(rec)
		copied.PendingDeadline.EntityRevision = 9
		assert.Equal(t, uint64(3), rec.PendingDeadline.EntityRevision)
	})

}
