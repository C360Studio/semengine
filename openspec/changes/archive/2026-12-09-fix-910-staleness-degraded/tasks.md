# Tasks: fix-910-staleness-degraded

One PR. Gates per code task: `task verify` on a clean tree. The test is seen to fail before the fix.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The fix

- [x] 1.1 Test first: `TestGaugesProjectStaleness` in `graph/readiness/gauges_test.go`, for both gauge builders, sets
  a `degraded`, not-ready envelope with `IndexedRevision` 7, `TargetRevision` 7 and `StalenessMs` 0 and checks
  `staleness_seconds` reads 0; then the same with `IndexedRevision` 6 and checks it reads NaN. Premises:
  `gauges_test.go:355-394`, `graph/follower/follower.go:587-590`. Check: the first assertion seen to fail on the base,
  quoted in `notes/1.1-1.2.md`.
- [x] 1.2 `stalenessSeconds` returns 0 when the envelope is ready or `TargetRevision > 0 && IndexedRevision >=
  TargetRevision`; its doc comment says why. Premises: `graph/readiness/gauges.go:187-199`,
  `graph/readiness/index_status.go:52`. Check: the test passes; `task verify`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `e22a569e` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/922#issuecomment-7560891466>
- [x] 2.2 Archive: `openspec archive fix-910-staleness-degraded` in one documents-only commit, syncing the
  `graph-readiness` delta. Check: `task spec:check`.
