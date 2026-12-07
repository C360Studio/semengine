# Delta: geojson

## ADDED Requirements

### Requirement: UnmarshalGeometry decodes RFC 7946 geometries by their type

`geojson.UnmarshalGeometry` SHALL decode a JSON object into the geometry kind its `type` member names (`Point`,
`MultiPoint`, `LineString`, `MultiLineString`, `Polygon`, `MultiPolygon`, `GeometryCollection`), returned as that
kind's value type. It SHALL return an error for malformed JSON, a missing or unknown `type` (`Feature` and
`FeatureCollection` included), a missing `coordinates` member, and a position with fewer than two numbers.

#### Scenario: An unknown type is refused

- **WHEN** `UnmarshalGeometry` decodes `{"type":"Hyperbola","coordinates":[0,0]}`
- **THEN** it returns an error naming `Hyperbola`
- **AND** the test that verifies this is `TestUnmarshalGeometry_RejectsBadInput`

### Requirement: Geometry collections nest at most eight deep

`geojson.UnmarshalGeometry` SHALL decode a `GeometryCollection` nested up to eight levels and SHALL refuse one nested
deeper with an error naming the limit, so a request's decoding cost stays proportional to its size.

#### Scenario: Nine levels are refused

- **WHEN** `UnmarshalGeometry` decodes a point inside nine nested `GeometryCollection` objects
- **THEN** it returns an error naming the limit of 8
- **AND** the same point inside eight nested collections decodes
- **AND** the test that verifies this is `TestUnmarshalGeometry_RefusesDeepNesting`

### Requirement: Geometries and features are written in RFC 7946 shape

Marshalling a geometry SHALL write its `type` and its `coordinates`, or for a `GeometryCollection` its `geometries` as
a JSON array; a `FeatureCollection` SHALL write `features` as a JSON array. Both arrays SHALL be written as `[]` when
empty. What is written SHALL decode back, through `UnmarshalGeometry`, `UnmarshalFeature` or
`UnmarshalFeatureCollection`, to an equal value.

#### Scenario: Empty collections

- **WHEN** an empty `GeometryCollection` and an empty `FeatureCollection` are marshalled
- **THEN** they carry `"geometries":[]` and `"features":[]`
- **AND** each decodes back without error
- **AND** the test that verifies this is `TestMarshal_EmptyCollections`

### Requirement: Polygon.Contains tests a point against the outer ring and its holes

`Polygon.Contains` SHALL report whether a point lies inside the polygon's first ring and outside each later ring,
treating each ring as closed, a point on the outer ring's boundary as inside, and a point on a hole's boundary as
outside. It SHALL return false for a polygon with no rings and for a point with fewer than two coordinates, a NaN
coordinate, a longitude outside [-180, 180] or a latitude outside [-90, 90]. Coordinates are planar degrees; no
normalization is applied.

#### Scenario: A rectangle with a hole

- **WHEN** a random axis-aligned rectangle, with or without a smaller rectangular hole, is tested against random
  points, boundary points included
- **THEN** `Contains` agrees with comparing the point's coordinates against both rectangles
- **AND** the test that verifies this is `TestPolygonContainsMatchesRectangle`

### Requirement: ComputeBBox and Normalize

`geojson.ComputeBBox` SHALL return `[west, south, east, north]` over every position of a geometry, nested ones
included, and an empty box when it has none. `Position.Normalize` SHALL wrap a longitude into [-180, 180] and clamp a
latitude into [-90, 90], and a geometry's `Normalize` SHALL return a copy with every position normalized.

#### Scenario: Longitude past the antimeridian

- **WHEN** a position with longitude 181 is normalized
- **THEN** its longitude is -179
- **AND** the test that verifies this is `TestPosition_Normalize_LongitudeWrap`
