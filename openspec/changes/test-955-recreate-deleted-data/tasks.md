# Tasks: test-955-recreate-deleted-data

One PR. Gates per code task: `task verify` on a clean tree. Each demonstrated failure is seen to fail without the
purge against a planted leftover directory, in the same test or in a later one.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Survey and fixes

- [x] 1.1 Classify each integration-test call site that deletes a stream, bucket or object store by name: what the
  stream holds at the delete, whether this test or a later one may create the name again, and, for the populated ones
  created again, whether a test fails when the server keeps the deleted files. Check: the table and probe output in
  `notes/survey.md`.
- [x] 1.2 Every site the survey marks "purge" purges the stream before deleting it: graph-index's `deleteBucket`
  helper, a local `deleteBucket` helper in `graph/embedding`, `output/websocket` and `processor/graph-query`, and inline
  in `graph/follower`, `processor/graph-clustering` and `processor/rule`. Check: with a planted leftover directory,
  `TestWatchLossClosesAndRecovers`, `TestDeletingRecordsRebuildsEveryEntity`, `TestRestartWithoutRecordsListsOnce`, and
  `TestNotReadyRefusesUpgrade` after `TestWatchLossStopsSnapshotDelivery` fail on `origin/main` and pass with the
  change (`notes/survey.md`, "Probe output"); `task verify`.
- [x] 1.3 `docs/test-infrastructure.md` says the reset cannot clean up after a test's own delete, that a test purges
  a name holding data before deleting it when this test or a later one may reuse it, and that a test gets its own
  server when the new stream's sequences must start again at 1. Check: `task docs:check`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-955-recreate-deleted-data` in one documents-only commit. Check:
  `task spec:check`.
