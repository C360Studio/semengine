# Inventory: port-869-graph-index-spatial

base: 211a3d58 (origin/main; the claim branch adds only an empty claim commit, c3b048e9). Pin:
`8b99efe9c66a4faa4fa509f9f62cc6bad8392128`. Probes: `notes/probes.md`.

Status: written by the architect in the same run as the design, at the caller's request. It has had no independent
inventory review yet (architect contract, Required workflow step 3); the design review re-derives it.

## 1. The package at the pin

| File | Lines | Kind |
| --- | --- | --- |
| `component.go` | 992 | production |
| `query.go` | 450 | production |
| `doc.go` | 84 | production |
| 10 `_test.go` files | 2,659 | tests (2 tagged `integration`) |
| `README.md`, `INTEGRATION_TEST_REQUIREMENTS.md`, `TEST_DELIVERABLES.md` | 726 | not Go |

4,185 Go lines in all (1,526 production, 2,659 tests). Imports: `component`, `graph`, `graph/geo/geojson`,
`internal/lifecyclecleanup`, `message`, `natsclient`, `pkg/errs`, `pkg/resource`, `nats.go/jetstream`
(`component.go:4-24`, `query.go:4-15`).

## 2. What it does at the pin

- Watches `ENTITY_STATES` itself (`component.go:690-764`), latches a reset on a value that does not decode
  (`:766-788`), and gates queries until the replay ends (`:865-878`).
- Reads `geo.location.latitude`, `.longitude`, `.altitude` as `float64` only, spelled as literals
  (`component.go:880-899`); bare `latitude` is ignored (`predicate_contract_test.go:18-32`).
- Writes `SPATIAL_INDEX`: key `geo_<precision>_<latBin>_<lonBin>` (`component.go:962-992`), value a JSON map of every
  entity in the cell, read then `Update`d at the read revision or `Create`d, once, no retry (`component.go:901-954`).
- `graph.spatial.query.bounds` (`query.go:71-108`) and `graph.spatial.query.polygon` (`query.go:287-347`): bare
  `[]SpatialResult` replies, plain `json.Unmarshal` of the request, default limit 100 and no maximum, a fixed 10 s
  handler timeout (`query.go:76`, `:291`), up to 10,000 cell `Get`s at concurrency 10, or every key when the box is
  larger (`query.go:88-101`, `:225-262`).

## 3. Shape sweep (pin `path:line`, with disposition in design D7)

1. Second spelling: geo predicate literals `component.go:884` — `case "geo.location.latitude":` (and `:888`, `:892`)
   beside `vocabulary.GeoLocationLatitude` (`vocabulary/predicates.go:32`, here); the bin rule twice,
   `component.go:972-986` and `query.go:208-223` — `func geohashMultiplier(precision int) float64 {`; the cell fetch
   twice, `query.go:120-203` and `:355-413` — `func (c *Component) collectSpatialResultsByPolygon(`.
2. Copied shell: `component.go:166-208` — `type Component struct {` (lifecycle flags, `Health`, `DataFlow`, `Start`,
   `Stop`, the watch loop, `:337-764`), the pattern ADR-108 replaces (#109).
3. One-implementation layer: `component.go:161-163` — `type entityStatesWatcher interface {`; test hook
   `component.go:207` — `subscribeForRequests func(...)`, read at `query.go:22-25` (a back door: tests swap the
   transport).
4. Exported, no reader: `query.go:54` — `type SpatialResult struct {` (no reader in this repository; replaced by
   `graph.SpatialHit`, `graph/query_search_types.go:72`); config fields read by no behaviour: `component.go:36` —
   `Workers int` (read only in a log line, `:581`), `component.go:37` — `BatchSize int` (never read);
   `component.go:35` — `GeohashPrecision int`: 1-3 and 9-12 accepted and binned as 7 (P7). Advertised and absent:
   `doc.go:22-24` ("configurable precision", "batch processing"), `doc.go:47-57` (precision table 1-12),
   `component.go:956-960` (delete is a no-op, P3), the concept guide's bare `latitude` (pin
   `docs/concepts/30-spatial-temporal-queries.md:43-46`).
