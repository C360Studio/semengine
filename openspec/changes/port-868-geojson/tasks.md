# Tasks: port-868-geojson

One PR. Gates per code task: `task verify` on a clean tree. Each new test is seen to fail before the code it covers.

## 1. Approval

- [ ] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 2. Port

- [ ] 2.1 Copy the pin's `graph/geo/geojson` (12 files, 1,631 lines) to `graph/geo/geojson`; add the ledger row
  `graph/geo/geojson` (`adapt`, contract from the spec, consumer purpose naming #869 and semconnect). Check:
  `task build`, `go test ./graph/geo/geojson/`.
- [ ] 2.2 Drop the dead surface and unexport `Valid` (D2), with the tests of dropped surface; replace `min2`/`max2`
  with `min`/`max`. Check: `task build`; `git grep -n 'OuterRing\|Holes()\|NormalizePosition\|Has3D' graph/geo` is
  empty.
- [ ] 2.3 D3: `TestUnmarshalGeometry_RefusesDeepNesting` first, then the limit of 8; one `task mutate:check` of the
  depth comparison, recorded as detected or survived. `TestUnmarshalGeometry_RejectsBadInput` also checks the unknown
  type is named.
- [ ] 2.4 D4: `TestMarshal_EmptyCollections` first, then the always-written arrays.
- [ ] 2.5 `TestPolygonContainsMatchesRectangle` (rapid), recording its seed and completed checks in the PR.
- [ ] 2.6 D5 and D6: the package comment states RFC 7946, WGS84 and point-in-polygon as the scope; port-history
  comments become plain reasons. Check: `git grep -n -i 'phase\|adr-0\|sister\|semstreams' graph/geo/geojson` is
  empty.

## 3. Docs

- [ ] 3.1 `docs/repository-map.md`: `graph/geo/geojson` moves from "Not yet present" to the present packages, and the
  spec list gains `geojson`. Check: `task docs:check`.

## 4. Land

- [ ] 4.1 `task verify` passes on a clean tree at the PR head; the PR body records `implemented-by:` and, after an
  approving record, `reviewed-by:`; it closes #868.
- [ ] 4.2 Sync `specs/geojson/spec.md` to `openspec/specs/geojson/spec.md`, checked against the code, and archive the
  change as the last content commit. Check: `task spec:check`.
