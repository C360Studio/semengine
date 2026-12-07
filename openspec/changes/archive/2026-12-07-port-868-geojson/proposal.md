# Proposal: port-868-geojson

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:178733795e1d

Track: `design` (adds the `geojson` capability). Closes #868. Milestone `v0.1.0-alpha.14`, second unit
(#840 -> #868 -> #890 -> #891 -> #869 -> #111).

## Why

The spatial index port (#869) answers polygon queries, and it reads the polygon with SemStreams' GeoJSON package,
`graph/geo/geojson`, which is not in this repository. The package is a leaf at the pin (1,631 lines with tests,
no SemStreams imports), so it comes over on its own, ahead of the index.

## What changes

- `graph/geo/geojson` lands at the pin's path with its tests: the RFC 7946 geometry types, the decoder that picks the
  type from the `type` field, longitude wrapping and latitude clamping, the bounding box, and point-in-polygon.
- Pieces nothing calls are dropped (design D2). What stays is what the spatial port calls plus what semconnect, a named
  consumer, calls in its own code: features, feature collections, 3D positions and the `Lon`/`Lat` accessors.
- Two defects found while reading are fixed (D3, D4): a request nesting geometry collections thousands deep made the
  decoder take seconds (measured: 3.47 s elapsed for a 180,036-byte request), and an empty collection was written
  without the member RFC 7946 requires.
- Comments that tell port history are rewritten as plain reasons.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **What "only the surface the spatial port will call" means.** Recommended: keep what the spatial port calls *and*
  what semconnect calls in production code, as the repository's rule on named consumer callers requires; issue #868's
  wording would otherwise drop features and feature collections, which semconnect's sensor gateway uses (D2).
- **Keep all seven geometry kinds** (recommended). The decoder returns whichever kind the request names, so the
  spatial port can say "expected Polygon, got LineString" instead of "unknown type" (D2).
- **Features stop counting as geometries** (recommended). Today a feature can be put inside a geometry collection,
  which writes GeoJSON no reader accepts; nothing does this on purpose (D2).
- **Refuse geometry collections nested more than 8 deep** (recommended), so one request cannot take seconds to
  decode. The limit is this package's; the standard only asks writers not to nest them (D3).
- **Write an empty collection as `[]`** (recommended), as the standard requires, instead of leaving the member out or
  writing `null` (D4).
- **Port neither of the pin's decision records** (ADR-044, ADR-075). Recommended: the one rule that binds this package
  (RFC 7946 only, WGS84 only, point-in-polygon as the only spatial test) is in the package comment (D5).

## Impact

One new package (about 950 production and 700 test lines), one admission-ledger row, one new capability spec, and
`docs/repository-map.md`. No other package changes; no subject, stored format or `go.mod` change. Merge order: none
with #895 (#840), which touches only `graph-query`; #869 waits for this pull request.
