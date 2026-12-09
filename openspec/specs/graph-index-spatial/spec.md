# graph-index-spatial Specification

## Purpose

`processor/graph-index-spatial` answers the spatial query verbs, `graph.spatial.query.bounds` (a latitude and longitude
box) and `graph.spatial.query.polygon` (a GeoJSON polygon), from an index of entity positions it builds in memory by
following `ENTITY_STATES` and rebuilds on every start. Each reply says what it left out: `truncated` for a limit cut,
the envelope's damaged-entity count, and `unusable_locations` for entities whose location cannot be used. The index is
internal to the graph family; callers outside it use the verbs.

## Requirements

### Requirement: The index follows ENTITY_STATES and is rebuilt on every start

graph-index-spatial SHALL follow `ENTITY_STATES` through `graph/follower` under the readiness key
`graph-index-spatial`, equal to `graph.ResponderGraphIndexSpatial`, apply each delivered value to an index held in
memory in delivery order, and ignore a delivery at or below the revision it holds for that key. It SHALL write no
bucket. After a start it SHALL hold exactly the live located entities at their current positions, whatever was
written, moved or deleted before.

#### Scenario: A moved entity

- **WHEN** an entity is written at (10, 10) and then at (50, 50)
- **THEN** a box around (10, 10) does not answer it and a box around (50, 50) does
- **AND** the test that verifies this is `TestMovedEntityLeavesOldPosition`

#### Scenario: A deleted entity

- **WHEN** a located entity is deleted, its tombstone's revision is applied, and an older write of the key is
  delivered after it
- **THEN** no query answers it: the deleted key keeps the delete's revision
- **AND** the test that verifies this is `TestDeleteRemovesEntity`

#### Scenario: A restart rebuilds the index

- **WHEN** entities are written, one moved and one deleted, and the component is stopped and started again
- **THEN** the same queries give the same answers as before the restart
- **AND** the test that verifies this is `TestRestartRebuildsSameAnswers`

### Requirement: An entity is located, has an unusable location, or has none

An entity SHALL be located when its triples hold exactly one `geo.location.latitude` and exactly one
`geo.location.longitude`, each a finite number, the latitude in [-90, 90] and the longitude in [-180, 180], and at
most one `geo.location.altitude`, a finite number when present. An entity holding none of the three predicates SHALL
be not located and counted nowhere. Any other entity SHALL have an unusable location: left out of every answer and
counted in each reply's `unusable_locations`.

#### Scenario: Each cause

- **WHEN** entities hold only a latitude, a latitude that is a string, a latitude of 95, a longitude that is NaN, two
  latitudes, or a valid pair with an altitude that is a string
- **THEN** each has an unusable location, and an entity with a valid pair and no altitude is located with altitude 0
- **AND** the test that verifies this is `TestLocationRules`

### Requirement: A spatial request is checked before the index is asked

`graph.spatial.query.bounds` and `graph.spatial.query.polygon` SHALL decode with `graph.DecodeQueryRequest` and check
the request before anything else, refusing a malformed one class invalid `invalid_request` whatever the index's state.

#### Scenario: A malformed request while not ready

- **WHEN** either verb gets a request with an unknown key before the initial build is applied
- **THEN** it is refused invalid `invalid_request`, not `index_not_ready`
- **AND** the test that verifies this is `TestChecksBeforePosition`

### Requirement: The spatial verbs answer only once the index has caught up

After its checks, each spatial verb SHALL take the follower's query position, which refuses transient
`index_not_ready` before the initial build or while the feed is lost, and then `revision_not_reached` for a
`min_revision` above the indexed revision; only then SHALL it read the index. Each reply SHALL be a
`graph.QueryResponse` whose `producer` is `graph-index-spatial`.

#### Scenario: During the replay, after it, and a caller waiting for its write

- **WHEN** a request arrives before the build and after it, and with `min_revision` R then R+1 at indexed revision R
- **THEN** the first is refused `index_not_ready`, the second answered with producer `graph-index-spatial`, the third
  answered and the fourth refused `revision_not_reached` with detail R
- **AND** the tests that verify this are `TestQueryWithheldUntilBuilt`, `TestMinRevisionBoundary` and
  `TestReplyProducerIsResponder`

### Requirement: A box matches by latitude and by eastward longitude

The bounds verb SHALL refuse class invalid a box with a value that is not finite, a latitude outside [-90, 90], or
`south` above `north`. Let span be `east` - `west`, plus 360 when that is negative; a box whose span is still negative
SHALL be refused class invalid. It SHALL match a located entity whose latitude is in [`south`, `north`] and either span
is 360 or more or (longitude - `west`) mod 360, taken in [0, 360), is at most span.

#### Scenario: A box across the antimeridian

- **WHEN** an entity is at longitude 179.5 and boxes come with `west` 179, `east` -179 and with `west` 179, `east` 181
- **THEN** both answer it
- **AND** the tests that verify this are `TestBoundsAcrossAntimeridian` and `TestBoundsMatchesOracle`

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

