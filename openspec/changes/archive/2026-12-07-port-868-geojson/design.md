# Design: port-868-geojson

Issue #868. Base `16a633e1`. Pin `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`. Ledger row: `graph/geo/geojson`,
disposition `adapt`.

## Inventory

- **The package at the pin.** `graph/geo/geojson`: 7 production files (1,030 lines) and 5 test files (601 lines,
  24 tests). It imports only `encoding/json`, `fmt` and `math`. Copied into a scratch module at this repository's Go
  version (`go1.26`), it passes `go vet` and `go test -race` unchanged, at 73.4% statement coverage (probe P1).
- **Readers at the pin.** Only `processor/graph-index-spatial`: `query.go:305-330` and `:421-433` call
  `UnmarshalGeometry`, `Geometry.Type`, `Polygon` and its `Normalize` and `Contains`, `NewPosition`, `ComputeBBox` and
  `BBox.North`/`South`/`East`/`West`; `polygon_query_test.go` also builds `Polygon` literals.
- **Consumer readers** (`docs/inventory-scope.md`: semconnect, scope "geo and temporal index"; semsource, semteams,
  semboids and semmachina import nothing from it). semconnect at `dff1265`, production code:
  `gateway/cs-api/spatial.go:150-176,244-271`, `gateway/cs-api/systems.go:508-590`,
  `gateway/cs-api/systems_post.go:257-261`, `message/oms/types.go:74-124` use `Feature` (fields `Geometry`,
  `Properties`, `RawID`), `FeatureCollection`, `UnmarshalFeature`, `UnmarshalGeometry`, `Point`, `Polygon`,
  `Position` with `Lon`/`Lat`, `NewPosition`, `NewPositionAlt`, and `json.Marshal` of a `FeatureCollection` (so the
  `MarshalJSON` methods of features and points). Its tests add `UnmarshalFeatureCollection` and `TypePoint`.
- **Already here?** `git grep -i geojson` finds only `docs/repository-map.md:14` ("not yet present"). No geometry
  type, bounding box or containment test exists in this repository.
- **Open issues naming the package:** #868 only (closed by this pull request). #869 depends on it.
- **Overlapping open pull requests:** #895 (#840) changes only `openspec/changes/fix-840-graph-query-not-enabled/`
  so far and later `processor/graph-query`; no shared file. No merge order between them.
- **Governing decision records at the pin:** ADR-044 (status "Proposed", partially superseded) names this package and
  its scope; ADR-075 (`docs/adr/075-framework-package-admission-and-composition.md:75`, `:115`) keeps "GeoJSON/spatial
  primitives" framework-owned. Neither is ported (D5).
- **Guidance at the pin:** no README or skill. `docs/concepts/30-spatial-temporal-queries.md` and
  `docs/operations/21-adr044-framework-primitives-reference.md` describe it from the spatial index's side; the spatial
  concept guide comes with #869, which ports what it describes.

## Pin probes

Run in a scratch module holding the pin's seven files (`/tmp/probe868`, local only; the test file is reproduced in
`notes/probes.md`).

- **P1.** `go vet` clean; `go test -race` passes; coverage 73.4%.
- **P2. Nested collections cost.** `UnmarshalGeometry` on a GeometryCollection nested *n* deep around one point: elapsed
  time n=100 (4,536 bytes) 2.5 ms; n=1,000 (45,036 bytes) 263 ms; n=4,000 (180,036 bytes) 3.47 s; n=9,000 refused by
  `encoding/json`'s nesting limit in 0.6 ms (output in `notes/probes.md`; CPU time was not measured). Each level parses
  everything beneath it again (`json.go:76-84`, `:151-166`), so cost grows with the square of the depth.
- **P3. Empty collections.** `json.Marshal(GeometryCollection{})` writes `{"type":"GeometryCollection"}` (no
  `geometries`, `json.go:49-50` `omitempty`); `json.Marshal(FeatureCollection{})` writes `"features":null`. An empty
  `Polygon` writes `"coordinates":null` or `[]` and decodes back.
- **P4.** A three-vertex unclosed ring is treated as closed; `ComputeBBox(Polygon{})` has length 0.

## Decisions

**D1. Destination `graph/geo/geojson`**, the pin's path: #869 and semconnect import it there, and it keeps the
`graph` family's layout. The package imports nothing from this repository.

