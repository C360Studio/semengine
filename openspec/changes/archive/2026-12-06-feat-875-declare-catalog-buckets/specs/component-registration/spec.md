# Delta: component-registration

## ADDED Requirements

### Requirement: A component declares the catalog buckets it writes

A component that writes a bucket of the framework KV catalog (`graph/kvcatalog`) SHALL report each one as a
`kv-write` output from its `DeclarePorts`, and so from its `OutputPorts`, whatever its configuration says.
Every catalog bucket a component alone writes SHALL be declared; `GRAPH_STATUS` and `RULE_STATE` SHALL NOT be,
because several components write each by design. No other bucket is exempt.

#### Scenario: Each owner's buckets

- **WHEN** each owner's `DeclarePorts` is called with its default configuration
- **THEN** graph-ingest declares `ENTITY_STATES` and `GRAPH_INGEST_APPLIED_SEQ`; graph-index `OUTGOING_INDEX`,
  `INCOMING_INDEX`, `ALIAS_INDEX`, `PREDICATE_INDEX`, `NAME_INDEX` and `GRAPH_INDEX_RECORDS`; graph-clustering
  `COMMUNITY_INDEX`; graph-embedding `EMBEDDING_INDEX` and `EMBEDDING_DEDUP`; each as a `kv-write` output, and no
  other output
- **AND** the test that verifies this is `TestDeclarePortsOwnedBuckets` in each owner's package

#### Scenario: Outputs come from code

- **WHEN** graph-index's `DeclarePorts` is called with a configuration whose `ports` holds only its input
- **THEN** it returns the same six `kv-write` outputs
- **AND** the test that verifies this is `TestDeclarePortsOwnedBuckets` in `processor/graph-index`

#### Scenario: Two writers of one bucket

- **WHEN** two graph-clustering instances are analyzed as one composition
- **THEN** the analysis holds an error-severity finding naming `COMMUNITY_INDEX`, which refuses boot
- **AND** the test that verifies this is `TestOwnedBucketWriters` in `composition`

### Requirement: A configuration lists no catalog bucket a component writes

graph-ingest, graph-index, graph-clustering and graph-embedding SHALL refuse, with an error of the invalid class, a
configuration that lists `ports.outputs`, naming the remedy: remove `ports.outputs`, since the component declares its
buckets itself.

#### Scenario: A configuration that lists outputs

- **WHEN** a graph-ingest configuration lists a `kv-write` output on `ENTITY_STATES`
- **THEN** construction and `DeclarePorts` fail with an invalid-class error saying to remove `ports.outputs`
- **AND** the test that verifies this is `TestConfigRefusesOutputs` in `processor/graph-ingest`
