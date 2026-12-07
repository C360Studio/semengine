# Tasks: port-868-geojson

One PR. Gates per code task: `task verify` on a clean tree. Each new test is seen to fail before the code it covers.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 2. Port

- [x] 2.1 Copy the pin's `graph/geo/geojson` (12 files, 1,631 lines) to `graph/geo/geojson`; add the ledger row
  `graph/geo/geojson` (`adapt`, contract from the spec, consumer purpose naming #869 and semconnect). Check:
  `task build`, `go test ./graph/geo/geojson/`.
- [x] 2.2 Drop the dead surface and unexport `Valid` (D2), with the tests of dropped surface; replace `min2`/`max2`
  with `min`/`max`. Check: `task build`; `git grep -n 'OuterRing\|Holes()\|NormalizePosition\|Has3D' graph/geo` is
  empty.
- [x] 2.3 D3: `TestUnmarshalGeometry_RefusesDeepNesting` first, then the limit of 8; one `task mutate:check` of the
  depth comparison, recorded as detected or survived. `TestUnmarshalGeometry_RejectsBadInput` also checks the unknown
  type is named.
- [x] 2.4 D4: `TestMarshal_EmptyCollections` first, then the always-written arrays.
- [x] 2.5 `TestPolygonContainsMatchesRectangle` (rapid), recording its seed and completed checks in the PR.
- [x] 2.6 D5 and D6: the package comment states RFC 7946, WGS84 and point-in-polygon as the scope; port-history
  comments become plain reasons. Check: `git grep -n -i 'phase\|adr-0\|sister\|semstreams' graph/geo/geojson` is
  empty.

## 3. Docs

- [x] 3.1 `docs/repository-map.md`: `graph/geo/geojson` moves from "Not yet present" to the present packages, and the
  spec list gains `geojson`. Check: `task docs:check`.

## 4. Review round 1 (record at `4f25594c`, PR comment 7484614721)

- [x] 4.0a B1: `Position.UnmarshalJSON` refuses a null element, naming its index; `TestUnmarshal_RefusesNullCoordinates`
  first (direct position, altitude, point, multipoint, polygon, polygon in a collection, feature, feature collection).
- [x] 4.0b B2: `UnmarshalFeature` decodes properties with `UseNumber`; `TestFeature_PreservesPropertyNumbers` first
  (2^53+1, nested `1.50`, direct and in a collection); the carried collection test expects `json.Number`.
- [x] 4.0c B3: native fuzz targets `FuzzUnmarshalGeometry`, `FuzzUnmarshalFeature`, `FuzzUnmarshalFeatureCollection`,
  seeds for every accepted and refused class, the generic decoder as oracle; seed replay and exploration reported
  apart in `notes/review-1.md`.

## 5. Review round 2 (record at `7b74aae9`)

- [x] 5.0a The fuzz oracle checks content only inside its domain: an object repeating a member name, or a name in
  another letter case, is checked for stability only, found by a token scan that reads numbers as text; the
  reviewer's four witnesses are seeds. Evidence in `notes/review-2.md`.

## 6. Land

- [x] 6.1 `task verify` passes on a clean tree at the PR head; the PR body records `implemented-by:` and, after an
  approving record, `reviewed-by:`; it closes #868. Local `task verify` at `abf16164`: `verify: ok`; approving record
  by codex (gpt-6-astra, high) at `abf16164`.
- [x] 6.2 Sync `specs/geojson/spec.md` to `openspec/specs/geojson/spec.md`, checked against the code, and archive the
  change as the last content commit. Check: `task spec:check`.
