# Delta: graph-query

## RENAMED Requirements

- FROM: `### Requirement: Embedding verbs can be turned off`
- TO: `### Requirement: Derived-index verbs can be turned off`

## MODIFIED Requirements

### Requirement: Configuration is strict and read

Decoding SHALL refuse an unknown key, naming it. `query_timeout_ms` SHALL be the deadline on the wait for each
downstream reply, default 15000; like the handler's context, it does not end a wait to write to a broker that has
stopped reading (ADR-112, "Time"). Each enable key SHALL be false when left out. A configuration with no ports SHALL
take the default required `graph_queries` NATS-request port on `graph.query.*`, and any other input port shape SHALL be
refused.

#### Scenario: A key the pin ignored

- **WHEN** a configuration sets `max_traversal_depth`
- **THEN** construction fails naming that key (`TestUnknownConfigKeyIsRefused`)

#### Scenario: The timeout is read

- **WHEN** a downstream verb never replies and `query_timeout_ms` is small
- **THEN** the caller receives a transient refusal before its own request timeout (`TestQueryTimeoutIsRead`)

#### Scenario: The embedding key is read

- **WHEN** a configuration sets `embedding_enabled` to `false`, to `true`, to `null`, to `"false"`, or leaves it out
- **THEN** it reads false, true, false, is refused at construction, and false (`TestConfigEnableKeys`)

#### Scenario: The spatial and temporal keys are read

- **WHEN** a configuration sets `spatial_enabled` or `temporal_enabled` to `false`, to `true`, to `null`, to `"false"`,
  or leaves it out
- **THEN** it reads false, true, false, is refused at construction, and false (`TestConfigEnableKeys`)

### Requirement: Derived-index replies are forwarded unchanged

`semantic` and `similar` while `embedding_enabled` is true, `spatial` while `spatial_enabled` is true, and `temporal`
while `temporal_enabled` is true SHALL forward the request bytes to the verb their table row names and return the reply
bytes unchanged. graph-embedding serves the first two; no responder in this tree serves the last two yet.

#### Scenario: A field graph-query does not read rides through

- **WHEN** a caller of `semantic` sends a request holding `scope`
- **THEN** `graph.embedding.query.search` receives exactly those bytes and the caller receives exactly its reply
  (`TestForwardPassesBytesBothWays`)

#### Scenario: A responder not yet deployed

- **WHEN** a caller of one of the four asks, the verb's enable key is true, and nothing serves the verb behind it
- **THEN** the caller receives a transient `internal` refusal naming that subject (`TestNoRespondersIsTransient`,
  `TestDerivedIndexVerbsRefuseWhenNotEnabled`)

### Requirement: Derived-index verbs can be turned off

Each derived-index verb SHALL have an enable key: `embedding_enabled` for `semantic` and `similar`, `spatial_enabled` for
`spatial`, `temporal_enabled` for `temporal`. While its key is `false`, the verb
SHALL refuse every request with class `invalid` and code `not_enabled`, the message naming the verb and its key, without
sending any request. Every other verb SHALL be unchanged by the keys, except `searchGraph` and `mergedSearch`, whose
merge runs only when `embedding_enabled` is true.

#### Scenario: Not the same as a missing responder

- **WHEN** `embedding_enabled` is true and nothing serves `graph.embedding.query.search`
- **THEN** the caller is refused transient `internal` naming that subject, never `not_enabled`
  (`TestNoRespondersIsTransient`)

#### Scenario: Turned off beside a running responder

- **WHEN** graph-embedding and a responder on `graph.spatial.query.bounds` and `graph.temporal.query.range` are serving,
  and graph-query is configured with all three keys false
- **THEN** `semantic`, `similar`, `spatial` and `temporal` are refused invalid `not_enabled` naming the verb, never
  answered (`TestNotEnabledRefusesBeforeForwarding`, `TestDerivedIndexVerbsRefuseWhenNotEnabled`)

#### Scenario: Left out

- **WHEN** a configuration leaves the three keys out
- **THEN** each reads false and its verbs are refused `not_enabled`; set true, they forward (`TestConfigEnableKeys`,
  `TestDerivedIndexVerbsRefuseWhenNotEnabled`)
