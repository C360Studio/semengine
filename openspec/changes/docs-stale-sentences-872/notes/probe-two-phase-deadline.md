# Probe: a fresh deadline after `on_deadline` moved the entity

Question (#969 item 4): when `on_deadline` itself moves the entity out of the rule's condition, does moving it back
start a fresh deadline? `TestDeadlineReentry` shows re-entry after a write made from outside, not after an exit
`on_deadline` caused.

Setup: a real NATS server (the fixture's pinned image), graph-ingest, a lifecycle manager and the rule processor. One
rule matches the phase `planning` with `deadline: "2s"`; its `on_deadline` is a `lifecycle_transition` to `flying`. A
stand-in for the product's check then moves the entity back to `planning`. Three rounds in each run.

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

The first run stopped at three rounds, and an action with no `max_iterations` runs three times for one rule and entity,
ever (`processor/rule/docs/state-tracking.md`, "The firing cap"). So this run went to five rounds, with the cap absent
and with `max_iterations: 0`.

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

With the cap absent the fourth deadline fires, its action is skipped, and the entity stays in the waiting phase. With
`0` all five rounds move the entity. So `deadlines.md` tells the reader to set `max_iterations`. Not shown, as before: a
slow check, or a restart between rounds.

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
