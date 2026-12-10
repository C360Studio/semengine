# Tasks: fix-928-coded-refusal-text

One PR. Gates per code task: `task verify` on a clean tree. The test is seen to fail on the base.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. Test and fix

- [x] 1.1 Test first: `TestInternalRefusalDisclosesNoDetail` in `gateway/graph-gateway/gateway_integration_test.go`
  stubs graph-query's `pathSearch` verb with graph-query's internal-failure refusal (class transient, code `internal`,
  text `internal error: <marker>`). It checks HTTP 200, `data.pathSearch` null, `errors[0].extensions` exactly
  `{class: transient, code: internal}`, a message naming the subject, and the marker nowhere in the HTTP answer.
  Premises: `processor/graph-query/query.go:449-451`, `gateway/graph-gateway/execute.go:74-75`. Check: it fails on
  the base, quoted in `notes/1.1-1.2.md`.
- [x] 1.2 After #927 merges and this branch merges `main`: `ask` answers a responder refusal with code `internal` as
  `request to <subject> failed`, keeping class and code, through #927's branch and warn log. The README answers table
  gains the row. Premises: `gateway/graph-gateway/resolve.go` `ask`. Check: the test passes, #927's tests still pass;
  `task verify`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `f7d0f28b` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/929#issuecomment-7570231777>
- [x] 2.2 Archive: `openspec archive fix-928-coded-refusal-text` in one documents-only commit. Check:
  `task spec:check`.
