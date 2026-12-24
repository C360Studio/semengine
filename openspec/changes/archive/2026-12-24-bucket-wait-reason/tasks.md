# Tasks: bucket-wait-reason

One pull request, #1104. Premises are at base `c9e50318`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 1. The change

- [x] 1.1 `internal/resource/watcher.go:67`: return the reason and log it (D1), and end each check's context after
  5 s (D4); `doc.go`'s example follows. Check, seen to fail first: the new cases in `watcher_test.go`.
- [x] 1.2 `natsclient/client.go:1674`: `timeout` is a deadline (D2), zero or less is refused (D3), and the comment says
  so. Check, seen to fail first: the new unit test and the changed
  `wait_for_bucket_integration_test.go`, which counts lookup requests for the refused timeouts.
- [x] 1.3 `graph/follower/follower.go:197`: wrap the reason (D5). Check, seen to fail first:
  `TestFollowerOpenRefusesAbsentBucket` and its unconnected-client row; `TestFollowerOpenReturnsTheContextsEnd` still
  passes.
- [x] 1.4 `natsclient/README.md:230`: what `timeout` means, what the error matches, and where a permission refusal shows.
  The `pkg/resource`, `natsclient` and `graph/follower` rows of `docs/admission-ledger.yaml` record the changed
  contracts. Check: `task docs:check` and `task ledger:diff`.
- [x] 1.5 Each new assertion shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.6 The pull request body carries the release note: the timeout's new meaning and the refused values. Check: the
  body.
- [x] 1.7 Check: `task verify` passes on a clean tree. Passed at `ead0e5e8`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1104#issuecomment-8044000376>, at `4d6470cf`.
- [x] 2.2 Archive: `openspec archive bucket-wait-reason` in one documents-only commit, syncing the spec deltas. Check:
  `task spec:check`.
