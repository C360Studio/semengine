# Tasks: test-965-natsclient-deadlines

One PR. Gates per code task: `task verify` on a clean tree. Site lines are on `main` at `68502467`.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `Close` sites: a test helper builds a client whose drain timeout is an hour before `Connect`; the five
  held-handler sites (`client_close_final_test.go:222`, `:519`, `:602`, `:772`, `:806`) and every client whose
  draining `Close` loses its bound use it; the six draining-`Close` bounds (`client_close_final_test.go:153`, `:726`,
  `:758`, `client_close_integration_test.go:42`, `client_lifecycle_test.go:703`, `reviewer_full_nats_probe_test.go:28`)
  take `t.Context()`. Check: with `Close` made to wait for its join under an ended context (`go test -overlay`),
  `TestClientCloseJoinsSubscribeHandlerAfterForcedClose` hangs until `go test -timeout`; the package's tests pass.
- [ ] 1.2 The 30 waits listed in the proposal take `t.Context()`, and a `select` whose only other arm failed on the
  removed context becomes a plain receive. Check: a `probe.Await` condition never met (`requireJoinPending`) is shown
  to hang until `go test -timeout`; the package's unit and integration tests pass.
- [ ] 1.3 The 12 waits that reach a JetStream call or `FlushWithContext` take `time.Hour`; the dedup proof's
  duplicate window becomes an hour so no wall-clock window can expire inside it. Check: the integration tests pass.
- [ ] 1.4 The 18 kept deadlines carry `// Own deadline: <reason>` on the line above. Check:
  `TestNoOwnDeadlineInTests` passes with `ownDeadlineRecord["natsclient"]` removed.
- [ ] 1.5 `request_cancel_test.go` waits with no limit of its own: the per-attempt timeout and the responder's handler
  timeout are an hour; `request_integration_test.go:87` takes `t.Context()`. Check: with the cancellation ignored
  (`go test -overlay`), `TestRequestCancelledInFlightRecordsNoFailure` hangs until `go test -timeout`.
- [ ] 1.6 `storage_inventory_integration_test.go:237` takes `t.Context()`; after merging `main`,
  `ownDeadlineRecord["natsclient/storagereport"]` is removed and every count rechecked.
  Hold: #986 merges (it lowers that record line to 1)
- [ ] 1.7 A follow-up issue in `backlog` lists the `FlushTimeout` and `ReadyForConnections` bounds in these tests.
  Check: the issue's URL.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-965-natsclient-deadlines` in one documents-only commit. Check:
  `task spec:check`.
