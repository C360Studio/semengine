# Delta: entity-state-follower

## ADDED Requirements

### Requirement: A query position checks readiness, then the revision, then counts

`(*Follower).QueryPosition` SHALL, in this order: refuse as `QueryReady` refuses; read the indexed revision; refuse a
`min_revision` above it (class transient, code `revision_not_reached`, `indexed_revision` in the detail); and count
the damaged entities the given filter keeps, all when it is nil. It SHALL return a position holding that revision and
count.

#### Scenario: A min_revision above the floor

- **WHEN** a position is asked with `min_revision` 6 at indexed revision 5
- **THEN** it is refused, class transient, code `revision_not_reached`, detail `indexed_revision` 5
- **AND** the tests that verify this are `TestQueryPositionRefuses`, graph-index's `TestMinRevisionBoundary` and
  graph-lexical's `TestSearchMinRevisionBoundary`

#### Scenario: Not ready wins over an unmet min_revision

- **WHEN** a position is asked with `min_revision` above the indexed revision while `QueryReady` refuses
- **THEN** it returns `QueryReady`'s refusal (`index_not_ready`), not `revision_not_reached`
- **AND** the tests that verify this are `TestQueryPositionRefuses` and graph-index's `TestMinRevisionBoundary`
  (`not-ready-first`)

### Requirement: A query reply claims only what it read

`Position.Reply` SHALL answer the data in the `graph.QueryResponse` envelope with the follower's status key
(`Config.Key`) as the wire's `producer` and the position's revision, and `damaged_entities` the larger of the position's
count and the same filter's count at reply. A `Position` not made by `QueryPosition` SHALL be refused with
`graph.InternalQueryError`. graph-index's verbs and graph-lexical's `search` SHALL answer through it, each with a status
key equal to its responder name.

#### Scenario: The revision is the one read before the handler's read

- **WHEN** a follower with status key K takes a position at indexed revision 5 and the floor reaches 7 before the
  reply
- **THEN** the reply's `indexed_revision` is 5 and its `producer` is K
- **AND** the tests that verify this are `TestQueryPositionOrder`, graph-index's
  `TestQueryResponseCarriesIndexedRevisionAndProducer` and graph-lexical's `TestSearchWithheldUntilBuilt`

#### Scenario: Damage counted before and after the read

- **WHEN** X is recorded damaged before the position is taken and cleared before the reply, or Y is recorded after
  the position is taken and before the reply
- **THEN** the reply's `damaged_entities` is 1 in each case
- **AND** the test that verifies this is `TestQueryPositionOrder`

#### Scenario: A filter counts only what it keeps

- **WHEN** A under a prefix and B outside it are recorded damaged, a position is taken with a filter keeping that
  prefix, A is cleared, and C outside the prefix is recorded before the reply
- **THEN** `damaged_entities` is 1: A, counted before; neither B nor C
- **AND** the test that verifies this is `TestQueryPositionOrder`

#### Scenario: A zero position

- **WHEN** `Reply` is called on a `Position` that `QueryPosition` did not return
- **THEN** it returns class transient, code `internal`, and no reply
- **AND** the test that verifies this is `TestQueryPositionRefuses`
