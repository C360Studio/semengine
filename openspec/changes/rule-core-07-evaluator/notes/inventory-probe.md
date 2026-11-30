# Inventory probe: rule-core-07-evaluator

Pin copy: `git archive 8b99efe9` of the local SemStreams clone into a scratch directory (local only).

## Carried tests

```text
R='^(TestActionMaxIterations_|TestActionLoopMaxIterations_|TestShouldFireAction|TestFireEveryNEvents_|TestActionGatePass|TestValidateDefinition_FireEveryNEvents|TestApplyRuleChanges_SyncsRuleDefinitions|TestPerRuleRevisionTracking|TestRevisionSkipIsOneTime|TestMultipleRevisionsPerRule|TestTrackRuleRevisionIgnoresZeroArgs|TestShouldSkipRuleHandlesMissingEntries|TestPruneStaleRevisions|TestEvaluatePersistsMatchState|TestStatefulEvaluator_|TestRunActions_|TestStatefulRule_|TestStateTracker_EntityPairKey|TestRuleRuntime|TestAwaitEntityBorrowSettlement|TestEntityEvaluationFence)'
GOFLAGS=-mod=mod GOPROXY=off go test -race -count=1 -cpu 1 -run "$R" ./processor/rule/
ok  github.com/c360studio/semstreams/processor/rule  1.464s
GOFLAGS=-mod=mod GOPROXY=off go test -count=5 -cpu 1 -shuffle on -run "$R" -v ./processor/rule/
-test.shuffle 1796002032811918000
ok  github.com/c360studio/semstreams/processor/rule  0.354s
(62 top-level tests)
```

Test text: `grep -n 'time.Sleep\|\.Skip(\|Skipf\|SkipNow'` over the 11 PR 7 test files: 0.

## P1-P4

A probe test in package `rule` of the pin copy, saved as `processor/rule/zz_pr7_probe_test.go` (it reuses the pin's
`mockKVBucket`, `mockActionExecutor`, `driveEntries` and `intPtr`), run, then removed:

```text
GOFLAGS=-mod=mod GOPROXY=off go test -count=1 -run 'TestPR7Probe' -v ./processor/rule/
```

The file, verbatim:

```go
package rule

import (
    "context"
    "log/slog"
    "testing"
    "time"

    gtypes "github.com/c360studio/semstreams/graph"
    "github.com/c360studio/semstreams/message"
    "github.com/c360studio/semstreams/processor/rule/expression"
)

// P1: inside its cooldown an expression rule reports no match, so a rule that
// was matching exits and its on_exit runs inside its own cooldown.
func TestPR7ProbeCooldownGatesTheMatch(t *testing.T) {
    r := &ExpressionRule{id: "cool", enabled: true, cooldown: time.Hour, lastTriggered: time.Now(),
        evaluator: expression.NewExpressionEvaluator(), logic: "and",
        conditions: []expression.ConditionExpression{{Field: "a.b.c", Operator: "eq", Value: "x"}}}
    st := &gtypes.EntityState{ID: "o.p.s.d.t.i", Triples: []message.Triple{{Subject: "o.p.s.d.t.i", Predicate: "a.b.c", Object: "x"}}}
    got := r.EvaluateEntityState(context.Background(), st)
    r.lastTriggered = time.Time{}
    outside := r.EvaluateEntityState(context.Background(), st)
    t.Logf("P1 inside cooldown match=%v, outside cooldown match=%v", got, outside)

    exec := &mockActionExecutor{}
    ev := NewStatefulEvaluator(NewStateTracker(newMockKVBucket(), slog.Default()), exec, slog.Default())
    def := Definition{ID: "cool", Type: "expression",
        OnEnter: []Action{{Type: ActionTypePublish, Subject: "test.entered", MaxIterations: intPtr(0)}},
        OnExit:  []Action{{Type: ActionTypePublish, Subject: "test.exited"}}}
    ctx := context.Background()
    tr1, _ := ev.Evaluate(ctx, Evaluation{Rule: def, EntityID: "o.p.s.d.t.i", CurrentlyMatching: true})
    tr2, _ := ev.Evaluate(ctx, Evaluation{Rule: def, EntityID: "o.p.s.d.t.i", CurrentlyMatching: got})
    tr3, _ := ev.Evaluate(ctx, Evaluation{Rule: def, EntityID: "o.p.s.d.t.i", CurrentlyMatching: outside})
    t.Logf("P1 transitions %q %q %q; on_enter=%d on_exit=%d", tr1, tr2, tr3, exec.onEnterCalls, exec.onExitCalls)
}

// P2: the firing count is taken before the action runs, so a failed action
// uses up its cap; and the count survives exit and re-entry.
func TestPR7ProbeFailedActionCountsAgainstCap(t *testing.T) {
    exec := &plainFailExec{}
    ev := NewStatefulEvaluator(NewStateTracker(newMockKVBucket(), slog.Default()), exec, slog.Default())
    def := Definition{ID: "fail", Type: "expression", OnEnter: []Action{{Type: ActionTypePublish, Subject: "s"}}}
    st := driveEntries(t, ev, def, "e1", 5)
    t.Logf("P2 executes=%d action_iterations=%v iteration=%d", exec.calls, st.ActionIterations, st.Iteration)
}

type plainFailExec struct{ calls int }

func (f *plainFailExec) Execute(context.Context, Action, *ExecutionContext) error {
    f.calls++
    return context.DeadlineExceeded
}

// P3: a deny stops the list; the state is saved and the deny's cap count taken.
type denyFirst struct{ calls []string }

func (d *denyFirst) Execute(_ context.Context, a Action, _ *ExecutionContext) error {
    d.calls = append(d.calls, a.Subject)
    if a.Subject == "deny" {
        return &DenyVerdict{RuleID: "r", Reason: "no"}
    }
    return nil
}

func TestPR7ProbeDenyStopsList(t *testing.T) {
    exec := &denyFirst{}
    bucket := newMockKVBucket()
    ev := NewStatefulEvaluator(NewStateTracker(bucket, slog.Default()), exec, slog.Default())
    def := Definition{ID: "deny", Type: "expression", OnEnter: []Action{
        {Type: ActionTypePublish, Subject: "a"}, {Type: ActionTypePublish, Subject: "deny"}, {Type: ActionTypePublish, Subject: "c"}}}
    tr, err := ev.Evaluate(context.Background(), Evaluation{Rule: def, EntityID: "e1", CurrentlyMatching: true})
    st, _ := ev.stateTracker.Get(context.Background(), "deny", "e1")
    t.Logf("P3 transition=%q err=%v calls=%v saved matching=%v counts=%v", tr, err, exec.calls, st.IsMatching, st.ActionIterations)
}

// P4: a store write failure after the actions returns the error; actions ran.
func TestPR7ProbePersistFailure(t *testing.T) {
    exec := &mockActionExecutor{}
    bucket := &failPutBucket{mockKVBucket: newMockKVBucket()}
    ev := NewStatefulEvaluator(NewStateTracker(bucket, slog.Default()), exec, slog.Default())
    def := Definition{ID: "pf", Type: "expression", OnEnter: []Action{{Type: ActionTypePublish, Subject: "test.entered"}}}
    bucket.fail = true
    tr, err := ev.Evaluate(context.Background(), Evaluation{Rule: def, EntityID: "e1", CurrentlyMatching: true})
    bucket.fail = false
    tr2, _ := ev.Evaluate(context.Background(), Evaluation{Rule: def, EntityID: "e1", CurrentlyMatching: true})
    t.Logf("P4 first=%q err=%v; second=%q; on_enter=%d", tr, err, tr2, exec.onEnterCalls)
}

type failPutBucket struct {
    *mockKVBucket
    fail bool
}

func (b *failPutBucket) Put(ctx context.Context, key string, value []byte) (uint64, error) {
    if b.fail {
        return 0, context.Canceled
    }
    return b.mockKVBucket.Put(ctx, key, value)
}
```

