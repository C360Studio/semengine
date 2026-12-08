# graph-index-temporal Specification

## Purpose

`processor/graph-index-temporal` answers the temporal query verb, `graph.temporal.query.range`, from an index of entity
times it builds in memory by following `ENTITY_STATES` and rebuilds on every start. An entity is placed at its latest
usable `time.observation.recorded` value, else at its write time (`UpdatedAt`); one with no usable time is left out and
counted. graph-query's `temporal` verb forwards to it when `temporal_enabled` is on.

## Requirements

### Requirement: The index follows ENTITY_STATES and is rebuilt on every start

graph-index-temporal SHALL follow `ENTITY_STATES` through `graph/follower` under the readiness key
`graph-index-temporal`, equal to `graph.ResponderGraphIndexTemporal`, apply each delivered value to an index held in
memory in delivery order, and ignore a delivery at or below the revision it holds for that key. It SHALL write no
bucket. After a start it SHALL hold exactly the live entities that have a time, each at its current time, whatever was
written, moved or deleted before.

#### Scenario: A moved entity

- **WHEN** an entity is written with one time and then with a time three hours later
- **THEN** a range around the first time does not answer it and a range around the second does
- **AND** the test that verifies this is `TestMovedEntityLeavesOldTime`

#### Scenario: A deleted entity

- **WHEN** an entity is deleted, its tombstone's revision is applied, and an older write of the key is delivered
  after it
- **THEN** no query answers it: the deleted key keeps the delete's revision
- **AND** the test that verifies this is `TestDeleteRemovesEntity`

#### Scenario: A restart rebuilds the index

- **WHEN** entities are written, one moved and one deleted, and the component is stopped and started again
- **THEN** the same queries give the same answers as before the restart
- **AND** the test that verifies this is `TestRestartRebuildsSameAnswers`

### Requirement: An observation gives an entity its time, or an unusable time

An entity holding one or more `time.observation.recorded` (`vocabulary.TimeObservationRecorded`) values SHALL have the
latest of its usable values as its time, and an unusable time when none is usable: left out of every answer and
counted in each reply's `unusable_times`. A usable value SHALL be a string `time.Time` decodes from JSON (RFC 3339) or
a finite number of Unix seconds, its fraction kept, either inside years 0 to 9999 in UTC; the index keeps it in UTC.

#### Scenario: Each observation

- **WHEN** entities hold an observation with an offset and a fraction, one of Unix seconds with a fraction, one that is
  NaN, infinite, 1e19, in year 10000, `true`, `null` or a date with no time, two usable observations, or one usable
  and one not
- **THEN** the first two are indexed at their time, the pair at the later one, the last at its usable one, and every
  other has an unusable time
- **AND** the tests that verify this are `TestTimeRules` and `FuzzObservationTime`

### Requirement: Without an observation an entity has its write time

An entity holding no `time.observation.recorded` value SHALL have its `UpdatedAt` as its time. One whose `UpdatedAt`
is zero too SHALL have an unusable time, counted in `unusable_times`.

#### Scenario: Write time and none

- **WHEN** one entity without an observation has an `UpdatedAt` and another has none
- **THEN** the first is indexed at its `UpdatedAt` and the second is in no answer and counted in `unusable_times`
- **AND** the test that verifies this is `TestTimeRules`

### Requirement: A range request is checked before the index is asked

`graph.temporal.query.range` SHALL decode a `graph.TemporalRangeRequest` with `graph.DecodeQueryRequest` and check it
before anything else, refusing class invalid `invalid_request`, whatever the index's state: an unknown key, a
`start_time` or `end_time` that is absent, `null` or otherwise the zero time (naming the key), a `start_time` after
`end_time`, and a `limit` other than 0 to 1,000.

#### Scenario: Each refusal

- **WHEN** requests come with no `start_time`, `end_time` `null`, a start one second after the end, `limit` -1 or
  1,001, or an unknown key
- **THEN** each is refused invalid `invalid_request`, and before the initial build is applied too, not
  `index_not_ready`
- **AND** the tests that verify this are `TestRangeRequestRefusals`, `FuzzRangeRequest` and `TestChecksBeforePosition`

### Requirement: The range verb answers only once the index has caught up

After its checks, the range verb SHALL take the follower's query position, which refuses transient `index_not_ready`
before the initial build or while the feed is lost, and then `revision_not_reached` for a `min_revision` above the
indexed revision; only then SHALL it read the index. Each reply SHALL be a `graph.QueryResponse` whose `producer` is
`graph-index-temporal`.

#### Scenario: During the replay, after it, and a caller waiting for its write

- **WHEN** a request arrives before the build and after it, and with `min_revision` R then R+1 at indexed revision R
- **THEN** the first is refused `index_not_ready`, the second answered with producer `graph-index-temporal`, the third
  answered and the fourth refused `revision_not_reached` with detail R
- **AND** the tests that verify this are `TestQueryWithheldUntilBuilt`, `TestMinRevisionBoundary` and
  `TestReplyProducerIsResponder`

### Requirement: A range matches by time, both ends included

The range verb SHALL match an entity whose time t satisfies `start_time` <= t <= `end_time`, to the nanosecond.
Any grouping or prefilter the index uses SHALL never change that answer.

#### Scenario: Times at the bounds

