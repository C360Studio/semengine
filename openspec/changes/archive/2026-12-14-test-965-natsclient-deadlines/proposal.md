# Proposal: test-965-natsclient-deadlines

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:cf92b572b317

Track: `quick`: test files and the own-deadline record only; no spec Requirement or capability changes. Closes #965.

## Why

On `main` at `68502467` the own-deadline check counts 67 context deadlines in `natsclient`'s test files and 6 calls
in `natsclient/storagereport`'s (one context deadline, five `require.Eventually` polls). #502's handover
(<https://github.com/C360Studio/semengine/issues/965#issuecomment-7683633107>) adds the held-handler `Close` sites in
`client_close_final_test.go`: a `Close` that wrongly waited on a held handler returns at the client's 30 s default
drain timeout (`natsclient/client.go:316`, `:860-901`) and those tests still pass. Each site was read:

- **29 take `t.Context()`.** They wait on in-process state, a channel, `probe.Await` (which polls again after a
  failed observation, `internal/harness/probe/await.go:28-46`), a `Close` with no connection to drain, a
  `Subscription.Drain` or `WaitConsumerHandlers` (no timer of their own), or `Connect`. The echo poll at
  `client_write_timeout_test.go:38-41` calls `RequestClassified(ctx, echo, []byte("t9"), 0)` in its observation: the
  request's 5 s default ends a lost attempt and the poll retries it.
- **14 take `time.Hour`** from `t.Context()`, which the check does not count. 12 reach a nats.go call that shortens a
  deadline-free context or refuses one: a JetStream API call gets 5 s (nats.go v1.56.0 `jetstream/jetstream.go:461`,
  `:1277-1282`, probed on #985); `FlushWithContext` returns `ErrNoDeadlineContext` (`context.go:184-187`). The two
  `Restart` calls (`integration_test.go:74`, `:148`) need a bounded context (`natsfixture/restart.go:36-39`).
- **6 bound a `Close` that drains a connection**, which `Close` shortens to the context's deadline but never lengthens
  past the client's drain timeout, captured by nats.go at `Connect` too (`client.go:407`, `:855-859`). They take
  `t.Context()`, and those clients and the five held-handler sites (`:222`, `:519`, `:602`, `:772`, `:806`) get an
  hour drain timeout before `Connect`, as `client_close_final_test.go:381` does, so a `Close` waiting on the held
  drain hangs. `:543` and `:903` use a client with no connection, which `Close` does not drain (`client.go:851-853`).
- **17 stay, marked `// Own deadline:`**: each is the behaviour under test (a `Close`, `Connect`, consumer setup,
  `KeysByFilter` or `WaitConsumerHandlers` must end on its caller's context), 7 of them in a `synctest` bubble.
- **`request_cancel_test.go:74`** is a test-owned limit on a cancelled request. It goes; the request's per-attempt
  minute and the responder's 30 s handler timeout become an hour, so a call that ignores its cancellation hangs.
- **`storage_inventory_integration_test.go:237`** bounds natsfixture's `Stop`, which never substitutes its own
  timeout (`internal/harness/natsfixture/stop.go:17`): it takes `t.Context()`.

## What changes

- The sites above; a test helper builds a client with an hour drain timeout. `ownDeadlineRecord` drops `natsclient`
  (67 to 0) and, once #986 has lowered it to 1, `natsclient/storagereport` (1 to 0).
- Overlaps: #986 (#502) edits the five storagereport polls and that record line; this change touches only
  `storage_inventory_integration_test.go`, merges `main` after #986 and #985 land, and recounts. #985 touches no
  natsclient file.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Limits applied whatever the context stay.** Recommended: `Connect`'s 5 s connection timeout, natsclient's 5 s per
  KV operation (which `kv_watcher_ownership_integration_test.go:124` still reaches through `NewKVStore`) and its 5 s
  stream-visibility budget bound these tests today, as they bound production. Other option: an hour on each client.
- **Duration-argument bounds are out of scope.** Recommended: 21 `FlushTimeout` and `ReadyForConnections` calls here
  are not context deadlines; a follow-up issue in `backlog` lists them. Other option: take them here.
- **`request_integration_test.go:87` loses its 100 ms.** Recommended: no responder answers, so the zero-timeout
  request must fail with `nats.ErrNoResponders`, which the test asserts. Other option: keep it, marked.

## Impact

Test files in `natsclient`, one in `natsclient/storagereport`, `owndeadline_record_test.go`. No production code change.
