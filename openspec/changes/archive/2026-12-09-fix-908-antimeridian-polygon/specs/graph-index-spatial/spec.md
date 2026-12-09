# Delta: graph-index-spatial

## MODIFIED Requirements

### Requirement: A polygon matches by containment

The polygon verb SHALL refuse class invalid a request without `polygon`, a geometry other than a `Polygon` (naming
its kind), a `Polygon` with no ring, a ring that is short or not closed, a position outside longitude [-180, 180] or
latitude [-90, 90], an edge changing longitude by more than 180, and over 1,000 positions, each naming what is wrong.
It SHALL match a located entity whose position `geojson.Polygon.Contains` accepts, reading the polygon as written.

#### Scenario: Refused polygons

- **WHEN** the request holds a `LineString`, a `Polygon` with `coordinates` `[]`, a ring of three positions, a ring
  that is not closed, or 1,001 positions
- **THEN** each is refused invalid, naming `LineString`, the missing ring, the ring (fewer than four positions, or
  first and last differ) or the ceiling, and 1,000 positions are answered
- **AND** the test that verifies this is `TestPolygonRequestRefusals`

#### Scenario: A polygon across the 180th meridian

- **WHEN** a ring is written from longitude 170 to 190, from -190 to -170, or from 170 to -170 in one edge, or a
  position has latitude 91
- **THEN** it is refused invalid, naming the ring and the position or edge, and is never answered as the area outside
  it; a ring with positions on longitude 180 or -180 or latitude 90 or -90, or an edge of exactly 180, is accepted
- **AND** the tests that verify this are `TestPolygonRequestRefusals` and `FuzzSpatialRequests`

#### Scenario: Points at the boundary

- **WHEN** a point lies on, or one representable value either side of, an edge or vertex of the outer ring or a hole
- **THEN** the polygon verb matches it exactly when `Contains` accepts it; the bounding-box test that turns far-away
  entities away never changes the answer
- **AND** the test that verifies this is `TestPolygonPrefilterKeepsContainment`
