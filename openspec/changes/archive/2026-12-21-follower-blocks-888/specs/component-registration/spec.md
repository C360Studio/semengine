# Delta: component-registration

## RENAMED Requirements

- FROM: `### Requirement: Follower components refuse a top-level key in another letter case`
- TO: `### Requirement: Components refuse a top-level key in another letter case`

## MODIFIED Requirements

### Requirement: Components refuse a top-level key in another letter case

graph-lexical, graph-index, graph-embedding, graph-index-spatial, graph-index-temporal, graph-clustering, graph-query,
graph-ingest, graph-gateway, the object store and the websocket output SHALL refuse, at construction and at port
declaration, a configuration key that matches one of their ordinary fields only in letter case, within the boundary
`DecodeConfig` checks, with an invalid-class error naming both spellings.

#### Scenario: A component refuses a key in another letter case

- **WHEN** graph-index is constructed, or its ports declared, from `{"Workers": 2}`
- **THEN** both fail with an invalid-class error naming `Workers` and `workers`
- **AND** the tests that verify this are `TestConfigRefusesKeyInAnotherCase` in graph-lexical, graph-index,
  graph-embedding, graph-index-spatial, graph-index-temporal, graph-clustering, graph-query, graph-ingest,
  graph-gateway, objectstore and websocket
