# Tasks: test-965-natsclient-deadlines

One PR. Gates per code task: `task verify` on a clean tree. Site lines are on `main` at `68502467`.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:cf92b572b317`:
  <https://github.com/C360Studio/semengine/pull/987#issuecomment-7686627256>

## 1. The change

- [x] 1.1 `Close` sites: a test helper builds a client whose drain timeout is an hour before `Connect`; the five
  held-handler sites (`client_close_final_test.go:222`, `:519`, `:602`, `:772`, `:806`) and every client whose
  draining `Close` loses its bound use it; the six draining-`Close` bounds (`client_close_final_test.go:153`, `:726`,
  `:758`, `client_close_integration_test.go:42`, `client_lifecycle_test.go:703`, `reviewer_full_nats_probe_test.go:28`)
  take `t.Context()`. Check: under an overlay (`go test -overlay`) that skips the socket cut (`client.go:730-745`) and
  lets the held drain run despite the ended context, then returns that context's error,
  `TestClientCloseJoinsSubscribeHandlerAfterForcedClose` passes once the old 30 s drain timeout releases `Close`, and
  with the hour it blocks until `go test -timeout`; unmutated, the package's tests pass.

- Evidence for 1.1: commit `48569b3f`. With the drain overlay and the 30 s default, the test passed in 60.04 s (30 s
  per subtest); with the hour it hung in `drainAndCloseConnection` under `Close(endedContext(t))` until `panic: test
  timed out after 1m40s`. Details: <https://github.com/C360Studio/semengine/pull/987#issuecomment-7687088933>
- [x] 1.2 The 29 waits listed in the proposal take `t.Context()`, and a `select` whose only other arm failed on the
  removed context becomes a plain receive. The echo poll in `client_write_timeout_test.go` calls
  `client.RequestClassified(ctx, echo, []byte("t9"), 0)` in its observation and keeps its echo and reconnect
  assertions. Check: a `probe.Await` condition never met (`requireJoinPending`) is shown to hang until
  `go test -timeout`; the package's unit and integration tests pass.

- Evidence for 1.2: commit `48569b3f`. With `requireJoinPending`'s condition never met,
  `TestClientCloseJoinsConnectionEventHandlers` hung in `probe.Await` until `panic: test timed out after 45s`. The
  package's unit and integration tests pass under `-race`. Details: <https://github.com/C360Studio/semengine/pull/987#issuecomment-7687088933>
- [x] 1.3 The 12 waits that reach a JetStream call or `FlushWithContext` take `time.Hour`; the dedup proof's
  duplicate window becomes an hour so no wall-clock window can expire inside it. At `integration_test.go:74`, `:148`
  `Restart` takes an hour context derived from `t.Context()`, cancelled after use. Check: the integration tests pass.

- Evidence for 1.3: commit `48569b3f`; `go test -race -count=1 -tags integration ./natsclient/...`: `ok`, and
  `task verify` on a clean tree: `verify: ok`. Details: <https://github.com/C360Studio/semengine/pull/987#issuecomment-7687088933>
- [x] 1.4 The 17 kept deadlines carry `// Own deadline: <reason>` on the line above. Check:
  `TestNoOwnDeadlineInTests` passes with `ownDeadlineRecord["natsclient"]` removed.

- Evidence for 1.4: commit `48569b3f` removes the `natsclient` entry and lowers `natsclient/storagereport` from 6 to 5
  (the five polls #986 owns); `TestNoOwnDeadlineInTests` passes, and `task verify`: `verify: ok`.
- [x] 1.5 `request_cancel_test.go` waits with no limit of its own: the per-attempt timeout and the responder's handler
  timeout are an hour; `request_integration_test.go:87` takes `t.Context()` and asserts `nats.ErrNoResponders` on the
  zero-timeout call. Check: with the cancellation ignored
  (`go test -overlay`), `TestRequestCancelledInFlightRecordsNoFailure` hangs until `go test -timeout`.

- Evidence for 1.5: commit `48569b3f`. With each attempt's context made with `context.WithoutCancel`, the
  `RequestWithHeaders` subtest hung at its receive of the call's result until `panic: test timed out after 45s`.
  `TestIntegration_Request_DefaultTimeout` asserts `nats.ErrNoResponders` and passes. Details: <https://github.com/C360Studio/semengine/pull/987#issuecomment-7687088933>
- [x] 1.6 `storage_inventory_integration_test.go:237` takes `t.Context()`; after merging `main`,
  `ownDeadlineRecord["natsclient/storagereport"]` is removed and every count rechecked.

- Evidence for 1.6: #986 merged as `ebdb7c54`; merge commit `4d14146e` resolves the record conflict by removing both
  the `natsclient` and `natsclient/storagereport` entries. `TestNoOwnDeadlineInTests` passes, so every other record
  line matches the merged tree; `task verify` on a clean tree at `4d14146e`: `verify: ok`.
- [x] 1.7 A follow-up issue in `backlog` lists the `FlushTimeout` and `ReadyForConnections` bounds in these tests.
  Check: the issue's URL.

- Evidence for 1.7: <https://github.com/C360Studio/semengine/issues/988>, in `backlog`.
- [x] 1.8 Review round 1 (HIGH): the native drain test's client keeps `openFixtureClient`'s connect timeout
  (`WithTimeout(fixtureClientTimeout)`) with its hour drain; the other seven `newHourDrainClient` callers are checked
  for any other lost option; the older `context.Background()`-rooted deadlines go to a follow-up issue. Check: a 6 s
  delayed handshake connects; `TestIntegration_ClientCloseWaitsForNativeDrain` passes; `task verify`.

- Evidence for 1.8: commit `48a109ba`. Behind a proxy that waits 6 s, the fixed client connected after 6.006 s and the
  reviewed head's failed after 5.003 s (`i/o timeout`); the native drain test passes under `-race`; the seven other
  callers pass the options their `NewClient` calls passed; follow-up #994. `task verify` on a clean tree at
  `48a109ba`: `verify: ok`. Details: <https://github.com/C360Studio/semengine/pull/987#issuecomment-7690396822>

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  Round 2 APPROVE by codex (gpt-6.3-astra, high) at `9b464523`:
  <https://github.com/C360Studio/semengine/pull/987#issuecomment-7691101646>
- [x] 2.2 Archive: `openspec archive test-965-natsclient-deadlines` in one documents-only commit. Check:
  `task spec:check`.
