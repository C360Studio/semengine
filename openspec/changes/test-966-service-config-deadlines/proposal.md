# Proposal: test-966-service-config-deadlines

Approved-by:

Track: `quick`: test files and the own-deadline record only; no spec Requirement or capability changes. Closes #966.

## Why

On `main` at `68502467` the own-deadline check counts 25 calls in `config`'s test files (24 context deadlines and the
`require.Eventually` poll at `manager_identity_integration_test.go:512`, which #986 owns) and 39 context deadlines in
`service`'s. A test budget on work that must finish trips on a loaded machine before the work is wrong
(`docs/testing.md`, "Concurrency and cleanup"). Each of the 63 deadlines was read:

- **25 take `time.Hour`** from `t.Context()`, which the check does not count: each wait reaches a JetStream API call,
  which shortens a context with no deadline to 5 s (nats.go v1.56.0 `jetstream/jetstream.go:461`, `:1277-1282`,
  probed on #985): `config`'s 17 contexts that start a `Manager` (`CreateKeyValueBucket`, `kv.Get`, `Watch`) or write
  its bucket, `service`'s seven KV-route tests that create buckets, and `awaitForwardedSample`'s `OrderedConsumer`.
- **28 take the test's context.** `probe.Await` and ticker polls on in-process state or an in-process HTTP server
  (`probe.Await` retries an observation whose `js.Stream` call hit the 5 s default); a `Stop` or `StopAll` that must
  finish or must join once its work is released, which has no timer of its own (`config/manager.go:594-652`, no timer
  in `service`'s production code), so one held wrongly hangs; logger starts whose only NATS calls are core subscribes;
  and requests to an in-process handler.
- **9 stay, marked `// Own deadline:`**: each is a `Stop` or `StopAll` that must end on its caller's context while
  its work is held, the behaviour under test, one in a `synctest` bubble.
- **`config_boot_process_restart_integration_test.go:84`** bounds a child test process at 20 s, around the child's own
  15 s on `context.Background()`, which the check does not see. The parent takes `t.Context()`; the child takes the
  parent's test deadline (`t.Deadline()`, passed in its environment), so it cannot outlive the parent's
  `go test -timeout`.

Tasks 1.1 to 1.4 list every site by group.

## What changes

The sites above. Helpers that named their last observation when their own deadline passed lose that message: a hang
ends at `go test -timeout`, which prints every goroutine's stack. `ownDeadlineRecord` drops `service` (39 to 0) and
lowers `config` to 1; once #986 lands (`config` 25 to 24), `main` is merged and `config` goes to 0.

Overlaps: #986 (#502) edits `manager_identity_integration_test.go`'s imports and lines 509-520; this change touches
line 678 only. #985, #986 and #987 edit the record; this change edits only its `config` and `service` lines, merges
`main` after #986 and #987 land, and recounts. This change adds no `require.Eventually` edit.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Limits applied whatever the context stay.** Recommended: `Connect`'s 5 s, the subscribe round trip's 5 s
  (`natsclient/client.go:1147`), natsclient's 5 s per KV operation (`natsclient/kv.go:40`, `:69-72`, which the
  `Manager`'s and key families' `Put` and `Get` reach) and `kvwatch.DrainBudget` bound these tests as they bound
  production. Other option: an hour on each client.
- **The child process takes the parent's deadline.** Recommended: as above. Other option: keep the child's 15 s.
- **Duration-argument bounds are out of scope.** Recommended: `natsfixture.AwaitNoStacks(ctx, 10*time.Second, ...)`
  (`config/manager_lifecycle_integration_test.go:376`), `AwaitNoStacks(ctx, watchBound, ...)`
  (`service/message_logger_kv_watch_integration_test.go:491`) and `ReadyForConnections(5*time.Second)`
  (`config/manager_lifecycle_integration_test.go:414`) are not context deadlines; a follow-up issue in `backlog`
  lists them. Other option: take them here.

## Impact

Test files in `config` and `service`, `owndeadline_record_test.go`. No production code change.
