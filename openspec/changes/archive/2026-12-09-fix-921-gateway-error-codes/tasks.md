# Tasks: fix-921-gateway-error-codes

One PR. Gates per code task: `task verify` on a clean tree. Each test is seen to fail: on the base, or against a
mutant of `classify`.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6-astra, high) at `sha256:d0c9c4ecde22`:
  <https://github.com/C360Studio/semengine/pull/927#issuecomment-7567208807>

## 1. Tests and fix

- [x] 1.1 Test first: `TestIndexNotReadyRefusalCarriesCode` and `TestUnclassifiedFailureDisclosesNoDetail` in
  `gateway/graph-gateway/gateway_integration_test.go` stub graph-query's `pathSearch` verb, the first with a
  transient `index_not_ready` refusal, the second with a plain error holding an internal-detail marker. They check
  HTTP 200, `data.pathSearch` null and `errors[0].extensions` exactly (`{class: transient, code: index_not_ready}`;
  `{class: fatal}`); the second also checks the message names the subject and that the marker appears nowhere in the
  HTTP answer. Premises: `gateway/graph-gateway/component.go:190-200`, `natsclient/errors.go:365-385`. Check: the
  second fails on the base, quoted in `notes/1.1-1.2.md`; the first passes on the base and fails against a mutant of
  `classify` that drops the code, quoted there.
- [x] 1.2 `ask` answers a responder failure with class `fatal` and no code as `request to <subject> failed`, class
  `fatal`, no code, and logs the responder's text at warn with the subject; the component keeps the logger from its
  dependencies. The README answers table gains the row. Premises: `gateway/graph-gateway/resolve.go:67-80`. Check:
  both tests pass; `task verify`.
- Evidence for 1.1 and 1.2: the disclosure test failed on the base and the code test against its mutant (quoted in
  `notes/1.1-1.2.md`); `task verify` passed on a clean tree at `1ad9a718` (`verify: ok`).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `a9e03980` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/927#issuecomment-7568739134>
- [x] 2.2 Archive: `openspec archive fix-921-gateway-error-codes` in one documents-only commit. Check:
  `task spec:check`.
