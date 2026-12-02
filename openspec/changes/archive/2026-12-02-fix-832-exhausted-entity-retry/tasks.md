# Tasks: fix-832-exhausted-entity-retry

Gates per code task: `task verify` on a clean tree.

## 1. Design

- [x] 1.1 The design review passes; the owner fills `Approved-by:`, or under hold-my-beer a judge writes `Judged-by:`.
  Check: `task spec:queue` shows no hold.

## 2. Tests and implementation

- [x] 2.1 Tests first, each seen to fail on the base, each reading Health and the envelope with actions and records:
  `TestExhaustedReadEvaluatedAgain`, `TestExhaustedRuleEvaluatedAgain`, `TestOwedRecoveryFollowsLaterWrite`,
  `TestOwedRecoveryEndsAtTombstone`, `TestExhaustedDeleteEvaluatedAgain`, `TestCleanupOnlyRetry` (its fault injection
  probed first), `TestLaterWriteEndsTheWait`, `TestRetryBehindBusyLaneAndStop`; the waiting outcome in
  `TestFailedReadKeepsDamage` and `TestDeadlineArmFailure`. Premises: `entity_input.go:316-381` (where an update is
  completed after its tries ran out), `entity_input.go:80-85` (recovery owed per key), `evaluation.go:92-96` (a saved
  revision is not evaluated again, except a recovery). Check: each failed against the base (`notes/2.1.md`), then
  passes.
  Done: each failed against `506709d5` (Health or envelope read healthy, or the revision completed), then passed; the
  stream-cap probe showed the server accepts a delete at the cap, so `TestCleanupOnlyRetry` moves `RULE_STATE` off its
  subjects instead (`notes/2.1.md`).
- [x] 2.2 The waiting map with evaluation owed or cleanup owed and a sequence number, recovery owed per rule, the
  retry coalescer started in `follow` and joined in `stopEntityInput`, the waiting count reported to the follower, the
  held entry behind a waiting delete (`design.md` D1-D6). Check: 2.1 passes; `task verify` on a clean tree.
  Done: 2.1 passes; `task verify` on a clean tree at `cc6e1eac` passed every step but `ateam:doctor`, which failed
  only on the hook-latency ceiling (`hook latency 143435 us`, load 30.42 on 12 cores), the open host issue #803
  (evidence added there); choices in `notes/2.2.md`.

- [x] 2.3 Review round 1 (PR #851 comment 7350830987, BLOCKING): a retry whose read of the entity runs out keeps the
  rules it owed instead of owing every rule, so a rule that attempted its action is not run again for the same
  snapshot. Premise: `entity_input.go:397` waited with every rule owed. Check: `TestRetryReadKeepsOwedRules` fails with
  the old line and passes with the fix (`notes/2.3.md`); `task verify` on a clean tree.
  Done: the runs and the generated-versus-examples decision are in `notes/2.3.md`; after merging `origin/main`
  (`779f1c1a`, no file in common), `task verify` on a clean tree at `e22a3599` passed every step but `ateam:doctor`,
  again only on the hook-latency ceiling (`107516 us`, load 6.80 on 12 cores), issue #803.

## 3. Docs and review

- [x] 3.1 `processor/rule/docs/entity-watching.md` ("Retries", the Error line's meaning) and `operations.md` describe
  the waiting update, its Health and envelope reading, and the five-second pass. Check: `task docs:check`.
  Done: both docs describe the waiting update, its Health and envelope reading, the five-second pass and the held key;
  `task docs:check` passed.
- [x] 3.2 The Codex review approves the head; the record is on PR #851. Check: the record's URL.
  Done: APPROVE at `c426b7a4` by codex (gpt-6-astra, high), after round 1's REQUEST CHANGES (task 2.3):
  <https://github.com/C360Studio/semengine/pull/851#issuecomment-7352371033>
- [x] 3.3 Archive: `openspec archive fix-832-exhausted-entity-retry` and spec sync, in one commit touching only
  documents. Check: `task spec:check`.
  Done: archived and synced in one documents-only commit; `task spec:check` passed.
