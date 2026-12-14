# Proposal: test-968-remaining-deadlines

Approved-by: Coby Leuschke (2026-12-14) sha256:0059d8711f36

Track: `quick`: test files in 25 packages and the own-deadline record; no spec Requirement, capability or production
code changes. Closes #968.

## Why

On `main` at `ebdb7c54` the own-deadline check counts 79 context deadlines in the 25 packages #965, #966 and #967 do
not cover. A test budget on work that must finish trips on a loaded machine first (`docs/testing.md`, "Concurrency
and cleanup"). Each site was read; tasks 1.1-1.6 list them by outcome:

- 28 waits take the test or benchmark context directly: no shorter fallback is reachable (polls of memory or files,
  prochost `Wait`, `Fixture.Stop`, whose evidence read has its own 30 s budget, `NextMsgWithContext`, which needs no
  deadline at nats.go v1.56.0 `context.go:109-175`, and `Stop`s that drain and join under ctx).
- 3 deferred objectstore `Stop`s are teardown: they keep their 30 s timeout and cancel, with the parent changed to
  `context.Background()`, the guide's cleanup form; `t.Context()` is cancelled only after defers return.
- 14 take an hour, `context.WithTimeout(<parent>, time.Hour)`: natsfixture `Start` (`AccountInfo`, 5 s JetStream
  fallback), `Restart`/`RestartAfter` (the caller must bound ctx, `restart.go:33-35`), `FlushWithContext` (refuses a
  context with no deadline, `context.go:184-186`), graph-ingest `Start`. Six already pass an hour through
  `brokerBudget`, which the check cannot see through, so they spell `time.Hour`.
- 4 two-second waits go: the websocket client selects give way to `requireClosedByStop`, which already receives on
  the client's end; the supervisor, graph-index feeds and graph-query supervisor are received on plainly.
- 28 stay, marked `// Own deadline: <reason>`, on the guide's two reasons only: the deadline is the behaviour under
  test (an already-expired context passed in, `Stop`/`Start` returning at its deadline, a refusal that reaches the
  client only as a missing reply), or a `synctest` bubble's fake clock. Six already give the reason where the check
  cannot read it (another prefix, a second comment line, or the constant's doc comment).
- 2 are rewritten: see the component-reads and cycle-child decisions.

## What changes

The sites above. Every one of the 25 packages falls to zero and its `ownDeadlineRecord` entry goes. A wait that
named its last observation at its own deadline loses that message; a hang ends at `go test -timeout`, which prints
every stack. The PR lists each retained site and its reason. Size: 79 sites and two small rewrites, a few hundred
lines, so one PR. Merge order: after #987, #989 and #991, merging `main` and rechecking the record after each.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Limits applied whatever the context stay.** Recommended: natsfixture's `dialTimeout`, `Connect`'s 5 s, the KV
  operation and subscribe limits, `kvwatch.DrainBudget`, prochost's `cleanupBudget` and `exitCopyBudget`, and the
  cleanup contexts on `context.Background()`. An hour only suppresses the JetStream fallback. Other option: none.
- **component's reads lose their real-clock deadline.** Recommended: `realDeadline` and `readBound`
  (`component/lifecycle_type_test.go:21-36`) go; `read` calls `Health` and `DataFlow` directly. A read that waits on
  a lock held across start or cleanup then hangs until `go test -timeout`, not 10 s. Other option: mark it as the
  behaviour under test ("reads never wait"), which reads a hang as a timing claim.
- **The cycle-refusal child runs through prochost.** Recommended: `TestGenericJSONRefusesCycles`
  (`message/generic_json_shape_test.go:136-180`) keeps the stack cap and starts its child with `prochost.Start`; the
  helper exits with a reserved code, 42, reached only after all four cases return invalid-data errors.
  `Wait(t.Context())` must succeed and report 42, so a missing helper (exit 0) or any wrong result fails. prochost
  ends the child if the test process dies. Other option: `exec.CommandContext(t.Context(), ...)`, which does not.
- **Duration-argument bounds are out of scope.** Recommended: a follow-up issue in `backlog` lists the bounds passed
  as arguments in these packages (for example `natsfixture.AwaitNoStacks(..., cacheWaitBound, ...)` in
  graph/embedding), as #988 and #990 do for theirs. Other option: take them here.

## Impact

Test files in the 25 packages, `owndeadline_record_test.go`. No production or harness (non-test) code change.
