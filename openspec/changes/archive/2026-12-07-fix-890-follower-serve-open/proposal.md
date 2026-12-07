# Proposal: fix-890-follower-serve-open

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:cdeca5f03712

Track: `design` (changes existing requirements of three capabilities, `entity-state-follower`, `graph-index` and
`graph-embedding`; none is added). Closes #890. Milestone `v0.1.0-alpha.14`.

## Why

The whole-repository review at `v0.1.0-alpha.13` found three gaps in the shared follower pieces that the spatial and
temporal index ports (#869, #870) would meet first:

- `follower.ServeQueries` given a responder no query verb names subscribes nothing, returns no error and logs an empty
  subject list: the component boots healthy and answers nothing. A handler whose name no verb declares is dropped
  silently.
- `follower.Open` stopped during its wait for `ENTITY_STATES` reports "bucket not available after the startup wait":
  an ordinary shutdown is logged as a missing bucket, and the context's error is lost.
- graph-index and graph-embedding accept a negative `startup_attempts` or `startup_interval_ms` at construction and
  fail only at `Start`; graph-lexical already refuses them at construction.

## What changes

- `ServeQueries` refuses, class invalid and before any subscription, a responder no verb names and a handler name that
  is not one of that responder's verbs, naming the responder or the handler.
- `Open` returns the context's error (`context.Canceled` or `context.DeadlineExceeded`, still transient to
  `errs.IsTransient`) when its wait ended because the context did; a wait that runs out keeps today's error.
- graph-index's and graph-embedding's `Validate` refuse a negative `startup_attempts` or `startup_interval_ms`, naming
  the key, as graph-lexical's does.

What an operator sees change: a configuration with a negative startup wait fails at composition instead of at
`Start`; a process stopped during boot logs the cancellation instead of a missing bucket. Subjects, replies, defaults
and stored formats stay as they are; no component in the tree passes an unknown responder or extra handler today.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A component that asks to answer queries under a name no query is declared for, or hands over an answer for a query
  that is not its own, fails to start, rather than starting and logging a warning (D1).
- A start that is stopped while it waits for the entity bucket reports that it was stopped; it keeps the "try again"
  meaning it has today, so nothing that retries a failed start behaves differently (D2).
- graph-index and graph-embedding check the startup wait with two lines each, as graph-lexical does, rather than
  through a new shared check (D3).

## Impact

`graph/follower` (`serve.go`, `follower.go`, their tests), `processor/graph-index/config.go`,
`processor/graph-embedding/config.go` (checks, field comments, tests), and the three spec deltas. No exported symbol,
subject, stored format or `go.mod` change. Not in scope: #891 (the query position check and reply, next in the
milestone, same files) and the resource watcher's "entering fallback mode" log line, which other callers share.
