# Design: fix-890-follower-serve-open

## Context

Read at `16a633e1`.

- `graph/follower/serve.go:36-58`: `ServeQueries` keeps the `graph.QueryVerbs()` entries whose `Responder` equals its
  argument and refuses a kept verb with no handler (`:40-44`). A responder no entry names leaves the list empty: no
  subscription, nil error, `query handlers registered subjects=[]`. A handler key no kept verb names is never read.
- Callers: graph-index (`processor/graph-index/component.go:286`), graph-lexical (`processor/graph-lexical/component.go:226`)
  and graph-embedding (`processor/graph-embedding/component.go:433`); each `queryHandlers()` map holds exactly its
  responder's verb names (`processor/graph-index/query.go:37-48`, `processor/graph-lexical/query.go:17-21`,
  `processor/graph-embedding/query.go:18-23`). The spatial and temporal responders are declared
  (`graph/query_verbs.go:38,42`) and served by nothing yet.
- `graph/follower/follower.go:190-198`: `Open` builds a `resource.Watcher` and, when `WaitForStartup` returns false,
  returns transient "bucket ENTITY_STATES not available after the startup wait". `WaitForStartup` returns false both
  when its attempts run out and when the context ends between attempts (`internal/resource/watcher.go:111-142`).
  `errs.IsTransient` already reports `context.Canceled` and `context.DeadlineExceeded` as transient
  (`pkg/errs/errs.go:165-171`). Open's callers wrap its error and read only its class: graph-index, graph-lexical,
  graph-embedding, graph-clustering (`processor/graph-clustering/component.go:216-231`) and the rule entity input
  (`processor/rule/entity_input.go:168-178`). No code matches the message.
- `processor/graph-lexical/config.go:63-68` refuses a negative `startup_attempts` or `startup_interval_ms` in
  `Validate`; `processor/graph-index/config.go:31-56` and `processor/graph-embedding/config.go:48-76` do not, and
  `follower.Open` refuses them at `Start` (`graph/follower/follower.go:180-183`).
- No open pull request touches these files: #895 changes graph-query's spec only so far; #896 has no files yet.
  #891, next in the milestone, claimed by #898 (no files yet), edits the follower's query pieces; this change merges
  first.

## Goals / Non-Goals

Goals: the three Definition-of-Done items of #890, each with a test seen to fail first.

Non-goals: the watcher's "entering fallback mode" log line (natsclient's `client.go:1659` shares the watcher, and
`Open`'s own error now says what happened); moving the startup-wait check into a shared helper; #891's scope.

## Decisions

**D1. What ServeQueries does with a mismatch.** (a, recommended) Before subscribing, refuse, class invalid, an unknown
responder and any handler key absent from that responder's verbs, naming the responder and the offending key. When
several keys are invalid, which one is reported is unspecified: the check walks the map directly. Cost: a few lines;
forecloses passing a shared handler map to several responders, which no caller does.
(b) Log a warning and serve what matches: the component still boots answering nothing, the defect #890 names.
Adopter seam: a new responder (spatial, temporal) that passes the wrong constant or a misspelled handler key fails
`Start` with an invalid error naming it; doing nothing else is correct.

**D2. What Open returns when its wait ended with the context.** (a, recommended) After a false wait, when `ctx.Err()`
is set, return it wrapped with `errs.Wrap` ("wait for ENTITY_STATES"): an error matching the context's error with
`errors.Is`, `context.Canceled` for cancellation and `context.DeadlineExceeded` for an expired deadline, for which
`errs.IsTransient` stays true; no follower, and no report that the bucket is unavailable. Otherwise today's transient
error naming the bucket. A wait that ran out of attempts
and saw the context end in its last check reads as the context's end, which is what stopped the process.
(b) Keep today's error and join the context's error to it: the message still blames the bucket. Adopter seam: none;
callers read only the class, which does not change.

**D3. Where the negative startup wait is refused.** (a, recommended) Two checks in each `Validate`, worded as
graph-lexical's, and each field's comment says construction refuses a negative value. (b) A `follower` helper the three
components call: new exported surface for four lines. `Open` keeps its own refusal
for components that build `follower.Config` without a configuration (rule, graph-clustering).

## Risks / Trade-offs

- D1 changes `ServeQueries`' contract for a caller with an extra key; none exists in the tree or in a consumer, since
  the function is new in `v0.1.0-alpha.13`.
- D2's test hands `Open` a context already cancelled and one whose deadline has already passed; a context ending
  between attempts takes the same branch of `WaitForStartup` (`internal/resource/watcher.go:127-131`) and is not
  driven separately.

## Migration Plan

None: no stored format, subject or default changes.

## Open Questions

None.
