# Tasks: fix-912-failed-cleanup-tests

One PR. Gates per code task: `task verify` on a clean tree. Each new test is seen to fail against a wrong cleanup.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6-astra, high) at `sha256:2d56641a044a`:
  <https://github.com/C360Studio/semengine/pull/924#issuecomment-7559430767>

## 1. The tests

- [x] 1.1 `TestFailedStartWhoseCleanupFailsKeepsHandlesForLaterStop` in
  `processor/graph-index-spatial/lifecycle_integration_test.go`, temporal's test with spatial's responder: after the
  later `Stop`, both `bounds` and `polygon` have no responders. The suite comment names it; graph-index-spatial's
  ledger row names it and `TestStopWithEndedContextEndsTheRunAndRetries` under `proving_tests`. Premises:
  `processor/graph-index-temporal/lifecycle_integration_test.go:146-219`,
  `processor/graph-index-spatial/component_integration_test.go:233-276`, `docs/admission-ledger.yaml:6175`. Check: the
  test passes under `-race -tags integration`; with `cleanup`'s wait for the follower removed in a copy built in by
  `go test -overlay`, it fails at the rollback-failure check, quoted in `notes/1.1-1.2.md`.
- [x] 1.2 The same test in `processor/graph-lexical/lifecycle_integration_test.go` against `search`, with a copy of
  spatial's `gate` and a logger argument on `newLexical`. The suite comment names it. Premises:
  `processor/graph-lexical/component.go:241-287`, `processor/graph-lexical/component_integration_test.go:76-95`. Check:
  as 1.1; `task verify`.

- Evidence for 1.1 and 1.2: both tests pass under `-race -tags integration` and fail at the rollback-failure check
  against the overlay copy (`notes/1.1-1.2.md`). `task verify` on a clean tree at `faded339`, run twice: every gate
  passed but `ateam:doctor`, whose only violation was one hook-latency sample over its 100 ms ceiling (101.9 ms, then
  104.9 ms, at load 8-14 on 12 cores), #803; `task ateam:doctor` alone then passed twice (89.5 ms, 91.8 ms). CI at
  `faded339`: `Required` passed (run 48362381447).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `0a515622` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/924#issuecomment-7561400204>
- [x] 2.2 Archive: `openspec archive fix-912-failed-cleanup-tests` in one documents-only commit. Check:
  `task spec:check`.
