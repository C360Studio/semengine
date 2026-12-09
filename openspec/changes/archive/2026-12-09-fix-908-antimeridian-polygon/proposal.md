# Proposal: fix-908-antimeridian-polygon

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:6b228c1a1a72

Track: `quick`. One existing Requirement of one capability (`graph-index-spatial`, "A polygon matches by
containment") changes; none is added. Closes #908. Milestone `v0.1.0-alpha.16`, after #909 and #910, which touch
none of these files.

## Why

A polygon request over the 180th meridian is answered with the wrong area and no refusal. `polygonMatch` normalizes
the polygon, wrapping a longitude above 180, then reads it on a plane (`processor/graph-index-spatial/query.go:239-250`
at `8a01b534`). A ring from 170 to 190 becomes 170 to -170, whose box covers every longitude but the strip asked for:
`[175 0]` does not match, `[0 0]` does (#908). The same ring written in range, 170 to -170, gives the same answer, and
a latitude past 90 is clamped just as silently. The README's advice to split such a polygon does not say the split
means two requests, since this verb refuses a MultiPolygon.

## What changes

- `polygonMatch` refuses, class invalid `invalid_request`, a position with a longitude outside [-180, 180] or a
  latitude outside [-90, 90], and an edge whose two positions differ in longitude by more than 180, naming the ring and
  position. It no longer calls `Normalize`; an accepted polygon is already in range, so its answers do not change.
- The spec Requirement drops "after `Normalize`" and gains a scenario for the meridian; the README says an area across
  the meridian takes one request for each side.
- Tests: refusal rows for the issue's ring, both its forms, a latitude past 90 and a hole; accepted rows on the
  meridian and poles and an edge of exactly 180; the fuzz oracle checks the two new rules on every accepted request.

What a caller sees change: these polygons are refused, naming what to fix, instead of answered as the rest of the
world. No subject, reply shape, stored field or configuration changes. `geojson.Normalize` itself is unchanged.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Refuse an edge longer than 180 degrees of longitude.** Recommended: refuse it. Read on a plane, a ring written in
  range from 170 to -170 is the 340-degree band through Greenwich, which RFC 7946 allows but which is almost always a
  Pacific area drawn by a tool that wraps longitudes; refusing it fails closed. A caller who means the wide band adds a
  vertex so no edge passes 180. Other option: refuse only out-of-range positions, the issue's smallest fix, which
  leaves the in-range form answered as the rest of the world with no refusal.
- **Refuse rather than split.** Recommended: refuse; the caller sends one request per side. Other option: split the
  ring at the meridian and answer both halves, which needs ring clipping this package does not have.

## Impact

`processor/graph-index-spatial/query.go` (one function), `request_test.go`, `polygon_prop_test.go`, `fuzz_test.go`,
`README.md`, and the `graph-index-spatial` spec. No exported symbol or `go.mod` change. No open pull request touches
these files.
