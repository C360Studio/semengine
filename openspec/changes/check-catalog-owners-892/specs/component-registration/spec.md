# component-registration

## MODIFIED Requirements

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

#### Scenario: A new owner

- **WHEN** a catalog row names an owner whose default declaration has no `kv-write` output on the row's bucket, or an
  owner the test does not register
- **THEN** the test fails, naming the bucket and the owner, with no edit to its list of components
- **AND** the test that verifies this is `TestCatalogOwnersDeclareTheirBuckets` in `composition`

#### Scenario: A bucket no component declares

- **WHEN** each registered component's `DeclarePorts` is called with its default configuration
- **THEN** none declares `GRAPH_STATUS` or `RULE_STATE`, which several components write; `STORAGE_REPORT` or a
  configuration bucket, which framework code outside any component writes; or `COMMUNITY_SUMMARIES`, which nothing
  writes
- **AND** the test that verifies this is `TestCatalogOwnersDeclareTheirBuckets` in `composition`
