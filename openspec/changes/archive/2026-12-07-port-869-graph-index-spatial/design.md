# Design: port-869-graph-index-spatial

Issues #869, #111 (item 4). Base `211a3d58`. Pin `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`. Ledger row: new,
`processor/graph-index-spatial`, disposition `adapt`. Inventory: `inventory.md` (INVENTORY PASS at `95c19c4c`);
probes: `notes/probes.md`.

## Context

- **The pin** (`inventory.md` §1-3): 4,185 Go lines (1,526 production). Its own shell and watch loop
  (`component.go:166-764`), a cell-keyed `SPATIAL_INDEX` with one unretried read-then-write (`:901-954`), bare-array
  replies (`query.go:71-108`, `:287-347`). Tests pass shuffled and under `-race` (P1). Defects (P2-P9): a moved entity
  stays at its old place, delete is a no-op, a failed write is silent and a limit cut unmarked (#111), an antimeridian
  box finds nothing, a corrupt cell drops its neighbours, any key and limit pass; precision 1-3 and 9-12 bin as 7.
- **Already here**: the `bounds` row (`graph/query_verbs.go:106-107`), `SpatialHit`, `SpatialData`,
  `SpatialBoundsRequest` (`graph/query_search_types.go:72-121`), the `SPATIAL_INDEX` constant and catalog row
  (`graph/constants.go:24`, `graph/kvcatalog/kvcatalog.go:181`), graph-query's `spatial_enabled` forward
  (`processor/graph-query/query.go:36`, `:162-163`), `graph/geo/geojson`, the follower pieces (`graph/follower`).
  No spatial readiness key (`graph/readiness/watcher.go:47-65`). The port reads `vocabulary/predicates.go:31-36`
  (owner ruling, #9, PR #48 surface audit 1).
- **Consumer** (`inventory.md` §9): semconnect calls `bounds` and `polygon` as required ports, already must move to
  the enveloped reply, and composes the component with keys this port refuses.
- **Fable read** (owner's PM session, PR #901 comment 7493609157, at `4bddba99`): sound, agrees with D1; its six
  points are folded in: D1's start trade and per-key memory, #885 (D5), the polygon cost bound (D4), the
  `unusable_locations` name (D2), and #870 as precedent only.

## Goals / Non-Goals

Goals: the #869 Definition of Done and #111 item 4; P2-P9 fixed. Non-goals: radius, MultiPolygon and polygon
antimeridian support; a graph-query `polygon` forward (the pin has none); temporal (#870), which decides in its own
design with its own facts (two buckets and a reverse map there); this one is precedent only.

## Decisions

**D1. Where the index lives.** The owner's rule (2026-12-07, on #869): an index is internal to the graph family;
callers outside it reach spatial data only through the query verbs (`bounds`, `polygon`), never by reading an index
bucket. The choice rests on internal merits. **(in memory, rebuilt on every start, recommended)** As graph-lexical's
word index: a map of entity to position, filled from the follower's deliveries (it applies `Entry.Value`, ignores a
delivery at or below the revision it holds for the key), removed on a delete or a damaged value; `SPATIAL_INDEX`, its
catalog row and `graph.BucketSpatialIndex` go. No write can fail or drift (P2, P3, P4, P8 cannot happen; no retry
loop, repair loop or reverse index). The trade: a start that grows with the store, since every value is delivered and
decoded at each start, where a bucket built like graph-index's keys-only warm restart lists and writes nothing over an
unchanged store (`processor/graph-index/component.go:239-241`; `openspec/specs/graph-index/spec.md:343-355`). Memory
anyway: a position costs almost nothing to derive, so the start cost is delivering values, which graph-lexical already
pays; Deliver does no I/O, so a full-value replay does not back up as graph-index's did (`:239-240`); a move is one
map write, not a shared cell rewritten (pin `component.go:901-954`); the owner's rule makes it reversible, no wire
change. Marked `// shortcut:`, upgrade trigger: time to ready on a measured store (task 3.2 records it). Memory is
held per `ENTITY_STATES` key delivered since start, located or not, deleted keys included (the held revision, as
`processor/graph-lexical/apply.go:343-344`), and grows until restart; each instance holds its own; a query scans every
located entity (no grid, a second `// shortcut:`). It changes ADR-108 Decision 6's "buckets unchanged" and the
owner-recorded note on #869 (owner question 1). **(carry `SPATIAL_INDEX`, fixed)** Writes through
`UpdateWithRetryRead` (ADR-110 Q1), an entity-to-cell map to clear the old cell, a sweep of rows the replay did not
see, graph-index's failed set with a repair loop, `kv-write` output and the `component-registration` bucket
requirements; each query reads up to 10,000 cells. Faster to start on a large unchanged store if built keys-only, for
about twice the code, writes that can fail and a copy that can drift from `ENTITY_STATES`. **(nothing)** P2-P9
carried. `ports.outputs` is refused in the `graph-index-spatial` spec, as graph-lexical's is: the bucket requirement
the #869 note named covers bucket writers, and its aim (no unmade write advertised) is met. Seam: none for a caller.

**D2. What a reply declares (#111 item 4).** **(recommended)** Three counts, one cause each: `truncated` when
more matched than `limit`; the envelope's `damaged_entities` (values that do not decode, via `Position.Reply`, no
filter); and a new `SpatialData.UnusableLocations` (`unusable_locations`, named for its cause, since `withhold` means a
refused query, `graph/follower/follower.go:108`): entities with a location predicate the index cannot use (a missing
partner, a non-number, not finite, out of range, or more than one value), whatever the box. The exported change #111
asks for, as graph-lexical's `bodies_not_indexed`; the verb stays ready while it counts, as ADR-084 reads spatial
readiness (responder up; pin `:116`, here `:146`). Pin behaviour change: two values of one predicate, which two
sources can write (`openspec/specs/graph-entity-writes/spec.md:28-29`), are counted, where the pin used the last
float64 (`component.go:881-899`); semconnect writes one. **(report as damaged)** No new field, but `Stuck` would ask
for a value that decodes. **(withhold the verb, graph-index's way)** One bad latitude stops every query. Seam:
`unusable_locations`, `truncated` and `damaged_entities` all zero means nothing was left out.

**D3. The polygon verb is carried** (recommended): semconnect requires it (`gateway/cs-api/component.go:271`); it is
why `graph/geo/geojson` was ported (#868). New: a `polygon` row on `graph.spatial.query.polygon` (enveloped,
`SpatialData`) and `graph.SpatialPolygonRequest` (`polygon` as raw JSON, `limit`, `min_revision`). Not forwarded by
graph-query. **(drop it)** semconnect would filter a `bounds` answer itself.

**D4. Request rules.** Both verbs decode with `graph.DecodeQueryRequest`; `limit` 0 means 100, 1 to 1,000 is used,
anything else is refused `invalid_request` (semconnect's default maximum is 1,000). Results are the matches with the
smallest entity IDs, ascending. **Bounds:** all four finite, latitudes in [-90, 90], `south` <= `north`, else refused.
Longitude, with span = `east` - `west`, plus 360 when negative (RFC 7946 §5.2 writes a crossing box with `west` >
`east`), refused when still negative: every longitude matches when span >= 360, else one matches when (lon - `west`)
mod 360, taken in [0, 360), is at most span. So P6's box and the classifier's `east` above 180 both work. **Polygon:**
`polygon` required; a kind other than `Polygon` refused naming it; a polygon with no ring refused; a ring with fewer
than four positions or not closed refused naming the ring (RFC 7946 §3.1.6; the #868 design left this here); then
`Normalize` and `Contains`. A polygon crossing the antimeridian is read as drawn, planar, as `geojson` documents.
**Cost** (semconnect passes a caller's polygon through, `gateway/cs-api/spatial.go:110,237`): over 1,000 positions
across all rings is refused `invalid_request` naming the ceiling (a drawn area has tens to hundreds; 1,000 edges by
100,000 entities in the box is about 10^8 edge tests); each candidate meets `geojson.ComputeBBox`'s box before
`Contains`. Handlers stop at 5 s, as graph-index's (`processor/graph-index/query.go:26`; pin 10 s, `query.go:76`),
refused transient `internal`. A query can delay deliveries for up to its own duration; task 3.2 measures that wait on
the worst polygon query (`// shortcut:`, trigger: a measured wait that delays readiness). The reply claims only its
position's revision, a lower bound.

**D5. Component shape.** As `component/README.md` § New component: `component.Lifecycle`, `follower.Open` with `Key:
readiness.KeyGraphIndexSpatial` (new, equal to `graph.ResponderGraphIndexSpatial`; ADR-108 owner question 2 ruled that
spatial publishes its own key), `Failed` (0, nil), `follower.ServeQueries` with the responder constant,
`component.DecodeConfig`, default inputs `follower.InputPort()` and `spatial_queries` (operator-listed until #889
rules), negative startup waits refused. `spatial_queries` is a required `nats-request` input on
`graph.spatial.query.*` (`graph.spatial` v1), declared as graph-query declares its own
(`processor/graph-query/config.go:43-54`); `Validate` calls `follower.CheckInputs` with an admit function that accepts
that port alone, and refuses a configuration without it. The second-responder check reads declared `nats-request`
inputs (`composition/analyze.go:245-310`; error by default, `findings.go:78-91`), so a second instance is refused at
boot, not left to overwrite one readiness key and answer twice (#885). Config: `ports`, `startup_attempts`,
`startup_interval_ms`; `workers`, `batch_size` and `geohash_precision` are refused by name. #891's two rules:
`TestReplyProducerIsResponder` (producer = responder = published key) and `TestChecksBeforePosition` (a malformed
request while not ready is `invalid_request`); position-before-read is confirmed in the review record. Gauges
`located` and `unusable_locations`.

**D6. Decision records.** ADR-108 Decision 6 kept (two types, no `workers`, names and subjects) but its bucket
(owner question 1; an amendment note in its Status). ADR-110 Decision 7's spatial site (`component.go:944`) goes with
the write. Pin ADR-068 D1 and ADR-073 `:144` (delete a no-op, reverse index) are answered by D1. ADR-060's spatial
seam (pin `:268`) ends: refusals are classified. ADR-044, ADR-075 not ported (#868 D5; the index stays
framework-owned, ADR-075 `:75`). ADR-081: on the follower. ADR-084 kept (D2).

**D7. Shape sweep** (`inventory.md` §3). Required: predicate literals become the vocabulary constants (owner ruling);
the copied shell and its test hook go (ADR-108, back-door rule); dead config and `SpatialResult` go (surface audit);
the advertised-absent precision, batching and bare-predicate text is not carried. Moot under D1: the bin rule's two
spellings and the two cell fetchers. Kept exports, as every component: `Register` (semconnect
`cmd/cs-graph-backend/main.go:126`), `CreateGraphIndexSpatial`, `DeclarePorts`, `Config`, `DefaultConfig`,
`Component`. Pin `README.md` becomes the package README (4.1); the two test-plan files are dropped. No pin test is
carried as written (shell, cells, fake transport, `time.Sleep`, `t.Skip`; P1); the polygon filter's cases return.

**D8. One pull request.** About 650 production and 1,300 test lines after D1, well inside the guide, one lifecycle
owner. It closes #869 and #111. No open PR overlaps (#901 is this claim).

## Issues

Closed by this PR: #869 and #111 (tasks 3-5). Comments (task 5.1): #141, spatial's site retired by D1, open for
temporal; #109, #196 and #195, spatial's part done by D5 (#109 closes with #870); #892, spatial owns no bucket under
D1; #870, D1 and D2 as precedent only. #885 stays open, graph-lexical's; this port applies its fix (D5), as posted
on #885 (<https://github.com/C360Studio/semengine/issues/885#issuecomment-7494017960>).

## Risks / Trade-offs

- Memory per `ENTITY_STATES` key seen since start (deleted ones too), per instance; the start grows with the store; a
  scan per query. Task 3.2 measures them at 100,000 located among 1,000,000 keys. The revision guard is
  graph-lexical's written again (posted on #888,
  <https://github.com/C360Studio/semengine/issues/888#issuecomment-7493849880>).
- `unusable_locations` counts every such entity, not only those near the box: an unknown position cannot be placed.
- Pin data in a live `SPATIAL_INDEX` is ignored; deployments wipe and rebuild (owner, 2026-10-11).

## Migration Plan

semconnect: decode the envelope (already required); in `deploy/semstreams.json` and
`conformance/compose.semstreams.config.json`, drop `ports.outputs`, `geohash_precision`, `workers` and `batch_size`,
and add the `spatial_queries` input (or drop `ports` for the default); it may stop refusing antimeridian boxes. Listed
in the PR body; consumers migrate (owner).

## Open Questions

1. **Owner:** in memory (D1, recommended) or carry `SPATIAL_INDEX`? Recommended: memory; nothing can fail or
   drift, half the code, reversible with no wire change; the cost is a start that grows with the store.
2. **Owner:** does `unusable_locations` plus `damaged_entities` plus `truncated` close #111 item 4? Recommended: yes.
3. Limit ceiling 1,000 (recommended) or none, as at the pin?
