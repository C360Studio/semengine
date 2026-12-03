# Delta: graph-transport-boundary

## MODIFIED Requirements

### Requirement: Reserved request subjects have one declaration

Each reserved request subject SHALL be declared once: graph-ingest's (`graph.ingest.query.*`), graph-index's
(`graph.index.query.*`), graph-query's (`graph.query.*`, only the verbs it serves), the derived-index verbs
graph-query forwards to and graph-lexical's (`graph.lexical.query.*`) in the `graph` verb table, and the mutation
family (`graph.mutation.>`) in `internal/graphmutation`. A verb a consumer serves under `graph.query.*` that the table
does not declare SHALL not be reserved.

#### Scenario: graph-ingest's verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `entity`, `batch`, `prefix`, `prefixIDs` and `appliedSequence` on `graph.ingest.query.*`, each
  with responder `graph-ingest`, bare, `prefixIDs` with a `graph.PrefixIDsResponse` and `appliedSequence` with a
  `graph.AppliedSequenceResponse` (`TestQueryVerbsDeclareEachRespondersVerbs`)

#### Scenario: graph-index's verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `outgoing`, `incoming`, `alias`, `predicate`, `predicateList`, `predicateStats`,
  `predicateCompound` and `byName` on `graph.index.query.*`, each with responder `graph-index`

#### Scenario: graph-query's verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `entity`, `batch`, `prefix`, `prefixIDs`, `entityByAlias`, `relationships`, `byName`,
  `predicate`, `pathSearch`, `hierarchyStats`, `summary`, `semantic`, `similar`, `spatial`, `temporal`,
  `localSearch`, `globalSearch`, `searchGraph` and `mergedSearch` on `graph.query.*`, each with responder
  `graph-query`, `prefixIDs` bare with a `graph.PrefixIDsResponse`, `predicate` enveloped with a `graph.PredicateData`,
  `localSearch` enveloped with a `graph.LocalSearchData`, `globalSearch` and `searchGraph` with a
  `graph.GlobalSearchData`, and `mergedSearch` enveloped with a `graph.MergedSearchData`

#### Scenario: The forwarded derived-index verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `search` and `similar` on `graph.embedding.query.*` with responder `graph-embedding`, `bounds` on
  `graph.spatial.query.*` with responder `graph-index-spatial`, and `range` on `graph.temporal.query.*` with responder
  `graph-index-temporal` (`TestQueryVerbsDeclareEachRespondersVerbs`)

#### Scenario: graph-lexical's verb is in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `search` on `graph.lexical.query.*` with responder `graph-lexical`, enveloped with a
  `graph.LexicalSearchData` (`TestQueryVerbsDeclareEachRespondersVerbs`)

### Requirement: Query refusals carry a code

Once `Start` has completed, every refusal graph-ingest's query handlers return on `graph.ingest.query.entity`,
`graph.ingest.query.batch`, `graph.ingest.query.prefix`, `graph.ingest.query.prefixIDs` and
`graph.ingest.query.appliedSequence` SHALL carry a classified code. A request that arrives before `Start` completes
is answered as "graph-ingest refuses request work until Start completes" says, with no code. Giving a refusal a code
SHALL NOT change its class.

#### Scenario: A failed key listing

- **WHEN** listing keys for a prefix query or a prefix ID listing fails
- **THEN** graph-ingest refuses it with class transient and code `internal`

## ADDED Requirements

### Requirement: Reached holds only in the stream's current generation

The reply's `reached` SHALL be true only when the entity's applied-sequence record for the named stream holds the
generation the server reports for that stream while the request is answered, and a sequence at or above the requested
one. Every other case, an absent record included, SHALL answer `reached` false, not a refusal. The answer SHALL speak
only for the entity's inputs on that stream, and SHALL be read from the durable record, never a lane's cache.

#### Scenario: The fence input was applied

- **WHEN** inputs of entity E are published to stream X, the last at sequence F, and F has been applied
- **THEN** a request for E, X and F answers `reached` true, and a request for E, X and F+1 answers false
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Reached`

#### Scenario: Nothing recorded

- **WHEN** no input of entity E was applied from stream X, or E's record for X has been removed
- **THEN** a request for E and X answers `reached` false
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Reached`

#### Scenario: A late input leaves the answer

- **WHEN** an input of E below F is delivered after F was applied
- **THEN** a request for E, X and F still answers `reached` true
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Reached`

#### Scenario: The stream was created again

- **WHEN** stream X is deleted and created again while graph-ingest runs, and E's record holds the old generation at a
  sequence at or above F
- **THEN** a request for E, X and F answers `reached` false, and keeps answering false until graph-ingest restarts and
  applies an input of E from the new stream
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_StreamRecreated`

### Requirement: Applied-sequence refusals

graph-ingest SHALL refuse an applied-sequence request with class invalid and code `invalid_request` when the request,
its entity ID or its stream is malformed, its sequence is zero, or it names a stream graph-ingest did not bind in this
`Start`; and with class transient and code `internal` when reading the record or the stream fails, or the stored
record cannot be decoded, the detail then naming the record's key.

#### Scenario: A stream graph-ingest does not consume

- **WHEN** a request names a stream no graph-ingest input port binds
- **THEN** it is refused with class invalid and code `invalid_request`
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Refusals`

#### Scenario: A record that cannot be decoded

- **WHEN** E's stored record for X is three bytes long
- **THEN** a request for E and X is refused with class transient and code `internal`, naming the key
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Refusals`