5. Classification by error text: none (`grep -n 'strings\.\|err.Error()' component.go query.go` is empty).

Defects found: P2 (moved entity stays in its old cell), P3 (delete no-op), P4 (failed write silent, #111), P5 (limit cut
unmarked and order-dependent, #111), P6 (antimeridian box empty), P8 (corrupt cell drops its neighbours), P9 (unknown
keys and any limit accepted). No `GenericJSON` is built (`grep -n GenericJSON` empty), so no `adapt` item for #9.

## 4. What exists here (base 211a3d58)

- Verb table: `graph/query_verbs.go:38` — `const ResponderGraphIndexSpatial = "graph-index-spatial"`; `:106-107` —
  `{Name: "bounds", Subject: "graph.spatial.query.bounds", Responder: ResponderGraphIndexSpatial,` enveloped,
  `SpatialData`. No `polygon` row (`grep -n polygon graph/query_verbs.go` empty).
- Types: `graph/query_search_types.go:72` — `type SpatialHit struct {` (`entity_id`, `lat`, `lon`, `alt`); `:80` —
  `type SpatialData struct {` (`results`, `truncated`; no count of left-out entities); `:114` —
  `type SpatialBoundsRequest struct {` with `MinRevisionField`; its doc (`:108-113`) requires accepting `east` above
  180 and `west` below -180.
- Bucket: `graph/constants.go:24` — `BucketSpatialIndex      = "SPATIAL_INDEX"`; `graph/kvcatalog/kvcatalog.go:181`
  — `derived(graph.BucketSpatialIndex, "graph-index-spatial", ...)`; `kvcatalog_test.go:191`. No production reader:
  `git grep -n 'BucketSpatialIndex\|SPATIAL_INDEX' -- '*.go'` finds only those three and a literal in
  `natsclient/kv_retention_test.go:154` (an example name).
- graph-query: `processor/graph-query/query.go:36` — `"spatial":   {graph.ResponderGraphIndexSpatial, "bounds"},`;
  `:162-163` (`spatial_enabled`); `config.go:34-37`. Spec `openspec/specs/graph-query/spec.md:581-597`.
- GeoJSON: `graph/geo/geojson` (#868, PR #896); spec `openspec/specs/geojson/spec.md`.
- Follower pieces: `graph/follower/query.go:32` (`QueryPosition`), `:53` (`Position.Reply`, producer = `Config.Key`);
  `graph/follower/serve.go` (`ServeQueries`); `graph/follower/inputs.go` (`InputPort`, `CheckInputs`);
  `graph/follower/follower.go:86` (`Key`), `:103` (`Failed`), `:108` (`Withhold`); `damaged.go:27`
  (`ReportDamaged`).
- Readiness keys: `graph/readiness/watcher.go:47-65`; no spatial key (`grep -n -i spatial graph/readiness/*.go` empty).
- Vocabulary: `vocabulary/predicates.go:31-36` (`GeoLocationLatitude`, `GeoLocationLongitude`, `GeoLocationAltitude`).
- Composition: the second-responder check reads declared `nats-request` inputs only
  (`composition/analyze.go:245-310`), an error finding by default (`composition/findings.go:78-91`); graph-query
  declares its verbs that way (`processor/graph-query/config.go:43-54`).
- Models: `processor/graph-lexical` (in-memory index, no output; `config.go:42-69`, `component.go:184-228`,
  `query.go:26-76`); `processor/graph-index` (buckets, failed set and repair loop; `component.go:81-86`,
  `index.go:335-420`).
- Stale text naming the responder as absent: `graph/query_verbs.go:36-37`, `graph/query_search_types.go:7-8`,
  `graph/README.md:65-67`, `processor/graph-query/doc.go:37`, `docs/repository-map.md:13`, `:74`, `:92`,
  `.agents/skills/query-pattern/SKILL.md:37-38`.

## 5. Every spelling of "an entity left out of a reply"

- `damaged_entities` in the envelope, from the follower's damage record (`graph/follower/query.go:52-63`).
- graph-index: a failed write withholds the whole index (`processor/graph-index/component.go:81-86`: "While it is above
  zero the index withholds readiness"), repaired every 30 s (`index.go:41-43`, `:379-420`).
- graph-lexical: `Withhold` returns 0 (`processor/graph-lexical/component.go:195`), and the reply counts unread bodies
  in `BodiesNotIndexed` (`query.go:74`).
- graph-embedding: `UnreadableRecords`, `FailedRecords` in the reply (`graph/query_search_types.go:55-60`).
- `Truncated` on `SpatialData`, `TemporalData` (`graph/query_search_types.go:79-95`).

## 6. Open issues naming the package

`gh issue list --state open --search "graph-index-spatial"` and `--search "spatial"`, each hit read. Kept: issues #869
(this port), #111 (item 4), #141 (`component.go:944`), #109 (spatial half), #196 (`component.go:187`), #195 (spatial's
3 test clients), #892 (names spatial as a coming bucket owner), #870 (temporal, same shape). Names the word, not the
package: #110, #486, #36, #844, #894, #9. Not found by those searches, named by the design read: #885 (two
graph-lexical instances pass composition, since a component that declares no bucket and no request input is invisible
to the second-responder check, `composition/analyze.go:245-310`); it names the model this port copies. Dispositions:
design § Issues.

