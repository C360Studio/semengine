# Spec delta: graph-query

## MODIFIED Requirements

### Requirement: Relationships are enveloped and refuse an unknown direction

`relationships` SHALL take `entity_id`, `direction` and optional `min_revision`, and SHALL read `direction` as
`outgoing` or `incoming`, and SHALL refuse any other value, or none, with `invalid_request`. A success SHALL be a
`graph.QueryResponse` from producer `graph-query`, `indexed_revision` being the index reply's and `data` a non-null
list of `graph.RelationshipEdge`, each with `predicate`, `from_entity_id` and `to_entity_id`.

#### Scenario: Row keys on the wire

- **WHEN** a real index holds one relationship and a caller asks for it in each direction
- **THEN** `data` compares equal to the literal JSON row, with exactly the keys `predicate`, `from_entity_id` and
  `to_entity_id`, in both directions (`TestRelationshipsRowKeys`)

#### Scenario: A direction the component does not read

- **WHEN** a request sends `direction` `both`, or none
- **THEN** the caller receives `invalid_request` and no index verb receives a request
  (`TestRelationshipsRefusesUnknownDirection`)

## ADDED Requirements

### Requirement: Relationships send the index only its own keys

`relationships` SHALL refuse a key other than `entity_id`, `direction` and `min_revision` with `invalid_request`,
naming it, before any index request. It SHALL send the index verb for `direction` the request's `entity_id` and
`min_revision` and no other key.

#### Scenario: A key the verb does not define

- **WHEN** a request with a valid `entity_id` and `direction` also holds `min_revison`
- **THEN** the caller receives `invalid_request` naming `min_revison` and no index verb receives a request
  (`TestRelationshipsRefusesUnknownKey`)

#### Scenario: What the index receives

- **WHEN** a request holds `entity_id`, `direction` and `min_revision` 7
- **THEN** that direction's index verb receives exactly `entity_id` and `min_revision` 7
  (`TestRelationshipsEnvelopeKeepsIndexRevision`)
