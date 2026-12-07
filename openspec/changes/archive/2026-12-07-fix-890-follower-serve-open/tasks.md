# Tasks: fix-890-follower-serve-open

One PR. Gates per code task: `task verify` on a clean tree. Each test is seen to fail before its fix.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Judged at `sha256:cdeca5f03712`:
  <https://github.com/C360Studio/semengine/pull/897#issuecomment-7482773490>

## 2. Fixes

- [x] 2.1 `ServeQueries` refuses a responder no verb names and a handler name not among the responder's verbs (D1).
  Tests first, in `graph/follower/follower_integration_test.go`: `TestServeQueriesRefusesAnUnknownResponder` and
  `TestServeQueriesRefusesAnUndeclaredHandler` (spec delta scenarios), each failing on today's code; the doc comment
  states both refusals. Premises: `graph/follower/serve.go:13-58`, `graph/query_verbs.go:38,42`. Check: `task verify`.
- [x] 2.2 `Open` returns the context's error when its wait ended with the context (D2). Test first:
  `TestFollowerOpenReturnsTheContextsEnd` in `graph/follower/follower_integration_test.go`, failing on today's code,
  with two already-ended contexts and no bucket: a cancelled one (`errors.Is` `context.Canceled`) and one past its
  deadline (`errors.Is` `context.DeadlineExceeded`); each returns no follower, `errs.IsTransient` holds, and the error
  does not say the bucket is unavailable. `TestFollowerOpenRefusesAbsentBucket` still passes; the doc comment says so. Premises:
  `graph/follower/follower.go:165-198`, `internal/resource/watcher.go:111-142`, `pkg/errs/errs.go:165-171`. Check:
  `task verify`.
- [x] 2.3 graph-index's and graph-embedding's `Validate` refuse a negative `startup_attempts` or `startup_interval_ms`,
  naming the key; each field comment says construction refuses it (D3). Tests first: `TestConfigRefusesNegativeStartupWait`
  in `processor/graph-index/config_test.go` and `processor/graph-embedding/config_test.go`, each failing on today's
  code. Premises: `processor/graph-lexical/config.go:63-68`, `processor/graph-index/config.go:22-56`,
  `processor/graph-embedding/config.go:39-76`. Check: `task verify`.
- Evidence for 2.1 to 2.3: each new test failed first (quoted in `notes/2.1-2.3.md`); `task verify` passed on a clean
  tree at `402a652b` (`verify: ok`).

## 3. Review and archive

- [x] 3.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `508dd7cd` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/897#issuecomment-7483801341>
- [x] 3.2 Archive: `openspec archive fix-890-follower-serve-open` and spec sync in one documents-only commit. Check:
  `task spec:check`.
