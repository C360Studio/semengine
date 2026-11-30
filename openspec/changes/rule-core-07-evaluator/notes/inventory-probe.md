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

## P1-P4 (a probe test in package `rule` of the pin copy, removed after the run)

```go
func TestPR7ProbeCooldownGatesTheMatch(t *testing.T) {
    r := &ExpressionRule{id: "cool", enabled: true, cooldown: time.Hour, lastTriggered: time.Now(),
        evaluator: expression.NewExpressionEvaluator(), logic: "and",
        conditions: []expression.ConditionExpression{{Field: "a.b.c", Operator: "eq", Value: "x"}}}
    st := &gtypes.EntityState{ID: "o.p.s.d.t.i", Triples: []message.Triple{{Subject: "o.p.s.d.t.i", Predicate: "a.b.c", Object: "x"}}}
    got := r.EvaluateEntityState(context.Background(), st)
    r.lastTriggered = time.Time{}
    outside := r.EvaluateEntityState(context.Background(), st)
    exec := &mockActionExecutor{}
    ev := NewStatefulEvaluator(NewStateTracker(newMockKVBucket(), slog.Default()), exec, slog.Default())
    def := Definition{ID: "cool", Type: "expression",
        OnEnter: []Action{{Type: ActionTypePublish, Subject: "test.entered", MaxIterations: intPtr(0)}},
        OnExit:  []Action{{Type: ActionTypePublish, Subject: "test.exited"}}}
    // evaluate true, then got, then outside
}
// P2: an executor returning context.DeadlineExceeded, driveEntries(..., 5).
// P3: on_enter a, deny (returns *DenyVerdict), c.
// P4: a bucket whose Put fails once, then evaluate twice matching.
```

Output:

```text
P1 inside cooldown match=false, outside cooldown match=true
P1 transitions "entered" "exited" "entered"; on_enter=2 on_exit=1
P2 executes=3 action_iterations=map[9b9ff31238769ccd:3] iteration=5
P3 transition="entered" err=<nil> calls=[a deny] saved matching=true counts=map[ace3945e2d810701:1 ee8dd693f8a08ff3:1]
P4 first="entered" err=put rule state: context canceled; second="entered"; on_enter=2
```
