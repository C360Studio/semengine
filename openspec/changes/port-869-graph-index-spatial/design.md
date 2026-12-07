# Design: port-869-graph-index-spatial

Issues #869, #111 (item 4). Base `211a3d58`. Pin `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`. Ledger row: new,
`processor/graph-index-spatial`, disposition `adapt`. Inventory: `inventory.md` (not yet independently reviewed);
probes: `notes/probes.md`.

## Context

- **The pin** (`inventory.md` §1-3): 4,185 Go lines (1,526 production, 2,659 tests). Its own shell and watch loop
  (`component.go:166-764`), a cell-keyed `SPATIAL_INDEX` written by one unretried read-then-write
  (`component.go:901-954`), and two verbs with bare-array replies (`query.go:71-108`, `:287-347`). Its tests pass five
  times shuffled and under `-race` (P1). The probes show seven defects: a moved entity stays at its old position (P2),
  a delete is a no-op (P3), a failed write is silent (P4, #111), a limit cut is unmarked and differs run to run (P5,
  #111), an antimeridian box finds nothing (P6), a corrupt cell drops its neighbours (P8), and unknown keys and any
  limit pass (P9). `geohash_precision` 1-3 and 9-12 bin as 7 (P7); `workers` and `batch_size` do nothing.
- **Already here**: the `bounds` row (`graph/query_verbs.go:106-107`), `SpatialHit`, `SpatialData` (`results`,
  `truncated`) and `SpatialBoundsRequest` (`graph/query_search_types.go:72-121`), the `SPATIAL_INDEX` constant and
  catalog row (`graph/constants.go:24`, `graph/kvcatalog/kvcatalog.go:181`), graph-query's forward
  behind `spatial_enabled` (`processor/graph-query/query.go:36`, `:162-163`), `graph/geo/geojson`, and the follower
  pieces (`graph/follower/query.go:32`, `:53`; `serve.go`; `inputs.go`). No spatial readiness key
  (`graph/readiness/watcher.go:47-65`). The location predicates are `vocabulary/predicates.go:31-36`; the owner ruled
  the port reads those constants (#9, PR #48 surface-audit ruling 1).
- **Consumer** (`inventory.md` §9): semconnect calls `bounds` and `polygon` as required ports, already must move to
  the enveloped reply, and composes the component with keys this port refuses.

## Goals / Non-Goals

Goals: the #869 Definition of Done and #111 item 4; P2-P9 fixed. Non-goals: radius, MultiPolygon and polygon
antimeridian support; a graph-query `polygon` forward (the pin has none); temporal (#870), which takes D1's answer.

## Decisions

**D1. Where the index lives.** The owner's rule (2026-12-07, on #869): an index is internal to the graph family;
callers outside it reach spatial data only through the query verbs (`bounds`, `polygon`), never by reading an index
bucket. So who reads the bucket has no bearing here; the choice rests on internal merits.
**(in memory, rebuilt on every start, recommended)** As graph-lexical's word index: a
map of entity to position, filled from the follower's deliveries (it applies `Entry.Value`, ignores a delivery at or
below the revision it holds for the key), removed on a delete or a damaged value. `SPATIAL_INDEX`, its catalog row and
`graph.BucketSpatialIndex` go; `DeclarePorts` returns no output and `ports.outputs` is refused, as graph-lexical does.
A write that can fail no longer exists, so P2, P3, P4 and P8 cannot happen, and nothing needs ADR-110's retry loop,
a repair loop or a reverse index. The follower replays every entity at each start whichever option is chosen, so
the bucket bought no faster start. Costs: about 150-200 bytes per located entity in memory; each instance holds its
own copy; a query scans every located entity (no grid; `// shortcut:` until a measured query is slow); changes
ADR-108 Decision 6's "buckets unchanged" and the owner-recorded note on #869 that this port declares
`SPATIAL_INDEX` (owner question 1). **(carry `SPATIAL_INDEX`, fixed)** Writes through `UpdateWithRetryRead`
(ADR-110 Q1), an entity-to-cell map to clear the old cell, a sweep of rows the replay did not see, graph-index's
failed set with a repair loop, and `kv-write` output plus the `component-registration` bucket requirements; each
query reads up to 10,000 cells. About twice the code, and a stored copy that can drift from `ENTITY_STATES`, to
rebuild what each start replays anyway. **(nothing)** P2-P9 carried.
The `ports.outputs` refusal lives in the `graph-index-spatial` spec, as graph-lexical's does: the bucket requirement
the #869 note named covers bucket writers, and its aim (no config advertising an unmade write) is met by refusing every
output. Seam: none for a caller; a config listing `ports.outputs` fails at boot naming the remedy.

**D2. What a reply declares (#111 item 4).** **(recommended)** Three counts, each with one cause: `truncated` when
more matched than `limit`; the envelope's `damaged_entities` (values that do not decode, through `Position.Reply`, no
filter); and a new `SpatialData.Withheld` (`withheld`): entities that carry a location predicate the index cannot use
(a missing partner, a non-number, not finite, out of range, or more than one value), whatever the box. It is the
exported-surface change #111 asks for, as graph-lexical's `bodies_not_indexed`; the verb stays ready while it counts,
as ADR-084 reads spatial readiness (responder up, pin `:116`, here `:146`). Pin behaviour change: two values of one
location predicate, which two sources can write (`openspec/specs/graph-entity-writes/spec.md:28-29`), are withheld;
the pin used the last float64 (`component.go:881-899`). semconnect writes one of each. Under D1's second option it
would count failed writes instead. **(report a bad location as damaged)** No new field, but `Stuck` would tell the
operator to rewrite a value that decodes, and the entity's other indexes are fine. **(graph-index's withholding)**
Refuse every query while any entity is withheld: one bad latitude stops the verb. Seam: a caller reads `withheld` and
`truncated`; zero in both and in `damaged_entities` means nothing was left out.

**D3. The polygon verb is carried** (recommended): semconnect calls it as a required port
(`gateway/cs-api/component.go:271`) and it is why `graph/geo/geojson` was ported (#868). New: a `polygon` row on
`graph.spatial.query.polygon` (enveloped, `SpatialData`) and `graph.SpatialPolygonRequest` (`polygon` as raw JSON,
`limit`, `min_revision`). Not forwarded by graph-query. **(drop it)** semconnect would filter a `bounds` answer itself.

**D4. Request rules.** Both verbs decode with `graph.DecodeQueryRequest`; `limit` 0 means 100, 1 to 1,000 is used,
anything else is refused `invalid_request` (semconnect's default maximum is 1,000). Results are the matches with the
smallest entity IDs, ascending. **Bounds:** all four finite, latitudes in [-90, 90], `south` <= `north`, else refused.
Longitude, with span = `east` - `west`, plus 360 when negative (RFC 7946 §5.2 writes a crossing box with `west` >
`east`), refused when still negative: every longitude matches when span >= 360, else one matches when (lon - `west`)
mod 360, taken in [0, 360), is at most span. So P6's box and the classifier's `east` above 180 both work. **Polygon:**
`polygon` required; a kind other than `Polygon` refused naming it; a polygon with no ring refused; a ring with fewer
than four positions or not closed refused naming the ring (RFC 7946 §3.1.6; the #868 design left this here); then
`Normalize` and `Contains`. A polygon crossing the antimeridian is read as drawn, planar, as `geojson` documents.

**D5. Component shape.** As `component/README.md` § New component: `component.Lifecycle`, `follower.Open` with `Key:
readiness.KeyGraphIndexSpatial` (new, equal to `graph.ResponderGraphIndexSpatial`; ADR-108 owner question 2 ruled
that spatial publishes its own key), `Failed` (0, nil), `follower.ServeQueries` with the responder constant,
`component.DecodeConfig`, default input `follower.InputPort()`, `Validate` calling `follower.CheckInputs`, negative
startup waits refused. Config: `ports`, `startup_attempts`, `startup_interval_ms`; `workers`, `batch_size` and
`geohash_precision` are refused by name. Two rules from #891 become checks: `TestReplyProducerIsResponder` (the
reply's `producer` equals the responder constant and the published key) and, per handler, a malformed request on a
follower that is not ready is refused `invalid_request`, not `index_not_ready` (checks before the position); that
the position is taken before the index read is a line the reviewer's record confirms. Gauges `located` and `withheld`.

**D6. Decision records.** ADR-108 Decision 6 kept (two types, `workers` removed, names and subjects kept) except its
bucket, dropped under D1 (owner question 1; an amendment note in its Status). ADR-110 Decision 7's spatial site
(`component.go:944`) disappears with the write. ADR-068 D1 (pin; no TTL on live buckets; spatial's delete a no-op)
and ADR-073 (`:144`, reverse index) are answered by D1: a delete removes the entity. ADR-060's out-of-scope spatial
seam (pin `:268`) ends: refusals are classified. ADR-044 and ADR-075 not ported, as #868 D5 ruled (the
index stays framework-owned, as ADR-075 `:75` says). ADR-081: on the follower. ADR-084 kept (D2).

**D7. Shape sweep** (`inventory.md` §3). Required: predicate literals become the vocabulary constants (owner ruling);
the copied shell and its test hook go (ADR-108, back-door rule); dead config and `SpatialResult` go (surface audit);
the advertised-absent precision, batching and bare-predicate text is not carried. Moot under D1: the bin rule's two
spellings and the two cell fetchers. Kept exports, as every component: `Register` (semconnect
`cmd/cs-graph-backend/main.go:126`), `CreateGraphIndexSpatial`, `DeclarePorts`, `Config`, `DefaultConfig`,
`Component`. Pin `README.md` becomes the package README (4.1); `INTEGRATION_TEST_REQUIREMENTS.md`,
`TEST_DELIVERABLES.md` plan uncarried tests and are dropped. No pin test is carried as written: they test the shell,
the cells or a fake transport, and use `time.Sleep` or `t.Skip` (P1); `filterEntitiesByPolygon`'s cases come back as
polygon tests.

**D8. One pull request.** About 650 production and 1,300 test lines after D1, well inside the guide, one lifecycle
owner. It closes #869 and #111. No open PR overlaps (#901 is this claim); #870 follows.

## Issues

Closed by this PR: #869 and #111 (tasks 3-5). Comments (task 5.1): #141, spatial's site retired by D1, open for
temporal; #109, #196 and #195, spatial's part done by D5 (#109 closes with #870); #892, spatial owns no bucket under
D1; #870, D1 and D2 are its precedent.

## Risks / Trade-offs

- Memory grows with located entities, held per instance; a scan per query. Measured in task 3.2 at 100,000 entities.
- `withheld` counts every withheld entity, not only those near the box: an unknown position cannot be placed.
- Pin data in a live `SPATIAL_INDEX` is ignored; deployments wipe and rebuild (owner, 2026-10-11).

## Migration Plan

semconnect: decode the envelope (already required), drop `ports.outputs`, `geohash_precision`, `workers` and
`batch_size` from `deploy/semstreams.json` and `conformance/compose.semstreams.config.json`, and may stop refusing
antimeridian boxes. Listed in the PR body; consumers migrate (owner).

## Open Questions

1. **Owner:** in memory (D1, recommended) or carry `SPATIAL_INDEX`? Recommended: memory; each start replays
   anyway, nothing can drift, half the code.
2. **Owner:** does `withheld` plus `damaged_entities` plus `truncated` close #111 item 4? Recommended: yes.
3. Limit ceiling 1,000 (recommended) or none, as at the pin?
