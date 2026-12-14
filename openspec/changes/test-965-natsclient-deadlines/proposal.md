# Proposal: test-965-natsclient-deadlines

Approved-by:

Track: `quick`: test files and the own-deadline record only; no spec Requirement or capability changes. Closes #965.

## Why

On `main` at `68502467` the own-deadline check counts 67 context deadlines in `natsclient`'s test files and 6 calls
in `natsclient/storagereport`'s (one context deadline, five `require.Eventually` polls). #502's handover
(<https://github.com/C360Studio/semengine/issues/965#issuecomment-7683633107>) adds the held-handler `Close` sites in
`client_close_final_test.go`: a `Close` that wrongly waited on a held handler returns at the client's 30 s default
drain timeout (`natsclient/client.go:316`, `:860-901`) and those tests still pass. Each site was read:

- **30 take `t.Context()`.** They wait on in-process state, a channel, `probe.Await` (which polls again after a
  failed observation, `internal/harness/probe/await.go:28-46`), a `Close` with no connection to drain, a
  `Subscription.Drain` or `WaitConsumerHandlers` (no timer of their own), natsfixture's `Restart` or `Connect`.
- **12 take `time.Hour`**, which the check does not count: they reach a nats.go call that shortens a deadline-free
  context or refuses one. A JetStream API call gets 5 s (nats.go v1.56.0 `jetstream/jetstream.go:461`,
  `:1277-1282`, probed on #985); `FlushWithContext` returns `ErrNoDeadlineContext` (`context.go:184-187`).
- **6 bound a `Close` that drains a connection**, which `Close` shortens to the context's deadline but never lengthens
  past the client's drain timeout, captured by nats.go at `Connect` too (`client.go:407`, `:855-859`). They take
  `t.Context()`, and those clients and the five held-handler sites (`:222`, `:519`, `:602`, `:772`, `:806`) get an
  hour drain timeout before `Connect`, as `client_close_final_test.go:381` does, so a waiting `Close` hangs. `:543`
  and `:903` use a client with no connection, which `Close` does not drain (`client.go:851-853`).
- **18 stay, marked `// Own deadline:`.** 17 are the behaviour under test (a `Close`, `Connect`, consumer setup,
  `KeysByFilter` or `WaitConsumerHandlers` must end on its caller's context), 7 of them in a `synctest` bubble; the
  18th is the retried attempt in the decisions below.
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
  KV operation and its 5 s stream-visibility budget bound these tests today, as they bound production. Other option:
  an hour on each such client, a change to every `Connect` in the package.
- **One retried attempt keeps its bound, marked.** Recommended: `client_write_timeout_test.go:41` bounds one request
  inside a `probe.Await` poll (now on `t.Context()`); a request lost across the reconnect is retried, not waited on.
  nats.go does not promise that no request is lost there. Other option: no per-attempt bound, which hangs if one is.
  The guide's three reasons do not name this case; approving accepts it as a reason.
- **Duration-argument bounds are out of scope.** Recommended: 21 `FlushTimeout` and `ReadyForConnections` calls here
  are not context deadlines; a follow-up issue in `backlog` lists them. Other option: take them here.
- **`request_integration_test.go:87` loses its 100 ms.** Recommended: no responder answers, so the request fails at
  once or at the 5 s default; the test keeps its error assertion. Other option: keep it, marked.

## Impact

Test files in `natsclient`, one in `natsclient/storagereport`, `owndeadline_record_test.go`. No production code change.
