# Design: follower-blocks-888

## Context

Measured on `main` at `de04db2b`. The shared blocks: `component.DecodeConfig` (`component/validation.go:242`),
`follower.InputPort`, `follower.CheckInputs` (`graph/follower/inputs.go:13`, `:21`), `follower.ServeQueries`
(`graph/follower/serve.go:24`), the follower's zero-means-30-by-500-ms startup wait (`graph/follower/follower.go:248-259`),
`graph.DecodeQueryRequest`, `graph.InvalidQueryRequest`, `graph.InternalQueryError` (`graph/query_request.go:16-38`).

Each copy #888 and its comments list, against `main`:

| Component | Copy on `main` | Fits the shared block as is |
| --- | --- | --- |
| graph-clustering | config decode `processor/graph-clustering/config.go:161-190`; input check `:91-108`; startup defaults `:133-138` | yes; the removed-key guidance (`:26-41`) stays before the decode |
| graph-query | config decode `processor/graph-query/component.go:68-84`; verb loop `query.go:109-140`; request decode `:385-395`; refusals `:455-461` | yes |
| graph-gateway | config decode `gateway/graph-gateway/config.go:111-126` | yes |
| objectstore | config decode `storage/objectstore/component.go:205-218` | yes |
| graph-ingest | config decode `processor/graph-ingest/component.go:218-237`; refusals inline `query.go:84`, `:101` | yes |
| graph-ingest | verb loop `query.go:47` (a start-completed gate, its own subscription type); mutation decode `canonical_mutations.go:471` (required-field checks, not a query verb) | no |
| rule | startup defaults `processor/rule/config.go:70-71`, `processor.go:178-184` | yes |
| rule | entity input check `config.go:218-225` (one resolved port among message inputs) | no |
| websocket (not on #888) | config decode `output/websocket/config.go:86` through `SafeUnmarshal`, which has no letter-case check | yes |
| spatial, temporal | the in-memory follower shell: `component.go` and `config.go` differ only in names; `answer`, `queryLimit`, `outOfBound`, the scan, `deliver`, `cleanup` | no shared block exists |
| lexical, spatial, temporal | the per-key revision guard (`processor/graph-lexical/apply.go:81`, `processor/graph-index-spatial/index.go:175`, `processor/graph-index-temporal/index.go:226`) | no shared block exists |
| tests | about 20 integration-test helpers copied across lexical, spatial and temporal; `ensureEntityStates` in six files | no shared block exists |

The rule processor already refuses a key in another letter case with its own exact-key check (`config.go:124-128`).

## Goals / Non-Goals

Goals: one config decode for every component before beta.1, so an operator's key in another letter case is refused
everywhere, not in six components of twelve; each remaining copy of a shared block that fits as is goes.
Non-goals: a new shared block; any query reply, subject or port change; graph-ingest's verb loop and mutation decode;
the rule entity input check.

## Decisions

### D1. Land what operators see and what fits; file the rest (recommended)

- **A (recommended).** This PR moves the six config decodes (graph-clustering, graph-query, graph-gateway,
  objectstore, graph-ingest, websocket) onto `DecodeConfig`, and removes each copy the table marks "yes". The three
  rows with no shared block go to one new `backlog` issue, which names their sites; #888 closes. Cost: about 300
  changed lines, one capability's spec. Forecloses nothing: the filed work needs no surface change.
- **B.** A plus a new shared in-memory follower shell and revision guard. Cost: a new package with exported surface a
  design of its own must settle, about 1,000 lines moved across three components, for no change a consumer or
  operator sees; it would not land in this milestone's order.
- **C.** Only the config decodes. Leaves the follower and query copies listed and #888 open.

### D2. The websocket output moves too (recommended)

It is not on #888's list, but once the others move it would be the one component whose top-level keys any letter
case matches. The other choice leaves it and files it. Moving it now makes the rule hold for every component at
beta.1.

### D3. graph-ingest's decode lands here, after #1075 (recommended)

PR #1075 (#300) edits `processor/graph-ingest/component.go` in another function; the milestone orders #300 first,
so this PR merges `main` after #1075 lands. The other choice leaves graph-ingest and files it, leaving the most configured
component case-insensitive at beta.1.

## What operators see

- A top-level config key that matches a field only in letter case (`"Ports"`, `"Bucket_Name"`) is refused, naming both
  spellings, by the six components that move. A configuration that works today with exact keys is unchanged.
- graph-ingest's refusal of a bad config becomes class invalid, as the other components' already is.
- Wording, not class or code, changes in graph-clustering's refusal of a wrong input list and in graph-query's refusal
  of a request with bytes after it. graph-query now refuses a verb with no handler before it subscribes any.

## Risks / Trade-offs

- A deployment that wrote a key in another case stops at boot. That is the point of the rule, and the refusal names
  the spelling to use; the PR body lists it for the upgrade notes.
- Merge order with #1075 (D3): a textual conflict in `component.go` is resolved by a merge of `main`, which needs a new
  review record if it touches this PR's files.

## Migration Plan

None in code. The upgrade notes say: write each top-level config key as the component's schema spells it.

## Open Questions

None beyond D1-D3, each with its recommendation.
