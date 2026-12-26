# Tasks: document-serial-request-handler

One pull request. Gate: `task verify`.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The promise

- [ ] 1.1 A unit test in `natsclient` shows that a second request's handler does not start while the first runs. Check:
  `task mutate:check` with a copy of `natsclient/request.go` that runs each handler on its own goroutine is detected.
- [ ] 1.2 `natsclient/README.md` and the doc comment of `Client.SubscribeForRequests` say what the proposal lists, and
  the README names the test. Check: each sentence read against `natsclient/request.go` and `natsclient/client.go`.
- [ ] 1.3 `processor/graph-query/README.md` limits its two timing sentences. Check: read against
  `processor/graph-query/merge.go` and the measurements on #1145.
- [ ] 1.4 `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review record approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive document-serial-request-handler` in one documents-only commit. Check:
  `task spec:check`.
