# Tasks: document-serial-request-handler

One pull request. Gate: `task verify`.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.

## 1. The promise

- [x] 1.1 A unit test in `natsclient` shows that a second request's handler does not start while the first runs. Check:
  `task mutate:check` with a copy of `natsclient/request.go` that runs each handler on its own goroutine is detected.
- [x] 1.2 `natsclient/README.md` and the doc comment of `Client.SubscribeForRequests` say what the proposal lists, and
  the README names the test. Check: each sentence read against `natsclient/request.go` and `natsclient/client.go`.
- [x] 1.3 `processor/graph-query/README.md` limits its two timing sentences. Check: read against
  `processor/graph-query/merge.go` and the measurements on #1145.
- [x] 1.4 `task verify` passes on a clean tree.

## 2. Review and archive

- [x] 2.0.1 Review round 1: the README and the doc comment say that the reply is what the handler returns, sent when it
  returns, and limit the lock advice to one subscription. Check: read against `requestCallback`.
- [x] 2.0.2 Review round 1: `TestHeldRequestHandlerDelaysOnlyItsOwnSubscription` requires the other handler's own answer.
  Check: `task mutate:check` with the reviewer's capacity limit is detected.
- [x] 2.0.3 `task verify` passes on a clean tree after the round 1 fixes.
- [x] 2.1 Another agent's review record approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1165#issuecomment-8099363806>.
- [x] 2.2 Archive: `openspec archive document-serial-request-handler` in one documents-only commit. Check:
  `task spec:check`.
