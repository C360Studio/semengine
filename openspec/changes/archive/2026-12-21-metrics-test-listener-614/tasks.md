# Tasks: metrics-test-listener-614

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`. Judged by codex
  (gpt-6.3-astra, high) at `sha256:7b2cce0406dd`:
  <https://github.com/C360Studio/semengine/pull/1070#issuecomment-7916822739>

## 1. The change

- [x] 1.1 In `service/metrics.go`, the doc comment of `testListener` says why the field may stay: only this package's
  tests set it, before `Start` or the manager's claim; production never sets it; it cannot swap the listener under a
  running server; and why tests need it (port 0 means 9090). It names no issue, pull request or port history. Check:
  `task verify` passes on a clean tree; `git diff origin/main -- '*.go'` shows comment lines only. Done at `b7290077`:
  `task verify` passed on a clean tree (developer's run, `verify: ok`); the Go diff changes comment lines only.
- [x] 1.2 In `service/metrics_owner_test.go`, the comment on `newListenerMetrics` agrees with 1.1. Check: as 1.1. Done at
  `b7290077`.

## 2. Review round 1

- [x] 2.0 The `newListenerMetrics` comment stops placing the listener's read at the manager's claim: it is read only
  when the server starts (`Metrics.startServer`). Check: `task verify` passes on a clean tree. Done at `e151a6e3`:
  `verify: ok` (developer's run); response <https://github.com/C360Studio/semengine/pull/1070#issuecomment-7917914398>

## 3. Review and archive

- [x] 3.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `41935ca9` by codex (gpt-6.3-astra, high):
  <https://github.com/C360Studio/semengine/pull/1070#issuecomment-7918686695>
- [x] 3.2 Archive: `openspec archive metrics-test-listener-614` in one documents-only commit. Check: `task spec:check`.
