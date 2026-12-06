# Proposal: follower-shared-blocks

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:27e6b9aa11f7

Track: `design` (new exported surface in `component`, `graph` and `graph/follower`; changes `component-registration`,
`entity-state-follower`, `graph-index` and `graph-transport-boundary`). Closes #874. Milestone `v0.1.0-alpha.13`.

## Why

Each follower-style component writes the same blocks again: subscribing its query verbs (five copies), strict decoding
of its configuration (eight), and the check of its `ENTITY_STATES` input with its startup wait (five). Strict decoding
of a query request is a fourth (four copies). The spatial and temporal index ports (#869, #870) would add two copies
of each. The owner placed this change ahead of them so they are written against one settled pattern.

## What changes

- `graph/follower` serves a component's declared query verbs from a handler map, offers the follower's input port
  definition and its check, and owns the startup wait's default (30 attempts, 500 ms apart).
- `component.DecodeConfig` decodes a configuration strictly: a key the target does not define, data after the object,
  and a key that matches an ordinary field only in letter case are refused, all invalid class. Keys inside lists,
  embedded structs and values that decode themselves (`ports` among them) keep today's case handling. It validates
  nothing.
- `graph.DecodeQueryRequest` decodes a query request strictly and refuses with `invalid_request`.
- graph-lexical, graph-index and graph-embedding move onto all of them. Moving the other components is optional
  maintenance, listed in one tracking issue.

What an operator sees change: the three components refuse a top-level configuration key written in another letter
case (`Workers`); graph-index and graph-embedding refuse a second `ENTITY_STATES` watch input; a negative startup
value is refused where graph-index and graph-embedding quietly used ten attempts. Subjects, replies, defaults and
stored formats stay as they are.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- The shared code that answers a component's queries lives with the follower code those components already use,
  rather than in a new package or in the NATS client. A component hands over its list of handlers and gets back what
  it must close on stop (D1).
- Component configuration gets one strict decoder that also refuses a key written in the wrong letter case, as the
  configuration file and services already do, for ordinary fields; keys inside lists and port definitions are not
  case-checked. Checking values stays the component's own step, after its defaults (D2).
- Operators keep listing the follower's input as today; the framework gives the one correct definition and one check.
  A second copy of that input is refused. Whether inputs should move into code, as written buckets now do, waits for
  that change's own answer (D3).
- The follower decides how long a component waits for the entity bucket at start, so a component that sets nothing
  gets today's wait, and a negative value is refused instead of quietly replaced (D4).
- Query requests get one strict decoder, used by word search and embedding search now. Making the relationship-index
  verbs strict changes what callers may send, so it is filed as its own issue rather than done here (D5).
- Only the three components the issue names move now; the rest are listed for later, by choice (D6).

## Impact

`component` (one function, README section, ledger contract), `graph` (one function, ledger contract), `graph/follower`
(three functions, the wait default, package comment, ledger contract), graph-lexical, graph-index, graph-embedding
(about 150 production lines removed), `docs/repository-map.md`, and #880's "New component" checklist and helper table.
No stored format, subject or `go.mod` change.

Merge order: #879 (#875) first, since it rewrites graph-index's and graph-embedding's port handling in the same files;
then #880 (#873); then this pull request, which merges `main` after each. Not in scope: lifecycle (ruled out by the
issue), graph-index's and graph-ingest's lenient request decodes (filed), the other components (tracking issue).