**D2. Surface: what the spatial port or a named consumer calls.** Kept: `Geometry`, the seven geometry kinds and their
`Type`, `Normalize` and `MarshalJSON`, the nine `Type*` names, `UnmarshalGeometry`, `Position` with `NewPosition`,
`NewPositionAlt`, `Lon`, `Lat`, `Normalize`, `UnmarshalJSON`, `BBox` with `West`/`South`/`East`/`North`,
`ComputeBBox`, `Polygon.Contains`, `Feature`, `FeatureCollection`, their `MarshalJSON`, `UnmarshalFeature`,
`UnmarshalFeatureCollection`. The five kinds no reader names (`MultiPoint`, `LineString`, `MultiLineString`,
`MultiPolygon`, `GeometryCollection`) are what `UnmarshalGeometry` returns for a valid request, and the spatial port
names the kind it got in its refusal; dropping them would turn a valid RFC 7946 geometry into "unknown type".
Dropped, no reader at the pin, in the spatial port or in any consumer: `Position.Alt` and `Has3D`
(`position.go:54-65`), `NormalizePosition` (`:133-135`), `BBox.Has3D` (`bbox.go:54-56`), `Polygon.OuterRing` and
`Holes` (`geometry.go:135-149`), and `Type`/`Normalize` on `Feature` and `FeatureCollection` (`feature.go:28-44`,
`:126-136`) with `walkPositions`' two feature cases (`bbox.go:138-147`). With those two methods gone a feature no
longer satisfies `Geometry`, so it can no longer be put in a `GeometryCollection`, which wrote a collection no
GeoJSON reader accepts. `Position.Valid` (`position.go:71-80`) becomes unexported: only `Contains` calls it.
Not recommended: the issue's literal "only what the spatial port calls", which would drop `Feature`,
`FeatureCollection`, `Point`, `NewPositionAlt`, `Lon` and `Lat` that semconnect calls in production.

**D3. Collections nest at most 8 deep.** `UnmarshalGeometry` refuses a `GeometryCollection` whose nesting exceeds 8
levels, naming the limit. The limit is this package's, not the RFC's: RFC 7946 §3.1.8 asks writers not to nest
them but does not forbid it. With the limit, each byte of
a request is parsed at most about 2 × 8 times (P2). Trigger: once #869 lands, any NATS client of the polygon verb
(and semconnect's HTTP polygon parameter, `spatial.go:244`) can send the request. Not recommended: decoding the tree in
one pass (a recursive raw struct), which keeps unlimited depth but changes how a non-collection with a stray
`geometries` member decodes, for a nesting nobody uses.

**D4. Empty collections are written as the standard requires.** A `GeometryCollection` always writes `geometries`
and a `FeatureCollection` always writes `features` as a JSON array, `[]` when empty (RFC 7946 §3.1.8, §3.3). The pin's
comment (`json.go:43-45`) promises the RFC shape (P3).

**D5. Neither ADR is ported.** ADR-044 was never accepted and its framework split is superseded by ADR-075; ADR-075
is SemStreams' admission rule, which epic #8's admission replaces here. The one binding scope rule, RFC 7946 only,
WGS84 only, point-in-polygon as the only spatial test, moves into the package comment. Dropped with them: ADR-044's
plan to extend the index to polygon-shaped entities (no caller; the spatial index indexes points).

**D6. Comments give reasons, not history.** `doc.go`'s phase and ADR links, `contains.go:69-71` and
`contains_test.go:105` ("Phase 5 SensorML parser, sister-repo CS-API server") become plain reasons.

## Shape sweep

| # | Finding (pin) | Disposition |
| --- | --- | --- |
| 1 | Quadratic decode of nested collections (P2) | Required: D3; silent cost on a request path, named trigger |
| 2 | Empty collections miss a required member (P3) | Required: D4; contradicts the code's own comment |
| 3 | Feature satisfies `Geometry` | Required with D2 (dead surface) |
| 4 | Port-history comments | Required: D6 (repository rule) |
| 5 | Rings are not checked (closed, 4+ positions); `Contains` treats any ring as closed (P4) | Optional, retained: documented at `contains.go:44-48`; semconnect checks rings itself (`spatial.go:261`). #869's design decides whether the polygon verb refuses a malformed ring; a shared check would belong in this package then |
| 6 | Antimeridian: `Normalize` wraps each vertex, `Contains` and `ComputeBBox` are planar | Optional, retained: documented at `contains.go:17-20`; callers split at ±180 |
| 7 | `min2`/`max2` duplicate Go's `min`/`max` | Optional; replaced, two lines |
| 8 | Errors are plain `fmt.Errorf`, not classified | Optional, retained: callers classify (`errs.WrapInvalid` in the spatial port) |
| 9 | `UnmarshalFeature` parses its input twice | Optional, retained: one level, linear |

No `GenericJSON` is built from known fields, so no `adapt` item for #9's rule.

## Tests

The 24 carried tests stay, minus those of dropped surface (`TestPolygon_OuterRing_Holes`,
`TestComputeBBox_FeatureCollection`, the `Alt`/`Has3D` parts of `TestPosition_*`). Added, each failing first:
`TestUnmarshalGeometry_RefusesDeepNesting` (8 levels decode, 9 are refused naming the limit; a mutation of the
comparison is run through `task mutate:check`), `TestMarshal_EmptyCollections` (`geometries: []`, `features: []` from
nil and from empty slices, each decoding back to a collection with no members that marshals to the same JSON), and one
generated check, `TestPolygonContainsMatchesRectangle` (rapid): for a random axis-aligned rectangle, with or without a
smaller rectangular hole, `Contains` agrees with the coordinate comparison, boundaries included as the spec states.
Generated checks are used because containment is a stated law over interacting inputs (ring, hole, point, boundary); the
seed and completed checks are recorded.

## Adoption

None: the package is new and the spatial port (#869) is its only planned caller here.