- **WHEN** entities have times at, and one nanosecond either side of, each bound and each hour edge
- **THEN** the verb answers exactly those the rule above accepts
- **AND** the test that verifies this is `TestRangeMatchesOracle`

### Requirement: A reply is ordered and limited

A `limit` of 0 SHALL mean 100, and 1 to 1,000 SHALL be used as given. `results` SHALL be the `limit` matches with the
earliest times, ties by smallest entity ID, in that order, each with its entity ID and its indexed `time`. `truncated`
SHALL be true exactly when more entities matched.

#### Scenario: A limit cut

- **WHEN** eight entities match, two of them at one time, and `limit` is 2
- **THEN** every run answers the same two earliest, ties by ID, each with its time, with `truncated` true, and `limit`
  8 answers all eight with `truncated` false
- **AND** the test that verifies this is `TestReplyOrderLimitTruncated`

### Requirement: A reply counts the entities it left out

`unusable_times` SHALL be the number of entities with an unusable time, whatever the request, including those with no
time at all. The envelope's
`damaged_entities` SHALL count the damaged entities the follower has recorded.

#### Scenario: Unusable times and damaged entities

- **WHEN** one entity holds an observation of `"yesterday"` and another is stored with bytes that do not decode
- **THEN** a reply that answers neither has `unusable_times` 1 and `damaged_entities` 1, and each count returns to 0
  once a valid value is written
- **AND** the tests that verify this are `TestUnusableTimesCounted` and `TestDamagedEntityLeftOutAndCounted`

### Requirement: Configuration is strict and declares no output

graph-index-temporal SHALL accept only `ports`, `startup_attempts` and `startup_interval_ms`, refusing any other key
by name at construction and in `DeclarePorts`, a negative startup wait, an input `follower.CheckInputs` refuses, and
any `ports.outputs`. `DeclarePorts` and `OutputPorts` SHALL report no output.

#### Scenario: Old keys

- **WHEN** a configuration holds `time_resolution`, `workers` or `batch_size`
- **THEN** construction and `DeclarePorts` fail naming the key
- **AND** the test that verifies this is `TestConfigRefusesUnknownKey`

#### Scenario: Outputs

- **WHEN** a configuration lists a `kv-write` output on `TEMPORAL_INDEX`
- **THEN** construction fails with an invalid-class error saying to remove `ports.outputs`
- **AND** the tests that verify this are `TestConfigRefusesOutputs` and `TestDeclarePortsNoOutputs`

### Requirement: A second instance is refused at composition

graph-index-temporal's inputs SHALL include the required `nats-request` input `temporal_queries` on
`graph.temporal.query.*`, interface `graph.temporal` v1, in its default configuration and in every configuration it
accepts; one that lacks it or changes it SHALL be refused class invalid naming the port.

#### Scenario: Two instances

- **WHEN** a composition holds two graph-index-temporal instances
- **THEN** analysis reports a `request_subject_conflict` error on the second, which refuses boot, and one instance
  alone reports none
- **AND** the tests that verify this are `TestTwoTemporalInstancesRefused` in `composition` and
  `TestConfigRequiresQueriesPort`

### Requirement: A query is bounded in time

The range handler SHALL NOT answer with results once 5 s have passed since it was called, nor once its caller's
context has ended; it SHALL refuse transient `internal`, naming the bound. Its read of the index SHALL stop early when
it sees the context has ended, and it SHALL check once more after it builds the reply, its last step. A reply SHALL
claim only the revision read at its position.

#### Scenario: A query whose context has ended

- **WHEN** the handler is called, after the initial build, with a context that has already ended
- **THEN** it is refused transient `internal` (not the follower's `index_not_ready`) and sends no results
- **AND** the test that verifies this is `TestQueryRefusedPastItsDeadline`

#### Scenario: A context that ends during the query

- **WHEN** a query's context ends after the read's last early check
- **THEN** it is refused transient `internal` with no reply, by the check after the reply is built
- **AND** the test that verifies this is `TestAnswerRefusedWhenContextEndsBeforeItReturns`

### Requirement: The index's content is visible

graph-index-temporal SHALL report the entities it indexes as the gauge `indexed`, labelled `source` `observed` (by an
observation) or `write_fallback` (by `UpdatedAt`), and the entities with an unusable time as the gauge
`unusable_times`, and the entities indexed by a usable observation while holding an unusable one as the gauge
`ignored_observations`, on the injected metrics registry.

#### Scenario: After writes, an unusable time and a delete

- **WHEN** two entities have observations, one of them also holding `"yesterday"`, one has only a write time, one
  has an unusable time and the other observed entity is deleted
- **THEN** `indexed` reads 1 for `observed` and 1 for `write_fallback`, `unusable_times` reads 1 and
  `ignored_observations` reads 1
- **AND** the test that verifies this is `TestIndexGauges`

### Requirement: graph-query reaches the temporal index

With graph-query's `temporal_enabled` true, a request on `graph.query.temporal` SHALL be answered by
graph-index-temporal's range verb.

#### Scenario: The composed stack

- **WHEN** the smoke stack composes graph-index-temporal and graph-query with `temporal_enabled` true and an entity is
  written
- **THEN** a range around its write time on `graph.query.temporal` answers it
- **AND** the test that verifies this is the smoke stack's temporal case in `internal/smoke`
