# Tasks: test-955-recreate-deleted-data

One PR. Gates per code task: `task verify` on a clean tree. Each demonstrated failure is seen to fail without the
purge against a planted leftover directory, in the same test or in a later one.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Approved by the owner at `sha256:e5ef7ce124f3`:
  <https://github.com/C360Studio/semengine/pull/984#issuecomment-7684871582>

## 1. Survey and fixes

- [x] 1.1 Classify each of the 41 integration-test sites that delete a stream, bucket or object store by name (43
  direct calls at `9525bf3d`, less #953's own-server test and the fixture's empty `LEFTOVER` cleanup): what the stream
  holds at the delete, whether another test or a repeated run can open the name again, and, for the populated ones,
  whether recovery can change a result; a delete shared by several tests or subtests is classified once for each
  invocation. Check: the count, table and probe output in `notes/survey.md`.
- [x] 1.2 Every site the survey marks "purge" (14 sites in 9 packages) purges the stream before deleting it:
  graph-index's `deleteBucket` helper, graph-embedding's `loseIndex`, a local `deleteBucket` helper in `graph/embedding`,
  `output/websocket` and `processor/graph-query`, and inline in `graph/follower`, `pkg/graphview`,
  `processor/graph-clustering` and `processor/rule`. Check: with a planted
  leftover directory, `TestWatchLossClosesAndRecovers`, `TestDeletingRecordsRebuildsEveryEntity`,
  `TestRestartWithoutRecordsListsOnce`, and `TestNotReadyRefusesUpgrade` after `TestWatchLossStopsSnapshotDelivery`
  fail on `origin/main` and pass with the change, as does `TestConfiguredTextSuffixesSelectText` after
  `TestHealthNamesLostCacheWatch/before_the_first_build`; `TestRunStoppedWhileItsWatchOpens` after
  `TestRunReportsLostWatch` finds the deleted entry on `origin/main` and none with the change (`notes/survey.md`,
  "Probe output"); `task verify`.
- [x] 1.3 `TestStoreHistoryMatchesModel` names its buckets from a package-level counter and keeps its completed-history
  count local. Check: under `-count=2` the two runs create 100 buckets with no name twice (`notes/survey.md`);
  `task verify`.
- [x] 1.4 `docs/test-infrastructure.md` says the reset cannot clean up after a test's own delete; that reuse counts
  over the shared server's life, repeated runs included; that a test purges a populated name another test can open
  before deleting it, unless the old data cannot change a result; that generated names stay unique for the server's
  life; and that a test gets its own server when the new stream's sequences must start again at 1. Check:
  `task docs:check`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `18ecd89a` by codex (gpt-6.3-astra, high): <https://github.com/C360Studio/semengine/pull/984#issuecomment-7685678012>
- [x] 2.2 Archive: `openspec archive test-955-recreate-deleted-data` in one documents-only commit. Check:
  `task spec:check`.
