# geojson Specification

## Purpose

`graph/geo/geojson` holds the RFC 7946 GeoJSON types: the seven geometry kinds, features and feature collections, a
decoder that picks the kind from the `type` member, WGS84 normalization, a 2D bounding box and point-in-polygon. It
is WGS84 and JSON only, and point-in-polygon is its one spatial test. This capability states what the decoders accept
and refuse, how values are written, and what containment, bounding boxes and normalization answer.

## Requirements

### Requirement: UnmarshalGeometry decodes RFC 7946 geometries by their type

`geojson.UnmarshalGeometry` SHALL decode a JSON object into the geometry kind its `type` member names (`Point`,
`MultiPoint`, `LineString`, `MultiLineString`, `Polygon`, `MultiPolygon`, `GeometryCollection`), returned as that
kind's value type. It SHALL return an error for malformed JSON, a missing or unknown `type` (`Feature` and
`FeatureCollection` included), and a position with fewer than two numbers. For geometry kinds other than
GeometryCollection, a missing coordinates member is an error.

#### Scenario: An unknown type is refused

- **WHEN** `UnmarshalGeometry` decodes `{"type":"Hyperbola","coordinates":[0,0]}`
- **THEN** it returns an error naming `Hyperbola`
- **AND** the test that verifies this is `TestUnmarshalGeometry_RejectsBadInput`

### Requirement: A null coordinate is refused

Decoding a position SHALL return an error for a null element, which would otherwise read as zero, a real coordinate.
This holds wherever a position is decoded: directly, in any geometry kind, inside a collection, and in a feature or a
feature collection.

#### Scenario: A null coordinate is refused

- **WHEN** a position, a geometry, a geometry in a collection, a feature or a feature collection holds a null where a
  coordinate belongs (`[null,2]`, `[1,2,null]`)
- **THEN** decoding returns an error saying the element is null
- **AND** the test that verifies this is `TestUnmarshal_RefusesNullCoordinates`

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
empty. Values whose geometry data meet the decoder's accepted shape and eight-level nesting limit round-trip with
equivalent JSON content; nil and empty collection slices both represent an empty collection. Exact Go representation
equality is not promised.

#### Scenario: Empty collections

- **WHEN** a `GeometryCollection` and a `FeatureCollection` are marshalled, each once with a nil slice and once with an
  empty one
- **THEN** all four carry `"geometries":[]` or `"features":[]`
- **AND** each decodes back, through `UnmarshalGeometry` or `UnmarshalFeatureCollection`, to a collection with no
  members, which marshals to the same JSON
- **AND** the test that verifies this is `TestMarshal_EmptyCollections`

### Requirement: Feature property numbers keep their JSON text

`UnmarshalFeature` and `UnmarshalFeatureCollection` SHALL decode property numbers, nested ones included, as
`json.Number`, so each keeps its JSON text and marshals back unchanged.

#### Scenario: Property numbers keep their text

- **WHEN** a feature, alone or in a collection, whose properties hold `9007199254740993` and, nested, `1.50` is
  decoded and marshalled again
- **THEN** its properties are written with the same number text
- **AND** the test that verifies this is `TestFeature_PreservesPropertyNumbers`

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
