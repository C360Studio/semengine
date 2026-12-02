# Tasks: fix-832-exhausted-entity-retry

Gates per code task: `task verify` on a clean tree.

## 1. Design

- [ ] 1.1 The design review passes; the owner fills `Approved-by:`, or under hold-my-beer a judge writes `Judged-by:`.
  Check: `task spec:queue` shows no hold.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Tests and implementation

- [ ] 2.1 Tests first, each seen to fail on the base, each reading Health and the envelope with actions and records:
  `TestExhaustedReadEvaluatedAgain`, `TestExhaustedRuleEvaluatedAgain`, `TestOwedRecoveryFollowsLaterWrite`,
  `TestOwedRecoveryEndsAtTombstone`, `TestExhaustedDeleteEvaluatedAgain`, `TestCleanupOnlyRetry` (its fault injection
  probed first), `TestLaterWriteEndsTheWait`, `TestRetryBehindBusyLaneAndStop`; the waiting outcome in
  `TestFailedReadKeepsDamage` and `TestDeadlineArmFailure`. Premises: `entity_input.go:316-381` (where an update is
  completed after its tries ran out), `entity_input.go:80-85` (recovery owed per key), `evaluation.go:92-96` (a saved
  revision is not evaluated again, except a recovery). Check: each failed against the base (`notes/2.1.md`), then
  passes.
- [ ] 2.2 The waiting map with evaluation owed or cleanup owed and a sequence number, recovery owed per rule, the
  retry coalescer started in `follow` and joined in `stopEntityInput`, the waiting count reported to the follower, the
  held entry behind a waiting delete (`design.md` D1-D6). Check: 2.1 passes; `task verify` on a clean tree.

## 3. Docs and review

- [ ] 3.1 `processor/rule/docs/entity-watching.md` ("Retries", the Error line's meaning) and `operations.md` describe
  the waiting update, its Health and envelope reading, and the five-second pass. Check: `task docs:check`.
- [ ] 3.2 The Codex review approves the head; the record is on PR #851. Check: the record's URL.
- [ ] 3.3 Archive: `openspec archive fix-832-exhausted-entity-retry` and spec sync, in one commit touching only
  documents. Check: `task spec:check`.
