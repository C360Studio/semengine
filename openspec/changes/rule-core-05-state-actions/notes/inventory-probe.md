# Pin probe for rule-core-05-state-actions

Pin copy: `git -C <semstreams> archive 8b99efe9 | tar -x -C <scratch>` (local only; the SemStreams repository is not
written). Go 1.26.4 darwin/arm64; Docker 29.9.3. The pin's `go.mod` pins nats.go v1.52.0; this repository pins
v1.55.0. Run by the architect on 2026-11-29.

## 1. The pin's own PR 5 tests

```text
P='TestLifecycle|TestReconcile|TestProjectionTargetIndex|TestConfigPackID|TestConfigUnmarshal|TestRuleProcessorSchemaExposesReconcileSelectors|TestNewConfigRequiresExplicitPackID|TestUpdateKV_|TestLessonLifecycle|TestProcessorProjectionBindings|TestProcessorSetPredicateReconciler|TestDeriveEffectiveProjectionContracts|TestConfigProjectionContractsPresenceRoundTrip|TestHotReloadUsesFrozen|TestOmittedProjectionContracts|TestPatternContainsPattern|TestDerivationDiagnosticsAreStable|TestKVWriterRefuses|TestAction_UpdateKV|TestSubstitutePayloadVariables'
go test -count=1 -race -run "$P" -v ./processor/rule/     # ok 1.661s; 67 top-level --- PASS, 0 --- FAIL
go test -count=5 -cpu=1 -shuffle=on -run "$P" -v ./processor/rule/   # ok; -test.shuffle 1795961586305126000; 335 --- PASS, 0 --- FAIL
```

Test-text rules over the PR 5 test files and `actions_test.go:2830-3128`
(`grep -n -E 'time\.Sleep|\.Skip(f|Now)?\(|//go:build'`): 0 sleeps, 0 skips, 0 build tags. `t.Parallel` appears in
unit files only. Lifecycle suite: not run; nothing carried has `Start` or `Stop`.

## 2. Behaviour probe, unit

The file `processor/rule/zz_pr5_probe_test.go` in the pin copy.

`go test -count=1 -run TestPR5Probe -v ./processor/rule/` printed:

```text
P1 update_kv no writer: err=<nil>
P1 lifecycle_transition no manager: err=lifecycle_transition: no lifecycle.Manager wired on the rule processor (call SetLifecycleManager during component init, or remove the action from the rule)
P1 lifecycle_complete no manager: err=lifecycle_complete: no lifecycle.Manager wired on the rule processor (call SetLifecycleManager during component init, or remove the action from the rule)
P1 reconcile no reconciler: err=reconcile_predicates action requires a predicate reconciler
P2 update_kv unfilled tokens: err=<nil> data={"APP":{"k.$message.missing":{"a":"$message.missing","n":{"b":"x"}}}}
P2 update_kv unfilled bucket, wildcard key: err=<nil> data={"$message.missing":{"a b*>":{"a":1}}}
P2 update_kv bucket filled to ENTITY_STATES: err=update_kv cannot write framework-owned bucket "ENTITY_STATES" (owned by graph-ingest); use the graph mutation APIs
P2 load ValidateDefinition update_kv ENTITY_STATES literal: err=RuleProcessor.ValidateDefinition: validate update_kv bucket ownership failed: rule r on_enter[0] update_kv cannot write framework-owned bucket "ENTITY_STATES" (owned by graph-ingest); use the graph mutation APIs
P3 reconcile ttl: err=<nil> expires_set=true inHour=true source="rule_engine" requestID="rule::acme.ops.robotics.gcs.drone.001:0:36a5f11882817e37"
P4 reconcile unfilled object: err=<nil> desired=$message.missing
P5 derive none: contracts=[] err=<nil>
P5 declared empty envelope: err=r on_enter[0]: explicit projection_contracts is missing derived contract "test-projection"
P5 derive with no entity pattern, firing-entity subject: err=each reconcile_predicates target at r on_enter[0] requires an explicit projection_contracts envelope; unresolved targets are never widened to match-all
P6 lifecycle phase unfilled: err=lifecycle_transition: phase "$message.missing" has unresolved template variables [$message.missing] after substitution (likely a typo or a reference that the trigger didn't carry at fire time)
ok      github.com/c360studio/semstreams/processor/rule    0.321s
```

