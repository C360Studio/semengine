# Tasks: rule-core-14-deadline

Gates per code task: `task verify` on a clean tree. Units A and B (task groups 2 and 3) each end at a local clean-tree
`task verify` pass and are a stop for review.

## 1. Design

- [x] 1.1 The design review passes; the owner fills `Approved-by:`, or under hold-my-beer a judge writes
  `Judged-by:`. Check: `task spec:queue` shows no hold.
- [x] 1.2 A judge answers the design question before any code: "Is this the simplest design that meets the #703
  rulings (one-shot NATS scheduled messages; a firing re-checked against stored state and dropped when stale; no timer
  deleted): deadlines on entity rules only, refused with a cooldown or an every-N count (D1); one pending deadline
  (entering entity revision and unrounded due time) as the firing's identity and its fired mark (D2); the timer armed
  before `on_enter`, a failed arm being a transient failure before any action (D3); one shared `RULE_DEADLINES` stream
  with one message per subject and a consumer per pack bound whenever the pack has an entity input, the live stream
  verified at `Start` (D4); a firing that waits while its record is behind the entity, instead of evaluating the rule
  itself (D5); and `on_deadline` with the exit's gates, any action `on_enter` may run (D6, D8)?" (`design.md` D1-D9).
  Check: the ruling's comment URL on PR #828.
  Done: the design judge answered Yes in round 3 at `54787779` (PR #828 comment 7330074675).
- [x] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved (for example #761). Check:
  `git log -1 origin/main`.
  Done: `origin/main` is still `52985d86`, the branch's base; nothing to merge. #761 is still open.

## 2. Unit A: definition, load and the record step

- [x] 2.1 Tests first, each seen to fail: `TestLoadDeadline` (every D1 refusal, a loading rule, `on_deadline`
  checked like `on_enter`), `TestDeadlineRecordStep` (entry sets the pending deadline, while-true and recovery keep the
  pair, exit clears it, a failed arm runs no action and saves nothing), `TestStateTrackerRoundTrip` with a pending
  deadline. Premises: `definition.go:20-75`, `load.go:69-176`, `evaluation.go:82-171`, `state_tracker.go:28-56`.
  Check: each failed against the base (`notes/2.1.md`), then passes.
  Done: each failed against the base (build) and against the bare surface (34 subtests), then passed
  (`notes/2.1.md`).
- [x] 2.2 `Deadline` and `OnDeadline` in `Definition`, its decode and clone; the `Load` checks; the list added at the
  seven walk sites of D1; the pending deadline in `MatchState`; arming before `on_enter` through an unexported
  publisher the executor is built with. Check: 2.1 passes; `task verify` on a clean tree.
  Done: 2.1 passes; `task verify` passed on a clean tree at `3ea1b048` (`verify: ok`, load 3.77 on 12 cores).

## 3. Unit B: the deadline input

- [x] 3.1 Tests first, each seen to fail: `TestDeadlineFires`, `TestDeadlineReentry`, `TestDeadlineDuplicateFiring`,
  `TestDeadlineArmFailure`, `TestDeadlineRestart`, `TestDeadlineCatchUp` (a wait asserted before catch-up, then both
  orders), `TestDeadlineStream` (live settings, a conflicting stream, a short schedule within retention),
  `TestDeadlineFirstRuleApplied` (integration, real server), and `TestDeadlineHistories` (rapid, reference model,
  named witnesses first, the same-due-time re-entry among them; seed and completed checks recorded).
  Premises: `input.go:79-316`, `settle.go:69-111`, `fire.go:117-130`, `message_path.go:160`. Check: each failed against
  unit A's head (`notes/3.1.md`), then passes.
  Done: each failed to build against `39a9cc35` and failed against a wrong change, with one survivor recorded; all
  pass (`notes/3.1.md`).
- [x] 3.2 `RULE_DEADLINES` ensured and its live settings verified, and the pack's consumer bound in `input.go`; the
  firing's decode, lane job, stale and waiting checks, `fireDeadline`, the fenced save and settlement;
  `semengine_rule_deadlines_total`. Check: 3.1 passes; mutation checks of the pending-pair comparison and the revision
  wait detect (`task mutate:check`, recorded in `notes/3.2.md`); `task verify` on a clean tree.
  Done: 3.1 passes; both detect (`notes/3.2.md`); `task verify` passed on a clean tree at `22d2b5ba` (`verify: ok`,
  load 2.98 on 12 cores).

## 4. Docs and review

- [x] 4.1 The rule docs (`processor/rule/docs/` state tracking, syntax, entity watching), `doc.go` and the package
  README describe `deadline` and `on_deadline`, the D7 limits and the D3/D4 risks, each NATS claim naming its test.
  Check: `task docs:check`.
  Done: `docs/deadlines.md` added; syntax, state tracking, entity watching, operations, `doc.go` and README updated;
  `task docs:check` passed.
- [x] 4.2 The Codex review approves the head; the record is on PR #828. Check: the record's URL.
  Done: APPROVE at `c54bc75e`, covering both units:
  <https://github.com/C360Studio/semengine/pull/828#issuecomment-7332772470>
- [x] 4.3 Archive: `openspec archive rule-core-14-deadline` and spec sync, in one commit touching only documents.
  Check: `task spec:check`.
  Done: archived and synced in one documents-only commit; `task spec:check` passed.
