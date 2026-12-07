# Proposal: port-869-graph-index-spatial

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:c7898b607d02

Track: `design` (adds the `graph-index-spatial` capability; changes `component-registration` and
`graph-transport-boundary`). Closes #869 and #111. Milestone `v0.1.0-alpha.14`, fifth unit
(#840 -> #868 -> #890 -> #891 -> #869 -> #111).

## Why

graph-query's `spatial` verb has no responder: the spatial index is not ported. At the pin it is 4,185 lines with its
own copy of the component shell, and reading it found seven defects, among them the last open item of #111: a failed
index write leaves an entity out of every answer while the index reports ready, and a limit cut is not marked.

## What changes

- `processor/graph-index-spatial` lands as a plug-in on `graph/follower` with `component.Lifecycle`, answering
  `graph.spatial.query.bounds` and `graph.spatial.query.polygon` once its build has caught up, publishing its own
  readiness key, with strict configuration (`workers`, `batch_size` and `geohash_precision` refused).
- The index is kept in memory and rebuilt on every start, as graph-lexical's is, so `SPATIAL_INDEX` and its catalog
  row go (D1). A moved entity leaves its old position, a deleted one leaves the index.
- A reply says what it left out (D2): `truncated` for a limit cut, the envelope's damaged count, and a new
  `unusable_locations` count. Results are ordered by entity ID before the limit.
- A box across the antimeridian is answered; a polygon with a malformed ring is refused (D4).
- `graph` gains the `polygon` verb row and its request type (D3); `graph/readiness` gains the spatial key (D5).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The spatial index lives in memory and is rebuilt at every start** (recommended), instead of in its own storage
  bucket. Indexes are internal to the graph family, and callers outside it use the query verbs, never an index
  bucket (your rule of 2026-12-07), so this can be reversed later with no change callers see. With no stored index a
  write cannot fail, a moved entity cannot linger at its old place, and a deleted one cannot stay, for about half the
  code. The cost: every start reads every stored entity again, so time to ready grows with the store, and memory
  grows with every entity key seen since start; a stored index built as graph-index's is would start faster on a
  large store. This changes the earlier note on #869 that the port declares the bucket, and one line of the
  processor-shell decision record (D1).
- **An answer counts what it left out, by cause** (recommended): a flag when the limit cut it, the count of entities
  whose stored value does not decode, and a new count of entities whose location cannot be used. That answers the
  last item of #111 (D2). An entity given two latitudes or two longitudes, which two sources can write, is counted
  there rather than placed at the last value as before.
- **The polygon search is kept** (recommended): semconnect calls it, and it is why the GeoJSON package was ported (D3).
- **A box may cross the 180th meridian**, written either way callers write it today, and a polygon with no ring, or
  a ring not closed or too short, is refused instead of searched (D4).
- **At most 1,000 results per answer** (recommended), 100 when none is named; more is refused (D4).
- **Three old settings are refused at start** (the worker count, the batch size and the cell precision), since none
  changes what the index does (D5).
- **A search is bounded** (recommended): a polygon of more than 1,000 corners is refused, and a search past 5
  seconds is refused. A search can delay new entity updates for as long as it runs; the port measures that (D4).
- **Two copies of the spatial index in one configuration are refused at start** (recommended), instead of both
  running and overwriting each other's readiness; the index declares its search subjects as graph-query does (D5).

## Impact

New package (about 650 production and 1,300 test lines), one admission-ledger row, the `graph-index-spatial` spec,
`graph` (one verb row, one request type, one reply field, one constant removed), `graph/readiness` (one constant),
`graph/kvcatalog` (one row removed), docs naming the responder as absent. semconnect edits two config files. No
`go.mod` change. Merge order: no open overlap. #870 (temporal) decides its own index home in its own design.
