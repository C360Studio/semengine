# Delta: fusion

## ADDED Requirements

### Requirement: One method reads edges

`RetrievalClient` SHALL have one method that reads edges, `Neighbors`, which takes a list of entity IDs and returns
each ID's edges under that ID. The engine SHALL make every edge read through it, so a client that wraps `Neighbors` to
drop edges drops them from the relations, paths, impact and graph walks alike. An ID with no edges MAY be absent.

#### Scenario: A wrapper filters a level read

- **WHEN** a client embeds a `RetrievalClient`, overrides only `Neighbors` to drop one predicate's edges, and an impact
  walk reads a level of several entities
- **THEN** the entities reached only through the dropped edges are not counted (`TestImpactLevelReadIsFiltered`)

### Requirement: The impact walk reads one level at a time

The impact walk SHALL ask `Neighbors` for a whole level of entities in one call. On the same graph its counts and
`truncated` SHALL be what reading the entities one at a time, in the same order, gives.

#### Scenario: One call per level

- **WHEN** a seed has 3 dependents, each with 2 more, and nothing points at those
- **THEN** the walk makes 3 incoming `Neighbors` calls, of 1, 3 and 6 IDs, and counts 9 nodes
  (`TestImpactReadsOneLevelPerCall`)

#### Scenario: The same answer as one at a time

- **WHEN** generated graphs, with cycles, shared dependents and more than 200 affected entities among them, are walked
- **THEN** the counts and `truncated` equal those of a reference walk that reads one entity at a time
  (`TestImpactMatchesSingleReads`)

### Requirement: A failed level read is read again in halves

When a level read of more than one entity fails, the walk SHALL read each half, down to one entity, whose failure is
then a skipped read. It SHALL NOT do so when the context ended, which fails the call, or for `index_not_ready`, which
skips the level once.

#### Scenario: One entity cannot be answered

- **WHEN** any read that includes one entity of a level of 8 is refused `response_too_large`
- **THEN** the other 7 entities' dependents are counted, `impact.truncated` is true, and one skipped read is counted
  (`TestImpactLevelSplitsAroundFailure`)

#### Scenario: The index is not ready

- **WHEN** a level read of 8 is refused `index_not_ready`
- **THEN** the walk makes no further call for that level and `impact.truncated` is true
  (`TestImpactLevelNotReadyNotSplit`)

### Requirement: The NATS client reads incoming edges in batches

For an incoming read `fusionnats` SHALL send `relationships` the distinct IDs as `entity_ids`, at most
`graph.MaxIncomingEntities` in a request, and SHALL return the largest `damaged_entities` any reply reported. A reply
holding an edge to an entity the request did not name SHALL be refused. For an outgoing read it SHALL send one request
for each distinct ID. Any failed request SHALL fail the call, and no IDs SHALL send no request.

#### Scenario: More IDs than one request holds

- **WHEN** `Neighbors` is asked for the incoming edges of 300 IDs, one of them repeated
- **THEN** it sends two requests that together name each distinct ID once, and returns each ID's edges under it
  (`TestNeighborsBatchesIncoming`)

#### Scenario: An edge nobody asked for

- **WHEN** a reply holds an edge to an entity outside the request
- **THEN** `Neighbors` returns an error and no edges (`TestNeighborsRefusesUnrequestedEdge`)
