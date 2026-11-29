//go:build integration

package rule

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/semantictest"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/projection"
)

// Requirement: rule-actions/"A reconcile replaces the rules' statements of one
// group", through a real projection client and graph-ingest.
func TestReconcileAction(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t)
	contracts := reconcileTestContracts()
	reconciler, err := projection.NewMutationClient(projection.MutationClientConfig{NATS: s.client, Contracts: contracts})
	require.NoError(t, err)
	h := reconcileHandlers(t, contracts)
	executor, err := newActionExecutor(h, executorDeps{publisher: &standInPublisher{}, kv: &standInKV{}, reconciler: reconciler})
	require.NoError(t, err)
	entity := func(serial string) string {
		return semantictest.EntityID(t, "c360", "platform1", "robotics", "mav1", "drone", serial)
	}
	fire := func(t *testing.T, action, id string, iteration int, message map[string]any) {
		t.Helper()
		rule, err := loadOneAction(t, h, action)
		require.NoError(t, err)
		require.NoError(t, executor.run(t.Context(), "r1", rule.onEnter[0], &ExecutionContext{
			EntityID: id, State: &MatchState{RuleID: "r1", Iteration: iteration}, MessageData: message,
		}))
	}
	bySource := func(t *testing.T, id, predicate string) map[string][]any {
		t.Helper()
		held := make(map[string][]any)
		for _, statement := range s.statementsOf(t, id, predicate) {
			held[statement.Source] = append(held[statement.Source], statement.Object)
		}
		return held
	}

	t.Run("a replace writes the rule's statement and leaves another source's", func(t *testing.T) {
		id := entity("201")
		s.create(t, id, message.Triple{Predicate: reconcilePredicate, Object: "theirs"})
		action := reconcileAction(reconcilePredicate, "$message.value")

		fire(t, action, id, 1, map[string]any{"value": "old"})
		assert.Equal(t, map[string][]any{otherSource: {"theirs"}, "rule_engine": {"old"}}, bySource(t, id, reconcilePredicate))

		fire(t, action, id, 2, map[string]any{"value": "new"})
		assert.Equal(t, map[string][]any{otherSource: {"theirs"}, "rule_engine": {"new"}}, bySource(t, id, reconcilePredicate))
	})

	t.Run("a clear removes the rule statements of the whole group and nothing else", func(t *testing.T) {
		id := entity("202")
		s.create(t, id, message.Triple{Predicate: reconcilePredicate, Object: "theirs"})
		for predicate, object := range map[string]string{
			reconcilePredicate: "a", reconcileSibling: "b", displayPredicate: "label",
		} {
			require.NoError(t, s.writer.add(t.Context(), "r1", id, predicate, object))
		}
		before := s.read(t, id).Entity

		fire(t, reconcileAction(reconcilePredicate, ""), id, 1, nil)
		assert.Equal(t, map[string][]any{otherSource: {"theirs"}}, bySource(t, id, reconcilePredicate))
		assert.Empty(t, bySource(t, id, reconcileSibling))
		assert.Equal(t, map[string][]any{"rule_engine": {"label"}}, bySource(t, id, displayPredicate), "another group is unchanged")
		assert.Equal(t, map[string][]any{otherSource: {"seeded"}}, bySource(t, id, conditionPredicate))
		assert.Len(t, s.read(t, id).Entity.Triples, len(before.Triples)-2, "only the two rule statements of the group went")
	})
}
