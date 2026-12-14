# Proposal: test-966-service-config-deadlines

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:3b75b82fb774

Track: `quick`: test files and the own-deadline record only; no spec Requirement or capability changes. Closes #966.

## Why

On `main` at `68502467` the own-deadline check counts 25 calls in `config`'s tests (24 context deadlines and #986's
`require.Eventually` at `manager_identity_integration_test.go:512`) and 39 context deadlines in `service`'s. A test
budget on work that must finish trips on a loaded machine first (`docs/testing.md`). Each of the 63 was read:

- **25 take `time.Hour`** from `t.Context()`, which the check does not count: each wait reaches a JetStream API call,
  which shortens a context with no deadline to 5 s (nats.go v1.56.0 `jetstream/jetstream.go:461`, `:1277-1282`,
  probed on #985): `config`'s 17 contexts that start a `Manager` (`CreateKeyValueBucket`, `kv.Get`, `Watch`) or write
  its bucket, `service`'s seven KV-route tests that create buckets, and `awaitForwardedSample`'s `OrderedConsumer`.
- **28 take the test's context**: polls on in-process state or an in-process server (`probe.Await` retries an
  observation whose `js.Stream` hit the 5 s default); a `Stop` or `StopAll` that must finish or join, with no timer of
  its own (`config/manager.go:594-652`; none in `service`), so one held wrongly hangs, its join assertions and the
  property test's pass token kept; logger starts that only subscribe; requests to an in-process handler.
- **9 stay, marked `// Own deadline:`**: each is a `Stop` or `StopAll` that must end on its caller's context while
  its work is held, the behaviour under test, one in a `synctest` bubble.
- **`config_boot_process_restart_integration_test.go:84`** bounds a child test process at 20 s, around the child's own
  15 s on `context.Background()`. A context deadline cannot make a child exit: a role stuck on a lock ignores it, and
  a package timeout skips the parent's cleanup. Writer, then reader, run through `prochost.Start` and a
  `TestHelperProcess` calling `prochost.Helper`, whose stdin pipe ends the helper once the parent is gone
  (`internal/harness/prochost/prochost.go:72-104`). The parent waits with `p.Wait(t.Context())`; the helper's
  JetStream work takes an hour from its own test context; teardown stays bounded; each role exits with its own code
  once it has succeeded, which the parent checks, so an empty run cannot pass. `TestMain`'s dispatch and both short
  budgets go. Tasks 1.1 to 1.4 list every site.

## What changes

The sites above. Helpers that named their last observation at their own deadline lose that message; a hang ends at
`go test -timeout`, which prints every stack. `ownDeadlineRecord` drops `service` (39 to 0) and `config` to 1, the
poll #986 owns; after #986 and #987 merge, `main` is merged, `config` goes and every count is rechecked. #986 edits
`manager_identity_integration_test.go`'s imports and lines 509-520, this change line 678 only and no
`require.Eventually`; #985, #986 and #987 edit other record lines.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Limits applied whatever the context stay.** Recommended: the client defaults `Connect` to 5 s, but the `config`
  and `service` fixtures and the reconnect test set 15 s (`{config,service}/fixture_client_integration_test.go`,
  `service/message_logger_subscription_integration_test.go:315-318`, `natsclient/options.go:87-91`). The subscribe
  round trip (`natsclient/client.go:1147`) and each default KV operation (`natsclient/kv.go:40`, `:69-81`, which the
  `Manager`'s and key families' `Put` and `Get` reach) keep their own 5 s; `kvwatch.DrainBudget` stays. An hour
  suppresses only the raw JetStream fallback. Other option: an hour on each client.
- **The child process runs as a `prochost` helper.** Recommended: as above. Other option: keep the child's 15 s.
- **Duration-argument bounds are out of scope.** Recommended: the six calls task 1.5 lists (`AwaitNoStacks` and
  `AwaitNativeDeliveryBlocked` twice each, which make deadlines inside the helper,
  `internal/harness/natsfixture/watchdelivery.go:36-60`; `ReadyForConnections(5*time.Second)`;
  `control.NextMsg(stopBound)`) are not context deadlines in these tests; a follow-up issue in `backlog` lists them.
  Other option: take them here.

## Impact

Test files in `config` and `service`, `owndeadline_record_test.go`. No production code change.
