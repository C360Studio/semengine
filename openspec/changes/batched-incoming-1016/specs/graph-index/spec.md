# Delta: graph-index

## ADDED Requirements

### Requirement: Incoming answers several entities from one listing

`incoming` SHALL take exactly one of `entity_id` and `entity_ids`, and SHALL refuse both, neither, an empty list, more
than `graph.MaxIncomingEntities` (256) IDs, or an ID that is not an entity ID with `invalid_request`, before any read.
A repeated ID SHALL count once. It SHALL read all the entities' rows in one listing. Each row SHALL carry
`to_entity_id`, the entity it points at, and rows SHALL be sorted by `to_entity_id`, then `from_entity_id`, then
`predicate`, each once.

#### Scenario: A list answers what single requests answer

- **WHEN** a real index holds rows for several targets, and one request names them all, one twice, with an entity
  nothing points at
- **THEN** its rows equal the rows of one request per entity put together, and no other target's row is present
  (`TestIncomingListMatchesSingleRequests`)

#### Scenario: The largest request

- **WHEN** a request names 256 entities whose IDs are 256 bytes long, on a real server
- **THEN** it answers every one's rows; a request for 257 is refused `invalid_request`
  (`TestIncomingListAtItsLimit`)

#### Scenario: A request that names its entities twice over

- **WHEN** a request holds both `entity_id` and `entity_ids`, or neither, or an empty `entity_ids`
- **THEN** it is refused `invalid_request` and nothing is listed (`TestIncomingRefusesBadEntityList`)
