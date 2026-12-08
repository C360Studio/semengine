package rule

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/service"
)

// The composition root hands a pack its reconciler through this seam.
var _ service.ProjectionBinder = (*Processor)(nil)

var _ component.LifecycleComponent = (*Processor)(nil)

// reconcilingRule is a disabled rule whose one on_enter action reconciles a
// predicate of the reconcile tests' contract. It declares every predicate the
// rule and the contract name, so a test using it runs alone.
func reconcilingRule(t *testing.T) []any {
	t.Helper()
	declareTestPredicates()
	reconcileTestContracts()
	return []any{rawRule(t, ruleWithAction("reconciles", reconcileAction(reconcilePredicate, "retired")))}
}

// buildWithContracts builds a processor whose pack has the reconcile tests'
// contract, declared.
func buildWithContracts(t *testing.T) *Processor {
	t.Helper()
	declareTestPredicates()
	return mustBuild(t, configJSON(t, map[string]any{
		"inline_rules": reconcilingRule(t), "projection_contracts": reconcileTestContracts(),
	}))
}

// Requirement: rule-processor/"The rule pack's binding is handed over once,
// before Start". ProjectionBindings returns the pack ID and the contracts
// worked out at construction, declared or derived, as a copy a caller's edit
// cannot reach; PreflightProjectionMutations has nothing left to do.
func TestProjectionBindings(t *testing.T) {
	declareTestPredicates()
	contracts := reconcileTestContracts()

	declared := buildWithContracts(t)
	require.NoError(t, declared.PreflightProjectionMutations())
	pack, got := declared.ProjectionBindings()
	require.Equal(t, testPackID, pack)
	require.Equal(t, contracts, got)

	got[0].Name = "renamed"
	got[0].Groups[0].Predicates[0] = "mutated.outside.snapshot"
	got[0].BirthPredicates[0] = "mutated.birth"
	_, again := declared.ProjectionBindings()
	require.Equal(t, contracts, again, "a caller's edit changes nothing the processor holds")

	derived := mustBuild(t, configJSON(t, map[string]any{"inline_rules": reconcilingRule(t)}))
	require.NoError(t, derived.PreflightProjectionMutations())
	pack, got = derived.ProjectionBindings()
	require.Equal(t, testPackID, pack)
	require.Len(t, got, 1)
	require.Equal(t, reconcileContract, got[0].Name)
	require.Equal(t, []string{reconcilePredicate}, got[0].Groups[0].Predicates)

	none := mustBuild(t, configJSON(t, nil))
	pack, got = none.ProjectionBindings()
	require.Equal(t, testPackID, pack)
	require.Empty(t, got)
}

// Requirement: rule-processor/"The rule pack's binding is handed over once,
// before Start". SetPredicateReconciler refuses, naming the pack, a nil
// reconciler (a nil pointer in the interface included), a pack with no
// contracts, a second call and a call once Start has run, even a Start that
// failed. A refusal sets nothing, so a later valid call is accepted. The
// executor holding the reconciler it was built with is
// TestSetPredicateReconciler, on NATS.
func TestSetPredicateReconcilerRefuses(t *testing.T) {
	t.Run("a nil reconciler", func(t *testing.T) {
		p := buildWithContracts(t)
		requireRefusal(t, p.SetPredicateReconciler(nil), testPackID, "nil")
		var typedNil *standInReconciler
		requireRefusal(t, p.SetPredicateReconciler(typedNil), testPackID, "nil")
		require.NoError(t, p.SetPredicateReconciler(&standInReconciler{}))
	})
	t.Run("a pack with no contracts", func(t *testing.T) {
		p := mustBuild(t, configJSON(t, nil))
		requireRefusal(t, p.SetPredicateReconciler(&standInReconciler{}), testPackID, "no projection contracts")
	})
	t.Run("a second call", func(t *testing.T) {
		p := buildWithContracts(t)
		require.NoError(t, p.SetPredicateReconciler(&standInReconciler{}))
		requireRefusal(t, p.SetPredicateReconciler(&standInReconciler{}), testPackID, "already")
	})
	t.Run("a call after Start", func(t *testing.T) {
		p := buildWithContracts(t)
		require.NoError(t, p.Initialize())
		requireRefusal(t, p.Start(t.Context()), `"`+testPackID+`"`, "no predicate reconciler")
		requireRefusal(t, p.SetPredicateReconciler(&standInReconciler{}), testPackID, "started")
	})
}

// TestProcessorLifecycleWithoutServer: the shell's refusals, and a Start that
// cannot acquire RULE_STATE (the client never connected) fails holding
// nothing, after which Stop is a no-op and a second Start is refused.
func TestProcessorLifecycleWithoutServer(t *testing.T) {
	p := mustBuild(t, configJSON(t, nil))
	require.Error(t, p.Start(t.Context()), "Start before Initialize is refused")
	require.NoError(t, p.Initialize())
	var nilCtx context.Context
	require.Error(t, p.Start(nilCtx))
	require.Error(t, p.Stop(nilCtx))

	err := p.Start(t.Context())
	require.Error(t, err)
	require.Contains(t, err.Error(), "RULE_STATE")
	assert.Nil(t, p.executor, "a failed Start holds no executor")
	assert.Nil(t, p.states, "a failed Start holds no rule state")
	assert.False(t, p.Health().Healthy)
	assert.Equal(t, component.HealthStopped, p.Health().Status)
	assert.Equal(t, component.FlowMetrics{}, p.DataFlow())

	require.NoError(t, p.Stop(t.Context()))
	require.NoError(t, p.Stop(t.Context()))
	require.Error(t, p.Start(t.Context()), "the processor starts once")
}

// TestBindingOrderedWithStart: a SetPredicateReconciler racing Start is either
// ordered before Start reads the binding, and accepted, or after, and
// refused; never accepted after Start went on without it. Start fails either
// way here (the client never connects), and its error says which: the
// missing reconciler when the call lost, the bucket when it won. Health,
// DataFlow and ProjectionBindings are read throughout; run under -race.
func TestBindingOrderedWithStart(t *testing.T) {
	declareTestPredicates()
	for range 20 {
		p := buildWithContracts(t)
		require.NoError(t, p.Initialize())
		var setErr, startErr error
		var wg sync.WaitGroup
		wg.Go(func() { setErr = p.SetPredicateReconciler(&standInReconciler{}) })
		wg.Go(func() { startErr = p.Start(t.Context()) })
		wg.Go(func() {
			for range 50 {
				_ = p.Health()
				_ = p.DataFlow()
				_, _ = p.ProjectionBindings()
			}
		})
		// Both calls have returned, and with them what they wrote, once Wait does.
		wg.Wait()
		require.Error(t, startErr)
		lostToStart := strings.Contains(startErr.Error(), "no predicate reconciler")
		if setErr == nil {
			assert.False(t, lostToStart, "the accepted reconciler reached Start: %v", startErr)
		} else {
			assert.True(t, lostToStart, "the refused call came after Start read the binding: set %v, start %v", setErr, startErr)
		}
	}
}
