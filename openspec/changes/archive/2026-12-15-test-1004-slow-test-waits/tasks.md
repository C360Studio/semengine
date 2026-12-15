# Tasks: test-1004-slow-test-waits

One PR. Gates per code task: the package's integration tests, then `task verify` on a clean tree. Each changed test is
shown able to fail (`task mutate:check`, or an overlay for an integration test) with the result in `notes/`.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:cd469a3e0bf3`:
  <https://github.com/C360Studio/semengine/pull/1010#issuecomment-7740965304>

## 1. The changes

- [x] 1.1 graph-query, waits that prove nothing. `TestLocalSearchRecordStates` (5.1 s) and
  `TestComposedVerbsCountAsForwardsDo` (5.1 s) start with no `COMMUNITY_INDEX`, ask one question without it, create it,
  and wait out the 5 s reopen. The question without the bucket moves to a component of its own in a subtest, with its
  assertions (answer, error count, input count); the main component starts after the bucket exists.
- [x] 1.2 graph-query, a wait paid again. `TestLocalSearchAfterWatchLoss` (50.1 s) loses the watch twice, about 20 s
  each in nats.go plus the 5 s reopen; both rounds stay, since the second proves a recovered view's loss is seen too.
  `TestCommunityViewLogsEachNewFailureOnce` (30.1 s) waits for a third loss only to read its log line. That assertion
  (a Warn when a failure follows a view that opened) moves into the first test's two rounds; the second test keeps
  the first failure at Warn and the same failure again at Debug, one 5 s reopen.
- [x] 1.3 rule, waits that prove nothing. `TestDebounceFoldsUpdates` (10 to 15 s) waits for the published readiness
  record, written at start and then every 5 s, in three subtests. A rig helper waits on the follower's `QueryReady`
  instead. The same helper replaces that wait in `TestEntityMatchHistorySurvivesRestart`,
  `TestReplayedTombstoneListsNothing` and `TestPutDeleteRecreateOrder`.
- [x] 1.4 rule, waits paid again. `TestDeadlineCatchUp` (13.1 s): both entities enter before `Start`, so neither entry
  is folded, then wait out one debounce window (4 s) and one redelivery (5 s) together. `TestDeadlineReenabled`
  (16.6 s): the entity that still matches and the one that left share one pack, one dropped timer (3 to 4 s), one
  re-arm (1 to 2 s); the second then waits out its redelivery (5 s).
- [x] 1.5 smoke. `TestSmoke_OneConfigAnswers` (21.9 s) waits for the next 5 s readiness write four times. The first two
  are the spec's; the last two, before the spatial and temporal questions, become a retry of the question at
  `min_revision` until the index no longer refuses it as behind.
- [x] 1.6 A comment on #1004 gives each of the 19 tests its one-line finding, the before and after times of the three
  packages with the host load, and the three long tests the issue did not list. Check: the comment's URL:
  <https://github.com/C360Studio/semengine/issues/1004#issuecomment-7742395793>

Evidence for 1.1 to 1.5: commit `3c1ac46a`; each changed test failing on a wrong change, `notes/failure-evidence.md`.

Left as they are, the time being what the test proves:

- `TestLocalSearchAfterCommunityIndexAppears` (5.1 s): the 5 s reopen attaches a bucket that appears.
- `TestLocalSearchAfterWatchLoss` (50.1 s): the watch of a deleted bucket is lost twice; 1.2 adds an assertion only.
- `TestReadinessPerPack` (5.1 s): reads each pack's published readiness record.
- `TestSettlementByOutcome` (6.3 s): 5 s is the redelivery delay after a transient failure.
- `TestDeadlineRestart` (5.3 s): 5 s is the redelivery of a firing that waits for the entity path.
- `TestDeadlineRestartReenabled` (6.0 s) and `TestDeadlineSweepPending` (5.0 s): a real timer comes due after a
  restart; a shorter one could come due before the restart or the disabling on a loaded machine.
- `TestBusyLaneKeepsWaitingDelivery` (8.2 s): two acknowledgement waits must pass; see the proposal's decision.
- `TestSmoke_BrokerRestartUnderRunningStack` (32.5 s): the stack's watches reconnect after a real broker restart.
- `TestSmoke_BrokerRestartBetweenRuns` (13.9 s), `TestSmoke_StackRestartKeepsAnswers` (13.4 s) and
  `TestSmoke_KillMidIngestKeepsAcknowledgedWrites` (12.2 s): two real boots each; the spec has them wait for the
  readiness records, written every 5 s.

Sharing start-up cost: graph-query, rule and the smoke tests that do not restart the broker already share one server
per package; the two smoke tests that restart the broker need their own (`docs/test-infrastructure.md`).

## 1b. First review round

- [x] 1.7 The spatial and temporal questions refuse a reply with no data, or one read below the requested revision
  (`askIndexed`), in answer to the HIGH finding at `4cb31328`:
  <https://github.com/C360Studio/semengine/pull/1010#issuecomment-7744079658>. Check: each omission fails alone at the
  payload check (`notes/failure-evidence.md`), and the normal smoke test passes.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `2836584e` by codex (gpt-6.3-astra, high), second round:
  <https://github.com/C360Studio/semengine/pull/1010#issuecomment-7745558674>
- [x] 2.2 Archive: `openspec archive test-1004-slow-test-waits` in one documents-only commit. Check:
  `task spec:check`.
