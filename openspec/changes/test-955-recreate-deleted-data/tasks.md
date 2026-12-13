# Tasks: test-955-recreate-deleted-data

One PR. Gates per code task: `task verify` on a clean tree. Each fix is seen to fail without it against a planted
leftover directory.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Survey and fixes

- [x] 1.1 Classify each integration-test call site that deletes a stream, bucket or object store by name: whether
  anything creates the name again after the delete, whether the name held data the test wrote, and whether the test
  fails when the server keeps the deleted files. Check: the table and probe output in `notes/survey.md`.
- [x] 1.2 graph-index's `deleteBucket` helper and `TestWatchLossClosesAndRecovers` purge the bucket's stream before
  deleting it. Premises: `processor/graph-index/record_rules_integration_test.go:159-169`,
  `output/websocket/state_integration_test.go:437-443` on `origin/main`. Check: with a planted leftover directory,
  `TestWatchLossClosesAndRecovers`, `TestDeletingRecordsRebuildsEveryEntity` and
  `TestRestartWithoutRecordsListsOnce` fail on `origin/main` and pass with the change (`notes/survey.md`, "Probe
  output"); `task verify`.
- [x] 1.3 `docs/test-infrastructure.md` says a test that deletes and recreates a name purges it first, and gets its
  own server when the new stream's sequences must start again at 1. Check: `task docs:check`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-955-recreate-deleted-data` in one documents-only commit. Check:
  `task spec:check`.
