# Delta: graph-entity-writes

## MODIFIED Requirements

### Requirement: The stream lane refuses reserved sources

The stream lane SHALL refuse a message any of whose statements, once stamped, carries a reserved source
(`graph-ingest-indexing-profile`, `graph-ingest-hierarchy`, `semengine-lifecycle`, `rule_engine`): the message SHALL
be terminated as poison with an `invalid_request`-class error naming the statement's index and the source, counted on
`predicate_contract_rejections_total` with `reason="reserved_source"`, and nothing of it SHALL be stored.

#### Scenario: A stream message names a reserved source

- **WHEN** a `Graphable` payload carries a statement whose `Source` is `graph-ingest-hierarchy`, or carries none and
  its envelope's source is `semengine-lifecycle`
- **THEN** the message is terminated as poison with an `invalid_request`-class error naming the statement's index and
  the source, the refusal is counted, and nothing of the message is stored

#### Scenario: A stream message names the rule processor's source

- **WHEN** a `Graphable` payload carries a statement whose `Source` is `rule_engine`
- **THEN** the message is terminated as poison, the refusal is counted with `reason="reserved_source"`, and nothing of
  the message is stored

### Requirement: The mutation lane accepts reserved sources

The mutation lane SHALL accept the reserved sources, since `pkg/lifecycle` and the rule processor write there under
their own.

#### Scenario: A mutation under a reserved source

- **WHEN** `pkg/lifecycle` writes a statement on the mutation lane under `semengine-lifecycle`, or the rule processor
  under `rule_engine`
- **THEN** the write is not refused for its source
