# Tasks: core-handler-panic-838

One pull request, #1229 (`Closes #838`). Line numbers are at `643b2c52`. No task changes a gate file.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 2. The change

- [x] 2.1 A panic in a `Subscribe` handler is recovered, logged and counted, and the subscription goes on
  (`client.go:1198-1200`). Check, seen to fail first: `TestIntegration_SubscribeHandlerPanicIsRecovered`: the handler
  panics on the first message and handles the second; one error record with the subject, the panic and a stack that
  names the handler; `handler_panic` is 1; `Drain` returns nil. `task mutate:check` with the recovery, the log and the
  count removed in turn.
- [x] 2.2 A panic in a `SubscribeForRequests` handler also answers the caller (`request.go`, `requestCallback`).
  Check, seen to fail first: `TestIntegration_RequestHandlerPanicIsAnswered`: `RequestClassified` returns a fatal
  error without a code whose text does not hold the panic's; the next request is answered; a request without a reply
  subject is logged and counted, and a failed reply is logged. `task mutate:check` with the reply removed and with its
  class changed.
- [x] 2.3 A graph write whose handler panicked is reported as commit-unknown. Check: the existing case "fatal without
  code" of `TestClassifiedReplyIsNotCommittedOnlyWhenRefusedBeforeWrite` covers this reply for all four writes, and 2.2
  proves the reply has that shape.
- [x] 2.4 The sentences this makes false or leaves out: `natsclient/README.md:66-70`, the doc comments of both calls,
  the comment on the error metric's core labels (`owned_delivery.go:93-105`) and the `natsclient` admission-ledger
  row. They say what is not recovered and that locks are released with `defer`. Check: `task docs:check`, `task
  ledger:diff`.

## 3. Close

- [ ] 3.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [ ] 3.2 Archive the change and sync the specs, the capability's Purpose sentence included, after the approving review
  record. Check: `task spec:check`.
