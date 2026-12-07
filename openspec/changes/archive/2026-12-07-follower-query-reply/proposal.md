# Proposal: follower-query-reply

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:25be63586323

Track: `design` (new exported surface in `graph/follower` and `graph`; changes `entity-state-follower` and
`graph-transport-boundary`). Closes #891. Milestone `v0.1.0-alpha.14`.

## Why

Every follower-style query responder writes the same steps around its own read: refuse while the follower is not
ready, read the indexed revision before the first read, refuse a `min_revision` above it, count the damaged entities
before and after the read and keep the larger, and wrap the data in the reply envelope. graph-index and graph-lexical
each write them by hand, and the order of those steps is a correctness rule stated only in graph-index's comments. The
spatial and temporal ports (#869, #870) would write them a third and fourth time. The owner placed this change ahead
of the spatial port so those ports use one piece.

## What changes

- `graph/follower` gains one call that does the readiness check, reads the revision, refuses a `min_revision` above
  it and takes the first damaged count, returning a position; the position builds the reply, taking the second count.
  The order rule is stated once, on that piece, with a test that fails when either count or the revision is read at
  the wrong time.
- `graph` exports the invalid-request and internal-error refusals beside `graph.DecodeQueryRequest`, which uses the
  first.
- graph-index and graph-lexical move onto both; graph-embedding, which claims no revision and has its own readiness
  check, takes only the two refusals.

What a caller sees change: nothing. Replies, refusals, codes, details and subjects stay as they are.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A query handler asks the follower for its position once, before it reads, naming any scope it counts damage in, and
  hands its data to that position to answer. The two damage counts always use one scope and the reply always carries
  the revision read with the position. The reply names the component by the name it already gives its follower, so it
  cannot answer under another component's name. Asking before the read stays the handler's rule, stated on the shared
  piece (D1).
- The two error answers every query handler gives (a bad request, an internal failure) are written once, next to the
  shared request decoder, so non-follower responders can use them too (D2).
- Only the three components the issue names move now. graph-embedding keeps its own readiness check and its reply that
  claims no revision; graph-query's and graph-ingest's copies of the refusals are added to the existing adoption list
  (#888) (D3).

## Impact

`graph/follower` (one method, one type with one method, package comment, ledger contract), `graph` (two functions,
ledger contract), graph-index, graph-lexical, graph-embedding (about 70 production lines removed), `component/README.md`
§ New component, the developer contract's helper table, `docs/repository-map.md`. No stored format, subject, wire shape
or `go.mod` change.

Merge order: #897 (#890) first, since it changes `graph/follower` and the `entity-state-follower` spec in the same
areas; this branch merges `main` after it and re-reads its premises. Not in scope: graph-embedding's readiness and
reply, graph-index's lenient request decodes (#887), the other components (#888).