Output:

```text
P1 inside cooldown match=false, outside cooldown match=true
P1 transitions "entered" "exited" "entered"; on_enter=2 on_exit=1
P2 executes=3 action_iterations=map[9b9ff31238769ccd:3] iteration=5
P3 transition="entered" err=<nil> calls=[a deny] saved matching=true counts=map[ace3945e2d810701:1 ee8dd693f8a08ff3:1]
P4 first="entered" err=put rule state: context canceled; second="entered"; on_enter=2
```

## P5

A second probe test in the same package, saved as `processor/rule/zz_pr7_probe5_test.go`, run, then removed:

```text
GOFLAGS=-mod=mod GOPROXY=off go test -count=1 -run 'TestPR7ProbeRecoveryAtSavedRevision' -v ./processor/rule/
```

The file, verbatim:

```go
package rule

import (
    "context"
    "log/slog"
    "testing"
)

// P5: a saved match at revision 7; a bootstrap at the same revision is skipped
// by the revision guard before recovery is considered; a newer one recovers.
func TestPR7ProbeRecoveryAtSavedRevision(t *testing.T) {
    exec := &mockActionExecutor{}
    ev := NewStatefulEvaluator(NewStateTracker(newMockKVBucket(), slog.Default()), exec, slog.Default())
    def := Definition{ID: "rec", Type: "expression",
        OnEnter:    []Action{{Type: ActionTypePublish, Subject: "test.entered", MaxIterations: intPtr(0)}},
        OnRecovery: []Action{{Type: ActionTypePublish, Subject: "test.recovery", MaxIterations: intPtr(0)}}}
    ctx := context.Background()
    live7, _ := ev.Evaluate(ctx, Evaluation{Rule: def, EntityID: "e1", CurrentlyMatching: true, Revision: 7})
    boot7, _ := ev.Evaluate(ctx, Evaluation{Rule: def, EntityID: "e1", CurrentlyMatching: true, Revision: 7, Bootstrap: true})
    boot8, _ := ev.Evaluate(ctx, Evaluation{Rule: def, EntityID: "e1", CurrentlyMatching: true, Revision: 8, Bootstrap: true})
    t.Logf("P5 live7=%q boot7=%q boot8=%q on_enter=%d recovery=%d",
        live7, boot7, boot8, exec.onEnterCalls, exec.executeCallCount-exec.onEnterCalls)
}
```

Output:

```text
P5 live7="entered" boot7="" boot8="entered" on_enter=1 recovery=1
```
