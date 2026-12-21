# Tasks: metrics-test-listener-614

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 In `service/metrics.go`, the doc comment of `testListener` says why the field may stay: only this package's
  tests set it, before `Start` or the manager's claim; production never sets it; it cannot swap the listener under a
  running server; and why tests need it (port 0 means 9090). It names no issue, pull request or port history. Check:
  `task verify` passes on a clean tree; `git diff origin/main -- '*.go'` shows comment lines only.
- [ ] 1.2 In `service/metrics_owner_test.go`, the comment on `newListenerMetrics` agrees with 1.1. Check: as 1.1.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive metrics-test-listener-614` in one documents-only commit. Check: `task spec:check`.
