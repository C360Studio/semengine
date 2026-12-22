# Probe: a fresh deadline after `on_deadline` moved the entity

Question (#969 item 4): when `on_deadline` itself moves the entity out of the rule's condition, does moving it back
start a fresh deadline? `TestDeadlineReentry` shows re-entry after a write made from outside, not after an exit
`on_deadline` caused.

Setup: a real NATS server (the fixture's pinned image), graph-ingest, a lifecycle manager and the rule processor. One
rule matches the phase `planning` with `deadline: "2s"`; its `on_deadline` is a `lifecycle_transition` to `flying`. A
stand-in for the product's check moves the entity back to `planning` after the first and second. Each run has three
rounds.

Command, 2026-12-22, on the tree at `2ffd7bcd` plus the file below in `processor/rule/`, darwin/arm64:
`go test -tags integration -race -count=5 -v -run TestZZTwoPhaseDeadline ./processor/rule`

Result: exit 0, 5 of 5 passed. In every run, each return to `planning` armed one new deadline, and it fired:

```text
round 1: fired 2.831s after entry; armed=1 fired=1 stale=0 waiting=0
round 2: fired 3.007s after entry; armed=2 fired=2 stale=0 waiting=0
round 3: fired 3s after entry; armed=3 fired=3 stale=0 waiting=0
round 1: fired 2.853s after entry; armed=1 fired=1 stale=0 waiting=0
round 2: fired 3.037s after entry; armed=2 fired=2 stale=0 waiting=0
round 3: fired 3.042s after entry; armed=3 fired=3 stale=0 waiting=0
round 1: fired 2.796s after entry; armed=1 fired=1 stale=0 waiting=0
round 2: fired 2.98s after entry; armed=2 fired=2 stale=0 waiting=0
round 3: fired 3.033s after entry; armed=3 fired=3 stale=0 waiting=0
round 1: fired 2.827s after entry; armed=1 fired=1 stale=0 waiting=0
round 2: fired 3.005s after entry; armed=2 fired=2 stale=0 waiting=0
round 3: fired 3.021s after entry; armed=3 fired=3 stale=0 waiting=0
round 1: fired 2.737s after entry; armed=1 fired=1 stale=0 waiting=0
round 2: fired 3.051s after entry; armed=2 fired=2 stale=0 waiting=0
round 3: fired 3.025s after entry; armed=3 fired=3 stale=0 waiting=0
```

The product's check moved the entity back at once here. Not shown: a check that takes long, or a restart between rounds.

The test, removed from the tree after the run (tabs shown as spaces):

```go
//go:build integration

package rule

import (
    "context"
    "fmt"
    "testing"
    "time"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"

    "github.com/c360studio/semengine/internal/harness/probe"
    "github.com/c360studio/semengine/pkg/lifecycle"
)

// Temporary probe for #969 item 4: on_deadline moves the entity out of the waiting phase, a
// stand-in for the product's check moves it back, three rounds.
func TestZZTwoPhaseDeadline(t *testing.T) {
    declareTestPredicates()
    s := startGraphStack(t, lifecycle.RegisterPayloads)
    manager := lifecycle.NewManager(s.client, nil)
    wf := ruleMissionWorkflow()
    wf.Transitions = lifecycle.Transitions{"planning": {"flying"}, "flying": {"planning", "completed"}, "completed": {}}
    require.NoError(t, manager.Register(wf))
    p := startEntityProcessor(t, s.client, Extensions{LifecycleManager: manager}, nil,
        fmt.Sprintf(`{"id": "stall", "type": "expression", "entity": {"pattern": "c360.platform1.lifecycle.rule.mission.*"},
          "conditions": [{"field": %q, "operator": "eq", "value": "planning"}], "deadline": "2s",
          "on_deadline": [{"type": "lifecycle_transition", "workflow": "rule-mission", "phase": "flying", "reason": "look"}]}`,
            missionPhasePredicate))
    id := "c360.platform1.lifecycle.rule.mission.m-1"
    entered := time.Now()
    require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: id, PhaseF: "planning"}))
    for round := 1; round <= 3; round++ {
        awaitDeadlines(t, p, deadlineFired, float64(round))
        awaitStatements(t, s, id, missionPhasePredicate, "flying")
        t.Logf("round %d: fired %v after entry; armed=%v fired=%v stale=%v waiting=%v", round, time.Since(entered).Round(time.Millisecond),
            deadlines(p, deadlineArmed), deadlines(p, deadlineFired), deadlines(p, deadlineStale), deadlines(p, deadlineWaiting))
        assert.GreaterOrEqual(t, time.Since(entered), 2*time.Second)
        assert.InDelta(t, float64(round), deadlines(p, deadlineArmed), 0)
        if round == 3 {
            break
        }
        entered = time.Now()
        require.NoError(t, manager.TransitionWith(t.Context(), "rule-mission", id, "planning", lifecycle.TransitionSourceOperator, "still stalled", nil))
        _, err := probe.Await(t.Context(), func(context.Context) (float64, error) { return deadlines(p, deadlineArmed), nil },
            func(n float64) bool { return n >= float64(round+1) })
        require.NoError(t, err)
    }
    assert.Empty(t, entityFailuresCounted(p))
}
```

## Second run: past the default firing cap

The first run stopped at three rounds. The default cap skips the action once its saved count reaches three, so the
second run went beyond that point (`processor/rule/docs/state-tracking.md`, "The firing cap"): five rounds, with the cap
absent and with `max_iterations: 0`.

Command, 2026-12-22, same tree and host:
`go test -tags integration -race -count=5 -v -run TestZZTwoPhaseDeadlineCap ./processor/rule`

Result: exit 0, 5 of 5 passed, every run with the same nine lines (cap absent, then cap 0):

```text
round 1: phase after the firing=flying armed=1 fired=1
round 2: phase after the firing=flying armed=2 fired=2
round 3: phase after the firing=flying armed=3 fired=3
round 4: phase after the firing=planning armed=4 fired=4
round 1: phase after the firing=flying armed=1 fired=1
round 2: phase after the firing=flying armed=2 fired=2
round 3: phase after the firing=flying armed=3 fired=3
round 4: phase after the firing=flying armed=4 fired=4
round 5: phase after the firing=flying armed=5 fired=5
```

With the cap absent, the record had counted three attempts by the fourth deadline in every run: that deadline fired,
its action was skipped, and the entity stayed in the waiting phase. With `0` all five deadlines moved the entity. So
`deadlines.md` tells the reader to set `max_iterations`. Not shown, as before: a slow check, or a restart between
rounds.

The test, removed from the tree after the run (tabs shown as spaces):

```go
//go:build integration

package rule

import (
    "context"
    "fmt"
    "testing"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"

    "github.com/c360studio/semengine/internal/harness/probe"
    "github.com/c360studio/semengine/pkg/lifecycle"
)

// Temporary probe: on_deadline moves the entity out of the waiting phase and a stand-in for the
// product's check moves it back at once, for five rounds, with the action's firing cap absent
// (three) and 0 (none).
func TestZZTwoPhaseDeadlineCap(t *testing.T) {
    for _, tc := range []struct {
        name, limit string
        moves       int
    }{{"cap absent", "", 3}, {"cap 0", `, "max_iterations": 0`, 5}} {
        t.Run(tc.name, func(t *testing.T) {
            declareTestPredicates()
            s := startGraphStack(t, lifecycle.RegisterPayloads)
            manager := lifecycle.NewManager(s.client, nil)
            wf := ruleMissionWorkflow()
            wf.Transitions = lifecycle.Transitions{"planning": {"flying"}, "flying": {"planning", "completed"}, "completed": {}}
            require.NoError(t, manager.Register(wf))
            p := startEntityProcessor(t, s.client, Extensions{LifecycleManager: manager}, nil,
                fmt.Sprintf(`{"id": "stall", "type": "expression", "entity": {"pattern": "c360.platform1.lifecycle.rule.mission.*"},
                  "conditions": [{"field": %q, "operator": "eq", "value": "planning"}], "deadline": "1s",
                  "on_deadline": [{"type": "lifecycle_transition", "workflow": "rule-mission", "phase": "flying", "reason": "look"%s}]}`,
                    missionPhasePredicate, tc.limit))
            id := "c360.platform1.lifecycle.rule.mission.m-1"
            require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: id, PhaseF: "planning"}))
            moves := 0
            for round := 1; round <= 5; round++ {
                awaitDeadlines(t, p, deadlineFired, float64(round))
                phase := s.statementsOf(t, id, missionPhasePredicate)[0].Object
                t.Logf("round %d: phase after the firing=%v armed=%v fired=%v", round, phase, deadlines(p, deadlineArmed), deadlines(p, deadlineFired))
                if phase != "flying" {
                    break
                }
                moves++
                if round == 5 {
                    break
                }
                require.NoError(t, manager.TransitionWith(t.Context(), "rule-mission", id, "planning", lifecycle.TransitionSourceOperator, "still stalled", nil))
                _, err := probe.Await(t.Context(), func(context.Context) (float64, error) { return deadlines(p, deadlineArmed), nil },
                    func(n float64) bool { return n >= float64(round+1) })
                require.NoError(t, err)
            }
            assert.Equal(t, tc.moves, moves)
            assert.Empty(t, entityFailuresCounted(p))
        })
    }
}
```

## Third run: a return that hides the exit, and a check started from `on_exit`

A write already replaced when its turn comes evaluates nothing, and folding drops values replaced within the window
(`processor/rule/docs/entity-watching.md`, "Folding quick writes"). So a check that moves the entity back before the
rule evaluated the exit can hide it. The first two runs never hit this. `TestZZHiddenExit` forces it with a one-second
folding window; `TestZZCheckFromOnExit` starts the check from the rule's `on_exit`, without folding and with a 300 ms
window, for five checks: the first four move the entity back at once and the fifth completes it.

Command, 2026-12-22, on the branch with `main` at `198e4c83` merged:
`go test -tags integration -race -count=3 -timeout 170s -v -run TestZZ ./processor/rule`

Result: exit 0, 3 of 3 passed, every run with the same three lines:

```text
after the return: matching=true pending=false armed=1 fired=1
checks=5 armed=5 fired=5 stale=0
checks=5 armed=5 fired=5 stale=0
```

After the hidden exit the rule's record still matches, no deadline is pending and none was armed. Started from
`on_exit`, all five deadlines armed and fired. Not shown: a slow check, a restart between checks, a failed action or
save, or a hidden exit without folding.

The test, removed from the tree after the run (tabs shown as spaces):

```go
//go:build integration

package rule

import (
    "context"
    "fmt"
    "testing"

    "github.com/nats-io/nats.go"
    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"

    "github.com/c360studio/semengine/graph"
    "github.com/c360studio/semengine/internal/harness/probe"
    "github.com/c360studio/semengine/pkg/lifecycle"
)

func zzManager(t *testing.T, s graphStack) *lifecycle.Manager {
    manager := lifecycle.NewManager(s.client, nil)
    wf := ruleMissionWorkflow()
    wf.Transitions = lifecycle.Transitions{"planning": {"flying"}, "flying": {"planning", "completed"}, "completed": {}}
    require.NoError(t, manager.Register(wf))
    return manager
}

func zzRule(extra string) string {
    return fmt.Sprintf(`{"id": "stall", "type": "expression", "entity": {"pattern": "c360.platform1.lifecycle.rule.mission.*"},
      "conditions": [{"field": %q, "operator": "eq", "value": "planning"}], "deadline": "1s", %s
      "on_deadline": [{"type": "lifecycle_transition", "workflow": "rule-mission", "phase": "flying", "reason": "look", "max_iterations": 0}]}`,
        missionPhasePredicate, extra)
}

const zzID = "c360.platform1.lifecycle.rule.mission.m-1"

// The return hides the exit: both writes fall in one folding window.
func TestZZHiddenExit(t *testing.T) {
    declareTestPredicates()
    s := startGraphStack(t, lifecycle.RegisterPayloads)
    manager := zzManager(t, s)
    p := startEntityProcessor(t, s.client, Extensions{LifecycleManager: manager}, map[string]any{"debounce_delay_ms": 1000}, zzRule(""))
    require.NoError(t, manager.Create(t.Context(), &ruleMission{ID: zzID, PhaseF: "planning"}))
    awaitDeadlines(t, p, deadlineFired, 1)
    require.NoError(t, manager.TransitionWith(t.Context(), "rule-mission", zzID, "planning", lifecycle.TransitionSourceOperator, "still stalled", nil))
    back := s.read(t, zzID).KVRevision
    bucket, err := s.client.GetKeyValueBucket(t.Context(), graph.BucketRuleState)
    require.NoError(t, err)
    states := NewStateTracker(s.client.NewKVStore(bucket), testPackID)
    rec, err := probe.Await(t.Context(), func(ctx context.Context) (MatchState, error) { return states.Get(ctx, "stall", zzID) },
        func(m MatchState) bool { return m.SourceRevision >= back })
    require.NoError(t, err)
    t.Logf("after the return: matching=%v pending=%v armed=%v fired=%v", rec.IsMatching, rec.PendingDeadline != nil, deadlines(p, deadlineArmed), deadlines(p, deadlineFired))
    assert.True(t, rec.IsMatching)
    assert.Nil(t, rec.PendingDeadline)
    assert.InDelta(t, 1, deadlines(p, deadlineArmed), 0)
}

// The check starts from on_exit, so the exit has been evaluated before the return is written.
func TestZZCheckFromOnExit(t *testing.T) {
    for _, debounce := range []int{0, 300} {
        t.Run(fmt.Sprintf("debounce %d ms", debounce), func(t *testing.T) {
            declareTestPredicates()
            s := startGraphStack(t, lifecycle.RegisterPayloads)
            manager := zzManager(t, s)
            checks, done := 0, make(chan error, 1)
            ctx := t.Context()
            sub, err := s.client.GetConnection().Subscribe("checks.stall", func(*nats.Msg) {
                checks++
                to := "planning"
                if checks == 5 {
                    to = "completed"
                }
                if err := manager.TransitionWith(ctx, "rule-mission", zzID, to, lifecycle.TransitionSourceOperator, "checked", nil); err != nil || checks == 5 {
                    done <- err
                }
            })
            require.NoError(t, err)
            defer func() { _ = sub.Unsubscribe() }()
            p := startEntityProcessor(t, s.client, Extensions{LifecycleManager: manager}, map[string]any{"debounce_delay_ms": debounce},
                zzRule(`"on_exit": [{"type": "publish", "subject": "checks.stall", "max_iterations": 0}],`))
            require.NoError(t, manager.Create(ctx, &ruleMission{ID: zzID, PhaseF: "planning"}))
            require.NoError(t, <-done)
            t.Logf("checks=%d armed=%v fired=%v stale=%v", checks, deadlines(p, deadlineArmed), deadlines(p, deadlineFired), deadlines(p, deadlineStale))
            assert.InDelta(t, 5, deadlines(p, deadlineArmed), 0)
            assert.InDelta(t, 5, deadlines(p, deadlineFired), 0)
            assert.Empty(t, entityFailuresCounted(p))
        })
    }
}
```