The pin's reconcile mismatch case is its own test: `TestReconcileRevisionMismatchDoesNotReplayExecutionContext`
(`actions_reconcile_test.go:351-392`) asserts exactly one request after a revision conflict (`:390`).

## 3. Behaviour probe, integration on real NATS

The file `processor/rule/zz_pr5_probe_integration_test.go` in the pin copy.

`go test -tags integration -count=1 -run TestPR5ProbeKVWriter -v ./processor/rule/` printed:

```text
P7 put to absent product bucket: err=<nil> bucket_exists=true history=5
P7 put to ENTITY_STATES: err=update_kv cannot acquire framework-owned bucket "ENTITY_STATES" (owned by graph-ingest); use the graph mutation APIs bucket_exists=false
P7 put with a space in the key: err=kv put a b: nats: invalid key
P7 merge into absent bucket and key: err=<nil>
ok      github.com/c360studio/semstreams/processor/rule    1.517s
```

The last two lines are nats.go v1.52.0 behaviour (the pin's version), not this repository's v1.55.0; the design makes
no claim from them and checks the key with this repository's own validator.

## Probe sources

### zz_pr5_probe_test.go

```go
package rule

import (
    "context"
    "encoding/json"
    "fmt"
    "testing"
    "time"

    "github.com/c360studio/semstreams/pkg/projection"
)

// Probe for rule-core PR 5's inventory: what the pin does, printed.
func TestPR5Probe(t *testing.T) {
    ctx := context.Background()
    // P1: no writer, no manager, no reconciler.
    e := NewActionExecutor(nil)
    ec := &ExecutionContext{EntityID: "acme.ops.robotics.gcs.drone.001", MessageData: map[string]any{"v": "x"}}
    fmt.Printf("P1 update_kv no writer: err=%v\n", e.Execute(ctx, Action{Type: ActionTypeUpdateKV, Bucket: "APP", Key: "k", Payload: map[string]any{"a": 1}}, ec))
    fmt.Printf("P1 lifecycle_transition no manager: err=%v\n", e.Execute(ctx, Action{Type: ActionTypeLifecycleTransition, Workflow: "w", Phase: "p"}, ec))
    fmt.Printf("P1 lifecycle_complete no manager: err=%v\n", e.Execute(ctx, Action{Type: ActionTypeLifecycleComplete}, ec))
    idx, err := buildProjectionTargetIndex(reconcileTestContracts(t))
    if err != nil {
        t.Fatal(err)
    }
    e.setProjectionTargets(idx, nil)
    fmt.Printf("P1 reconcile no reconciler: err=%v\n", e.Execute(ctx, reconcileAction(reconcilePredicate, "ready"), ec))

    // P2: update_kv fills: an unfilled payload token, an unfilled key token, a key nats would refuse.
    kv := newMockKVWriter()
    e2 := NewActionExecutorComplete(nil, nil, nil, kv, testExecutorPlatform())
    err = e2.Execute(ctx, Action{Type: ActionTypeUpdateKV, Bucket: "APP", Key: "k.$message.missing", Payload: map[string]any{"a": "$message.missing", "n": map[string]any{"b": "$message.v"}}}, ec)
    b, _ := json.Marshal(kv.data)
    fmt.Printf("P2 update_kv unfilled tokens: err=%v data=%s\n", err, b)
    kv2 := newMockKVWriter()
    e3 := NewActionExecutorComplete(nil, nil, nil, kv2, testExecutorPlatform())
    err = e3.Execute(ctx, Action{Type: ActionTypeUpdateKV, Bucket: "$message.missing", Key: "a b*>", Payload: map[string]any{"a": 1}}, ec)
    b, _ = json.Marshal(kv2.data)
    fmt.Printf("P2 update_kv unfilled bucket, wildcard key: err=%v data=%s\n", err, b)
    err = e3.Execute(ctx, Action{Type: ActionTypeUpdateKV, Bucket: "$message.b", Key: "k", Payload: map[string]any{"a": 1}}, &ExecutionContext{MessageData: map[string]any{"b": "ENTITY_STATES"}})
    fmt.Printf("P2 update_kv bucket filled to ENTITY_STATES: err=%v\n", err)
    fmt.Printf("P2 load ValidateDefinition update_kv ENTITY_STATES literal: err=%v\n", ValidateDefinition(Definition{ID: "r", Type: "expression", OnEnter: []Action{{Type: ActionTypeUpdateKV, Bucket: "ENTITY_STATES", Key: "k"}}}))

    // P3: reconcile retry on a revision conflict (count calls), and ttl.
    rec := &capturingPredicateReconciler{}
    e4 := reconcileExecutor(t, rec, nil)
    a := reconcileAction(reconcilePredicate, "ready")
    a.TTL = "1h"
    err = e4.Execute(ctx, a, ec)
    exp := rec.requests[0].Desired[0].ExpiresAt
    fmt.Printf("P3 reconcile ttl: err=%v expires_set=%v inHour=%v source=%q requestID=%q\n", err, exp != nil, exp != nil && time.Until(*exp) > 59*time.Minute, rec.requests[0].Metadata.Source, rec.requests[0].Metadata.RequestID)
    // P4: reconcile object with an unfilled token.
    rec2 := &capturingPredicateReconciler{}
    e5 := reconcileExecutor(t, rec2, nil)
    err = e5.Execute(ctx, reconcileAction(reconcilePredicate, "$message.missing"), ec)
    fmt.Printf("P4 reconcile unfilled object: err=%v desired=%v\n", err, rec2.requests[0].Desired[0].Object)
    // P5: derivation with no reconcile actions; declared empty envelope with one action.
    eff, err := deriveEffectiveProjectionContracts([]Definition{{ID: "r", OnEnter: []Action{{Type: ActionTypePublish, Subject: "s"}}}}, nil)
    fmt.Printf("P5 derive none: contracts=%v err=%v\n", eff, err)
    _, err = deriveEffectiveProjectionContracts([]Definition{{ID: "r", OnEnter: []Action{reconcileAction(reconcilePredicate, "x")}}}, []projection.Contract{})
    fmt.Printf("P5 declared empty envelope: err=%v\n", err)
    _, err = deriveEffectiveProjectionContracts([]Definition{{ID: "r", OnEnter: []Action{reconcileAction(reconcilePredicate, "x")}}}, nil)
    fmt.Printf("P5 derive with no entity pattern, firing-entity subject: err=%v\n", err)
    // P6: lifecycle unfilled phase / reason with a fake manager.
    m := newFakeManager()
    e6 := NewActionExecutor(nil)
    e6.SetLifecycleManager(m)
    fmt.Printf("P6 lifecycle phase unfilled: err=%v\n", e6.Execute(ctx, Action{Type: ActionTypeLifecycleTransition, Workflow: "w", Phase: "$message.missing"}, ec))
}
```

### zz_pr5_probe_integration_test.go

```go
//go:build integration

package rule

import (
    "context"
    "fmt"
    "testing"
    "time"

    "github.com/c360studio/semstreams/natsclient"
)

func TestPR5ProbeKVWriter(t *testing.T) {
    tc, err := natsclient.NewSharedTestClient(natsclient.WithJetStream(), natsclient.WithKV(),
        natsclient.WithTestTimeout(5*time.Second), natsclient.WithStartTimeout(60*time.Second))
    if err != nil {
        t.Fatal(err)
    }
    client := tc.Client
    ctx := context.Background()
    w := newNATSKVWriter(client, nil)
    err = w.PutJSON(ctx, "PROBE_NEVER_CREATED", "k", map[string]any{"a": 1})
    kv, getErr := client.GetKeyValueBucket(ctx, "PROBE_NEVER_CREATED")
    hist := -1
    if getErr == nil {
        st, _ := kv.Status(ctx)
        hist = int(st.History())
    }
    fmt.Printf("P7 put to absent product bucket: err=%v bucket_exists=%v history=%d\n", err, getErr == nil, hist)
    err = w.PutJSON(ctx, "ENTITY_STATES", "k", map[string]any{"a": 1})
    _, getErr = client.GetKeyValueBucket(ctx, "ENTITY_STATES")
    fmt.Printf("P7 put to ENTITY_STATES: err=%v bucket_exists=%v\n", err, getErr == nil)
    err = w.PutJSON(ctx, "PROBE_NEVER_CREATED", "a b", map[string]any{"a": 1})
    fmt.Printf("P7 put with a space in the key: err=%v\n", err)
    err = w.UpdateJSON(ctx, "PROBE_MERGE", "k", func(c map[string]any) error { c["x"] = 1; return nil })
    fmt.Printf("P7 merge into absent bucket and key: err=%v\n", err)
}
```
