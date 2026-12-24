# Design: bucket-wait-reason

Issue #1092. Base `c9e50318`; every `file:line` is at that commit.

## Context

- **The watcher drops the error.** `Watcher.WaitForStartup` (`internal/resource/watcher.go:67-97`) returns a bool. The
  check's error is scoped to the `if` at `:73`; the last log line (`:93`) has no reason. The package is internal and has
  two callers, the next two items.
- **`WaitForBucket`** (`natsclient/client.go:1674-1711`) looks once, then gives the watcher `timeout/500ms` attempts, at
  least one. On failure it returns a new error that wraps nothing (`:1706`), also when the context ended.
- **`follower.Open`** (`graph/follower/follower.go:192-204`) returns the context's error when that ended the wait, else
  a transient error that wraps nothing. Seven components call it: graph-index, graph-index-spatial,
  graph-index-temporal, graph-embedding, graph-clustering, graph-lexical and the rule processor.

### Measured

nats.go v1.56.0 and nats-server v2.15.3, on an embedded server whose user may not publish to `$JS.API.STREAM.INFO.>`:

| Call | Took | Error |
| --- | --- | --- |
| lookup, bucket missing | 4 ms | `nats: bucket not found` |
| lookup, client never connected | 0 s | `ErrNotConnected` (transient) |
| lookup denied, context without deadline | 5.0 s | `context deadline exceeded` |
| lookup denied, context with an 8 s deadline | 8.0 s | `context deadline exceeded` |
| `WaitForBucket` denied, timeout 1.5 s | 21.0 s | `bucket "X" not available after 1.5s` |

Each denied lookup also logged `NATS error ... Permissions Violation for Publish to "$JS.API.STREAM.INFO.KV_X"`. The
fourth row shows that nats.go's 5 s limit applies only when the context has no deadline: under one, a single unanswered
lookup lasts the whole wait.

### Consumers

GitHub snapshots of the default branches, 2026-12-23. `WaitForBucket` is called only by semboids `b152b66d`. Not in
semsource `a10ac269`, semconnect `d0d06e00`, semteams `6d329c7f`, semmachina `4812ac1d` or bbops `e9dd4c78`.

| semboids site | Timeout | Kept signature | Dropped `timeout` |
| --- | --- | --- | --- |
| `internal/boidgraph/probe.go:80` (production), under the run context | 60 s | compiles | breaks |
| `internal/sim/lifecycle.go:137` (production), under the run context | 60 s | compiles | breaks |
| interfaces `probe.go:29`, `lifecycle.go:61`; fake `internal/sim/lifetime_test.go:49` | - | compiles | breaks |
| tests: `internal/boidgraph/` `migration_integration_test.go:149`, `:200`, `snapshot_integration_test.go:94`, `neighbor_empty_verify_test.go:114`, `:152`; `internal/zone/ingest_integration_test.go:88`; `internal/sim/cull_integration_test.go:215` | 10 or 30 s | compiles | breaks |

### Open pull requests

By the milestone's order four pull requests merge first: #1100 (#1016), #1101 (#1088), #1102 (#1089) and #1103 (#1096).
The first three also edit the `transport-client` spec, each adding its own Requirements. #1101 and #1102 also edit the
`natsclient` ledger row. None plans to edit `natsclient/client.go`, `internal/resource` or `graph/follower`.

## Goals / Non-Goals

Goals: a failed wait names its reason in the error and the log; `timeout` means what it says. Non-goals: new exported
surface, recognising a permission refusal from the async error handler, the stream waits in `processor/rule`,
graph-ingest and objectstore, and the follower's `StartupAttempts` and `StartupInterval`.

## Decisions

- **D1. The watcher returns an error.** `WaitForStartup(ctx) error`: nil when available. When the attempts run out, the
  last check's error. When the context ended, the context's error and, if an earlier check failed for another reason,
  that one too, both matched by `errors.Is`. A check that failed only because the context ended does not replace the
  earlier reason. The final log line carries the error. Not chosen: a `LastError` method beside the bool, which a caller
  can forget to read, as both did here.
- **D2. `timeout` is a deadline and the signature stays.** `WaitForBucket` derives one context from `timeout` and lets
  only that end the watcher, looking at once and then 500 ms after each failed lookup. The extra first lookup goes. Its
  error names the bucket and wraps D1's, so `context.DeadlineExceeded` marks a wait that ran out and `context.Canceled`
  a cancelled one. `RequestClassified` and `RequestWithRetryClassified` already take a context and a timeout. Not
  chosen: dropping the parameter. It costs semboids twelve edits, and a caller whose context has no deadline then waits
  forever.
- **D3. A timeout of zero or less is refused,** class invalid, before any lookup. Its deadline would already have passed,
  so even an existing bucket would be reported as a wait that ran out.
- **D4. Each check's context ends after 5 s,** set in the watcher for both callers. That is the limit nats.go already
  sets under a context with no deadline, so only a wait whose context has one changes. Without it, D2 would turn a lost
  reply into a wait that never looks again.
- **D5. `follower.Open` keeps its text, class and count.** The transient error now wraps the last lookup's. For a missing
  bucket that is the catalog's not-ready error, so `Open`'s error gains its code, `index_not_ready`, and the owner's
  name. The spec sentence changes from a time to a count of lookups. Not chosen: a deadline of attempts times interval.

What a developer who opens none of this must know: nothing new. The timeout they pass is the time they wait.

A lookup behind a write the server is not reading is still not ended by a deadline (ADR-112): not by the 5 s, by
`timeout` or by the caller's context, in either wait. Both comments, both spec deltas, the README and the ledger rows
say so.

## How it is proved

| Behaviour | Test |
| --- | --- |
| last reason returned and logged; the context's error with the earlier reason; an ended check does not hide it | `internal/resource/watcher_test.go`, fake clock |
| an unanswered check is ended after 5 s and tried again | the same, with a check that blocks on its context |
| the wait ends at exactly `timeout`; the error matches `ErrNotConnected` and `DeadlineExceeded`, or `Canceled` | new unit test, unconnected client, fake clock |
| zero and negative timeouts refused, no lookup sent, bucket there or not | integration test counting lookup requests |
| a missing bucket's error names it and matches `ErrBucketNotFound` | replaces `TestWaitForBucket_ShortTimeoutMakesTwoLookups` |
| `Open`'s error carries the lookup's reason and stays transient | `TestFollowerOpenRefusesAbsentBucket`, and a row with an unconnected client |

Each is shown able to fail with `task mutate:check`. Named examples suffice: the outcomes are a short closed list, and
the fake clock fixes their order.

## Risks

- A caller with a timeout shorter than a slow server's reply now fails where it used to succeed late. None found.
- A denied lookup still reads as unanswered, not as denied. The README names the log line to look for.
