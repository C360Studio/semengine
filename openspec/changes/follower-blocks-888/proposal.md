# Proposal: follower-blocks-888

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:9e1480c98253

Track: `design`. Changes what operators see: six components start refusing a top-level config key written in
another letter case (`design.md`, What operators see). One capability, `component-registration`. No exported symbol
is added or removed. Closes #888. Milestone `v0.1.0-alpha.19`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **This pull request lands the shared pieces that fit as they are; the rest gets its own issue** (D1). Six components
  move to the one strict config decode, and graph-clustering, graph-query, graph-ingest and the rule processor drop
  their own copies of the input check, the startup wait, the query subscribe loop, the request decode and the query
  refusals. The in-memory index shell that spatial and temporal share, the per-entity revision guard three indexes
  share, and the copied integration-test helpers have no shared piece yet; a new `backlog` issue lists them and #888
  closes. The other choices: build those shared pieces here too, or move only the config decodes.
- **The websocket output moves too** (D2). It is not on #888's list, but it would otherwise be the one component left
  whose config keys match in any letter case. The other choice leaves it and files it.
- **graph-ingest's config decode moves here, merged after #300's pull request** (D3). Both edit the same file in
  different functions. The other choice leaves graph-ingest and files it.

## Why

Issue #888 lists components still carrying their own copies of blocks PR #881 made shared. The milestone settles what
beta.1 keeps; the copy operators see is the config decode, which today refuses a key in another letter case in five
components and the rule processor and accepts it in the other six.

## What Changes

- graph-clustering, graph-query, graph-gateway, objectstore, graph-ingest and the websocket output decode their
  configuration with `component.DecodeConfig`; each gets `TestConfigRefusesKeyInAnotherCase`.
- graph-clustering checks its input with `follower.CheckInputs` and declares `follower.InputPort`; it and the rule
  processor leave a zero startup wait to the follower.
- graph-query subscribes with `follower.ServeQueries`, decodes requests with `graph.DecodeQueryRequest`, and refuses
  with `graph.InvalidQueryRequest` and `graph.InternalQueryError`; graph-ingest's two inline refusals use them too.
- A `backlog` issue lists the copies with no shared block (`design.md`, Context).

## Capabilities

`component-registration`: "Follower components refuse a top-level key in another letter case" becomes "Components
refuse a top-level key in another letter case" and names the eleven components.

## Impact

`processor/graph-clustering`, `processor/graph-query`, `processor/graph-ingest` (`component.go`, `query.go`),
`processor/rule`, `gateway/graph-gateway`, `storage/objectstore` (`component.go`), `output/websocket`. Shared files:
`processor/graph-ingest/component.go` with #300 (PR #1075). #930 (PR #1069) edits `storage/objectstore/content.go`,
not `component.go`. No ledger row changes. Consumers call `Register` and `DefaultConfig` and are unaffected unless a
deployment's config spells a key in another case.
