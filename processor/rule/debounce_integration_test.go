//go:build integration

package rule

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/internal/revcoalesce"
)

// noWindow is a debounce window far past go test's deadline: no window ends during a test, so
// the test hands what is folded to the processor's own batch callback, as the end of a window
// would, once an ordering event shows the writes were folded.
const noWindow = 3_600_000

// foldedRule is an enabled entity rule on drones matching while test.status.level is 2 or more,
// whose on_enter and while_true each run one seenType action: each evaluation that matches
// records the level it saw once.
func foldedRule(id string) string {
	seen := fmt.Sprintf(`[{"type": %q, "max_iterations": 0}]`, seenType)
	return fmt.Sprintf(`{"id": %q, "type": "expression", "entity": {"pattern": %q},
	  "conditions": [{"field": %q, "operator": "gte", "value": 2}], "on_enter": %s, "while_true": %s}`,
		id, testEntityPattern, conditionPredicate, seen, seen)
}

// startDebounced builds and starts the rig's processor with only the entity input and
// debounce_delay_ms window, and waits until its replay is over, so every later write is live.
func (r *entityRig) startDebounced(t *testing.T, window int, rules ...string) *entityInput {
	t.Helper()
	p := r.build(t, nil, map[string]any{"debounce_delay_ms": window}, rules...)
	require.NoError(t, p.Start(t.Context()))
	awaitBootstrap(t, r.client, readiness.RuleKey(testPackID))
	in := r.run(t).entity
	require.NotNil(t, in.coalescer, "debounce_delay_ms %d builds no coalescer", window)
	return in
}

// awaitFolded deletes sentinel, a drone no other step writes, and waits until n entity updates
// are counted. A delete is never folded: it goes to its lane at once, and Deliver handles entries
// one at a time in order, so once the sentinel's job has been counted every write before it has
// been folded.
func awaitFolded(t *testing.T, r *entityRig, sentinel string, n float64) {
	t.Helper()
	r.del(t, sentinel)
	awaitEntityUpdates(t, r.p, n)
}

// Requirement: rule-processor/"Entity updates can be folded", scenario "Three quick writes".
func TestDebounceFoldsUpdates(t *testing.T) {
	// Three writes of one entity in one window are folded: none is evaluated before the window's
	// end, and the batch the window's end hands over, the greatest revision, is evaluated once,
	// over the third. That the coalescer keeps the greatest revision is its own test's.
	t.Run("three quick writes", func(t *testing.T) {
		rig := newEntityRig(t)
		in := rig.startDebounced(t, noWindow, foldedRule("folded"))
		id := drone("001")
		rig.put(t, id, 2)
		rig.put(t, id, 3)
		third := rig.put(t, id, 4)
		awaitFolded(t, rig, drone("900"), 1)
		assert.Empty(t, rig.seen.seen(), "a folded write was evaluated before its window ended")

		in.submitBatch(t.Context(), []revcoalesce.Entry{{Key: id, Revision: third}})
		rig.awaitIndexed(t, third)
		assert.Equal(t, []string{"4"}, rig.seen.seen(), "one evaluation, over the third write")
		awaitEntityUpdates(t, rig.p, 2)
	})

	// The window's end hands the fold to the entity's lane through the processor's callback.
	t.Run("a window's end hands the fold to its lane", func(t *testing.T) {
		rig := newEntityRig(t)
		rig.startDebounced(t, 10, foldedRule("folded"))
		rig.awaitIndexed(t, rig.put(t, drone("001"), 3))
		assert.Equal(t, []string{"3"}, rig.seen.seen())
	})

	// A replayed write is not folded: it goes to its lane at once. A gate on its lane, stored with
	// it, is deleted after the replay, and its exit runs on that lane after the replayed write's
	// job.
	t.Run("a replayed write is not folded", func(t *testing.T) {
		rig := newEntityRig(t)
		id := drone("001")
		gated := gateOnLaneOf(t, id)
		replayed := rig.put(t, id, 3)
		rig.put(t, gated, 3)
		rig.startDebounced(t, noWindow, foldedRule("folded"),
			entityLevelRule("gate", gatePattern, map[string]string{"on_exit": "gate-exit"}))
		rig.del(t, gated)
		_, err := probe.Await(t.Context(), func(context.Context) ([]actionRun, error) { return rig.script.recorded(), nil },
			func(runs []actionRun) bool { return len(runs) > 0 })
		require.NoError(t, err)

		// No window ends during the test, so a folded write would never have been evaluated.
		assert.GreaterOrEqual(t, rig.follower(t).Indexed(), replayed)
		assert.Equal(t, []string{"3"}, rig.seen.seen())
	})

	// A delete goes to the lane at once, and completing it completes the folded write's revision,
	// which no window hands over during the test.
	t.Run("a delete drops its key's folded write", func(t *testing.T) {
		rig := newEntityRig(t)
		rig.startDebounced(t, noWindow, foldedRule("folded"))
		id := drone("001")
		rig.put(t, id, 3)
		rig.awaitIndexed(t, rig.del(t, id))
		assert.Empty(t, rig.seen.seen())
	})
}
