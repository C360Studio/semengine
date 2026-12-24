# Delta: graph-index

## ADDED Requirements

### Requirement: Incoming reads an entity's rows without walking the index

`incoming` SHALL read an entity's `INCOMING_INDEX` rows with one direct key read, so that its cost follows the entity's
rows and not the bucket's. Where the server declines that read, as it does for an entity with more than 1,024 rows,
deleted ones counted, `incoming` SHALL answer from a listing. For unchanged rows both paths SHALL
give the same reply.

#### Scenario: A small entity and a large one

- **WHEN** a running graph-index is asked for the incoming edges of an entity with 3 rows, then of one with 1,025
- **THEN** both replies hold every edge in order, and the server created a listing consumer on `INCOMING_INDEX` for the
  second only (`TestIntegration_IncomingListsOnlyLargeEntities`)

#### Scenario: Removed edges

- **WHEN** some of an entity's incoming edges are removed through graph-ingest and the index has applied it
- **THEN** `incoming` answers the edges that remain (`TestIntegration_IncomingLeavesOutRemovedEdges`)