## 7. Overlapping pull requests

`gh pr list --state open`: only #901 (this claim, no files yet). No overlap.

## 8. Decision records

Pin ADRs naming the package or its bucket: ADR-044 (`044-ogc-connected-systems-framework-split.md:44`, `:120`,
`:167`), ADR-060 (`060-unified-rpc-error-contract.md:268`, the spatial seam left out of the error contract), ADR-068
(`068-graph-retention-deletion-lifecycle.md:197`, `:207-214`: live buckets carry no TTL; spatial's delete is a no-op),
ADR-073 (`:144`, spatial keyed by geohash cannot clean on a bare delete), ADR-077 (`:44`), ADR-081 (`:44`, stays on a
raw watch), ADR-084 (`084-readiness-licenses-health-not-absence.md:116`, here `docs/adr/084-...:146`: spatial's
readiness means its responder is up), ADR-075 (`075-framework-package-admission-and-composition.md:75`: GeoJSON and
spatial primitives are framework-owned), and `060-pr-d-breaking-change-summary.md:142` (the spatial seam out of the
error contract's scope, as ADR-060). Searches: `grep -l -i -e graph-index-spatial -e SPATIAL_INDEX -e geohash -e
'spatial index'` and `git grep -l -i spatial 8b99efe9 -- docs/adr`, each hit read. Here: ADR-108 Decision 6
(`docs/adr/108-processor-shell.md:147-150`: names, ports, buckets and subjects unchanged; `workers` removed) and owner
question 2 (`:207-210`, ruled: spatial publishes its own key); ADR-110 Decision 7 and Q1
(`docs/adr/110-write-seam.md:158-165`, `:181-184`, ruled: spatial's read-modify-write uses `UpdateWithRetryRead`);
ADR-109 (readiness after boot).

## 9. Consumer seam (semconnect at `dff1265`)

- Calls both verbs: `gateway/cs-api/spatial.go:22-23`; declares both as `Required` request ports
  (`gateway/cs-api/component.go:270-271`).
- Decodes a bare top-level array (`spatial.go:316-327`): the enveloped `SpatialData` reply here already breaks it.
- Refuses antimeridian boxes itself (`spatial.go:213-220`) and checks polygon rings itself (`spatial.go:261`).
- Sends limits up to its `max_list_limit`, 1,000 by default (`gateway/cs-api/config.go:163-164`).
- Composes the component with `ports.outputs` on `SPATIAL_INDEX`, `geohash_precision`, `workers`, `batch_size` in two
  files (`deploy/semstreams.json:67-80`, `conformance/compose.semstreams.config.json:67-80`); registers it with
  `graphspatial.Register` (`cmd/cs-graph-backend/main.go:126`); never reads `SPATIAL_INDEX` (`git grep -n
  SPATIAL_INDEX -- '*.go'` empty).
- Reads the location predicates through `vocabulary.GeoLocation*` (`gateway/cs-api/projection_contracts.go:84-98`)
  and writes one value of each (`gateway/cs-api/spatial_projection_test.go:86-89`).
