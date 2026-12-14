# Proposal: test-966-service-config-deadlines

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:3b75b82fb774

Track: `quick`: test files and the own-deadline record only; no spec Requirement or capability changes. Closes #966.

## Why

On `main` at `68502467` the own-deadline check counts 24 context deadlines in `config`'s tests (and #986's poll) and
39 in `service`'s; a test budget on must-finish work trips on a loaded machine first. Each of the 63 was read:

- **25 take `time.Hour`** from `t.Context()`, which the check does not count: each wait reaches a JetStream API call,
  which shortens a context with no deadline to 5 s (nats.go v1.56.0 `jetstream/jetstream.go:461`, `:1277-1282`,
  probed on #985): `config`'s 17 contexts that start a `Manager` or write its bucket, `service`'s seven KV-route tests
  that create buckets, and `awaitForwardedSample`'s `OrderedConsumer`. The hour reaches the calls that take the test's
  context, not those a `Manager`'s Start makes under its run context, which drops the deadline
  (`config/manager.go:420-430`): its watches and key-family sequence reads keep the 5 s default, as in production
  (probed in the review of #989).
- **27 take the test's context**: polls on in-process state or an in-process server (`probe.Await` retries an
  observation whose `js.Stream` hit the 5 s default); a `Stop` or `StopAll` that must finish or join, with no timer of
  its own (`config/manager.go:594-652`; none in `service`), so one held wrongly hangs, joins and the property test's
  token kept; logger starts (subscribes only) under a context cancelled once Start returns; in-process requests.
- **10 stay, marked `// Own deadline:`**: nine a `Stop` or `StopAll` that must end on its caller's context while
  its work is held, one in a `synctest` bubble; and the one-second `Stop` the config-manager spec names
  (`TestStopWithAModelRegistryWatcherReturnsPromptly`). Each deadline is the behaviour under test.
- **`config_boot_process_restart_integration_test.go:84`** bounds a child process at 20 s (the child's own 15 s
  besides); a deadline cannot make a stuck child exit. Writer, then reader, run as `prochost` helpers, which exit once
  the parent is gone (`internal/harness/prochost/prochost.go:72-104`); the parent waits with `p.Wait(t.Context())` and
  checks each role's own success exit code; teardown stays bounded; both budgets and `TestMain`'s dispatch go.
  Tasks 1.1 to 1.4 list every site.

## What changes

The sites above. Helpers that named their last observation at their own deadline lose that message; a hang ends at
`go test -timeout`, which prints every stack. `ownDeadlineRecord` drops `service` and `config` (after #986's poll);
other record lines are #985's, #986's and #987's. No `require.Eventually` is edited. Cleanup-root deadlines that bound
test-body work are #995's.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Limits applied whatever the context stay.** Recommended: the client defaults `Connect` to 5 s, but the `config`
  and `service` fixtures and the reconnect test set 15 s (`{config,service}/fixture_client_integration_test.go`,
  `service/message_logger_subscription_integration_test.go:315-318`, `natsclient/options.go:87-91`). The subscribe
  round trip (`natsclient/client.go:1147`) and each default KV operation (`natsclient/kv.go:40`, `:69-81`, which the
  `Manager`'s and key families' `Put` and `Get` reach) keep their own 5 s; so do the JetStream calls a `Manager`'s
  Start makes under its run context; `kvwatch.DrainBudget` stays. An hour suppresses only the raw JetStream fallback
  on calls that take the test's context. Other option: an hour on each client.
- **The child process runs as a `prochost` helper.** Recommended: as above. Other option: keep the child's 15 s.
- **Duration-argument bounds are out of scope.** Recommended: the six calls task 1.5 lists (`AwaitNoStacks` and
  `AwaitNativeDeliveryBlocked` twice each, which make deadlines inside the helper,
  `internal/harness/natsfixture/watchdelivery.go:36-60`; `ReadyForConnections(5*time.Second)`;
  `control.NextMsg(stopBound)`) are not context deadlines in these tests; a follow-up issue in `backlog` lists them.
  Other option: take them here.

## Impact

Test files in `config` and `service`, `owndeadline_record_test.go`. No production code change.
