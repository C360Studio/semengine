//go:build integration

package rule

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/internal/revcoalesce"
)

// noWindow is a debounce window far past go test's deadline: no window ends during a test, so
// only the test takes what is folded, as the end of a window would, and hands it to the lanes
// through the processor's own batch callback.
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

// takeUntil takes what in has folded, as the end of a window does, until key is among it at rev,
// and returns all it took.
func takeUntil(t *testing.T, in *entityInput, key string, rev uint64) []revcoalesce.Entry {
	t.Helper()
	var batch []revcoalesce.Entry
	_, err := probe.Await(t.Context(), func(context.Context) (bool, error) {
		batch = append(batch, in.coalescer.Take()...)
		return slices.Contains(batch, revcoalesce.Entry{Key: key, Revision: rev}), nil
	}, func(found bool) bool { return found })
	require.NoError(t, err, "%s at revision %d was never folded", key, rev)
	return batch
}

// Requirement: rule-processor/"Entity updates can be folded", scenario "Three quick writes".
func TestDebounceFoldsUpdates(t *testing.T) {
	// Three writes of one entity in one window are evaluated once, over the third. A gate's
	// delete, which is never folded, follows them: Deliver handles entries one at a time in
	// order, so once the delete's job has run the three writes have been folded.
	t.Run("three quick writes", func(t *testing.T) {
		rig := newEntityRig(t)
		in := rig.startDebounced(t, noWindow, foldedRule("folded"),
			entityLevelRule("gate", gatePattern, map[string]string{"on_exit": "gate-exit"}))
		id := drone("001")
		rig.put(t, id, 2)
		rig.put(t, id, 3)
		third := rig.put(t, id, 4)
		rig.del(t, gate("g1"))
		awaitEntityUpdates(t, rig.p, 1)

		batch := in.coalescer.Take()
		require.Equal(t, []revcoalesce.Entry{{Key: id, Revision: third}}, batch, "the three writes fold to the third")
		in.submitBatch(t.Context(), batch)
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
		in := rig.startDebounced(t, noWindow, foldedRule("folded"),
			entityLevelRule("gate", gatePattern, map[string]string{"on_exit": "gate-exit"}))
		rig.del(t, gated)
		_, err := probe.Await(t.Context(), func(context.Context) ([]actionRun, error) { return rig.script.recorded(), nil },
			func(runs []actionRun) bool { return len(runs) > 0 })
		require.NoError(t, err)

		assert.Empty(t, in.coalescer.Take(), "the replayed write was folded")
		assert.GreaterOrEqual(t, rig.follower(t).Indexed(), replayed)
		assert.Equal(t, []string{"3"}, rig.seen.seen())
	})

	// A delete drops its key's folded write and goes to the lane at once; completing it
	// completes the dropped write's revision too.
	t.Run("a delete drops its key's folded write", func(t *testing.T) {
		rig := newEntityRig(t)
		in := rig.startDebounced(t, noWindow, foldedRule("folded"))
		id := drone("001")
		rig.put(t, id, 3)
		deleted := rig.del(t, id)
		awaitEntityUpdates(t, rig.p, 1)

		assert.Empty(t, in.coalescer.Take(), "the deleted entity's write is still folded")
		rig.awaitIndexed(t, deleted)
		assert.Empty(t, rig.seen.seen())
	})
}
