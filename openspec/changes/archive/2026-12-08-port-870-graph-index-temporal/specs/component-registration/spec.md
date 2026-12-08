# Delta: component-registration

## MODIFIED Requirements

### Requirement: Follower components refuse a top-level key in another letter case

graph-lexical, graph-index, graph-embedding, graph-index-spatial and graph-index-temporal SHALL refuse, at construction
and at port declaration, a configuration key that matches one of their ordinary fields only in letter case, within the
boundary `DecodeConfig` checks, with an invalid-class error naming both spellings.

#### Scenario: A component refuses a key in another letter case

- **WHEN** graph-index is constructed, or its ports declared, from `{"Workers": 2}`
- **THEN** both fail with an invalid-class error naming `Workers` and `workers`
- **AND** the tests that verify this are `TestConfigRefusesKeyInAnotherCase` in graph-lexical, graph-index,
  graph-embedding, graph-index-spatial and graph-index-temporal