### Requirement: A reply is ordered and limited

A `limit` of 0 SHALL mean 100; 1 to 1,000 SHALL be used as given; any other value SHALL be refused class invalid.
`results` SHALL be the `limit` matches with the smallest entity IDs, in ascending order, each with its indexed
latitude, longitude and altitude. `truncated` SHALL be true exactly when more entities matched.

#### Scenario: A limit cut

- **WHEN** eight entities match and `limit` is 2
- **THEN** every run answers the same two smallest IDs with `truncated` true, and `limit` 8 answers all eight with
  `truncated` false
- **AND** the test that verifies this is `TestReplyOrderLimitTruncated`

### Requirement: A reply counts the entities it left out

`unusable_locations` SHALL be the number of entities with an unusable location, whatever the request. The envelope's
`damaged_entities` SHALL count the damaged entities the follower has recorded.

#### Scenario: Unusable locations and damaged entities

- **WHEN** one entity holds a latitude of 95 and another is stored with bytes that do not decode
- **THEN** a reply that answers neither has `unusable_locations` 1 and `damaged_entities` 1, and each count returns to
  0 once a valid value is written
- **AND** the tests that verify this are `TestUnusableLocationsCounted` and `TestDamagedEntityLeftOutAndCounted`

### Requirement: Configuration is strict and declares no output

graph-index-spatial SHALL accept only `ports`, `startup_attempts` and `startup_interval_ms`, refusing any other key
by name at construction and in `DeclarePorts`, a negative startup wait, an input `follower.CheckInputs` refuses, and
any `ports.outputs`. `DeclarePorts` and `OutputPorts` SHALL report no output.

#### Scenario: Old keys

- **WHEN** a configuration holds `workers`, `batch_size` or `geohash_precision`
- **THEN** construction and `DeclarePorts` fail naming the key
- **AND** the test that verifies this is `TestConfigRefusesUnknownKey`

#### Scenario: Outputs

- **WHEN** a configuration lists a `kv-write` output on `SPATIAL_INDEX`
- **THEN** construction fails with an invalid-class error saying to remove `ports.outputs`
- **AND** the tests that verify this are `TestConfigRefusesOutputs` and `TestDeclarePortsNoOutputs`

### Requirement: A second instance is refused at composition

graph-index-spatial's inputs SHALL include the required `nats-request` input `spatial_queries` on
`graph.spatial.query.*`, interface `graph.spatial` v1, in its default configuration and in every configuration it
accepts; one that lacks it or changes it SHALL be refused class invalid naming the port.

#### Scenario: Two instances

- **WHEN** a composition holds two graph-index-spatial instances
- **THEN** analysis reports a `request_subject_conflict` error on the second, which refuses boot, and one instance
  alone reports none
- **AND** the tests that verify this are `TestTwoSpatialInstancesRefused` in `composition` and
  `TestConfigRequiresQueriesPort`

### Requirement: A query is bounded in time

A spatial handler SHALL NOT answer with results once 5 s have passed since it was called, nor once its caller's
context has ended; it SHALL refuse transient `internal`, naming the bound, checking last after it builds the reply.
The scan SHALL stop early, checking every 4,096 located entities. The read lock, the sort and building the reply may
run past the bound. A reply SHALL claim only the revision read at its position.

#### Scenario: A query whose context has ended

- **WHEN** a handler is called, after the initial build, with a context that has already ended
- **THEN** its scan refuses it transient `internal` (not the follower's `index_not_ready`) and it sends no results
- **AND** the test that verifies this is `TestQueryRefusedPastItsDeadline`

#### Scenario: A context that ends during the query

- **WHEN** a query's context ends after the scan's last early check, while it tests the last located entity
- **THEN** either verb is refused transient `internal` with no reply, by the check after the reply is built
- **AND** the test that verifies this is `TestAnswerRefusedWhenContextEndsBeforeItReturns`

### Requirement: The index's size is visible

graph-index-spatial SHALL report the number of located entities and of entities with an unusable location as the
gauges `located` and `unusable_locations` on the injected metrics registry.

#### Scenario: After writes, an unusable location and a delete

- **WHEN** three entities are located, one has an unusable location and one located entity is deleted
- **THEN** the located gauge reads 2 and `unusable_locations` 1
- **AND** the test that verifies this is `TestIndexGauges`

### Requirement: graph-query reaches the spatial index

With graph-query's `spatial_enabled` true, a request on `graph.query.spatial` SHALL be answered by
graph-index-spatial's bounds verb.

#### Scenario: The composed stack

- **WHEN** the smoke stack composes graph-index-spatial and graph-query with `spatial_enabled` true and a located
  entity is written
- **THEN** a box around it on `graph.query.spatial` answers it
- **AND** the test that verifies this is the smoke stack's spatial case in `internal/smoke`
