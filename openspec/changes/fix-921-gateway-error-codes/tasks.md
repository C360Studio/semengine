# Tasks: fix-921-gateway-error-codes

One PR. Gates per code task: `task verify` on a clean tree. Each test is seen to fail against a mutant of
`classify`.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The tests

- [ ] 1.1 `TestIndexNotReadyRefusalCarriesCode` and `TestUnclassifiedFailureCarriesNoCode` in
  `gateway/graph-gateway/gateway_integration_test.go` stub graph-query's `pathSearch` verb, the first with a transient
  `index_not_ready` refusal, the second with a plain error, and check HTTP 200, `data.pathSearch` null, the message,
  and `errors[0].extensions` exactly (`{class: transient, code: index_not_ready}`; `{class: fatal}`). Premises:
  `gateway/graph-gateway/component.go:190-200`, `pkg/errs/errs.go:16`. Check: both pass on the base; each fails
  against its mutant of `classify` (code line dropped; a code set when the refusal has none), quoted in
  `notes/1.1.md`; `task verify`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive fix-921-gateway-error-codes` in one documents-only commit. Check:
  `task spec:check`.
