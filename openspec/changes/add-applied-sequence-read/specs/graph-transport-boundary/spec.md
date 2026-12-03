# Delta: graph-transport-boundary

## ADDED Requirements

### Requirement: graph-ingest answers the applied-sequence verb

The verb table SHALL declare `appliedSequence` on `graph.ingest.query.appliedSequence` with responder `graph-ingest`,
bare, its request a `graph.AppliedSequenceRequest` (entity ID, stream name, stream sequence) and its reply a
`graph.AppliedSequenceResponse`. graph-ingest SHALL serve it like its other query verbs, refusing request work until
`Start` completes.

#### Scenario: The verb is in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `appliedSequence` on `graph.ingest.query.appliedSequence`, responder `graph-ingest`, bare, with a
  `graph.AppliedSequenceResponse`
- **AND** the test that verifies this is `TestQueryVerbsDeclareEachRespondersVerbs`

#### Scenario: graph-ingest subscribes to it

- **WHEN** graph-ingest has started
- **THEN** a request on `graph.ingest.query.appliedSequence` from another
  connection is answered
- **AND** the test that verifies this is `TestGraphIngestServesExactlyTheDeclaredVerbs`

### Requirement: An applied-sequence answer is reached only in the stream's current generation

The reply's `reached` SHALL be true only when the entity's applied-sequence record for the named stream holds the
generation the server reports for that stream while the request is answered, and a sequence at or above the requested
one. Every other case, an absent record included, SHALL answer `reached` false, not a refusal. The answer SHALL be
read from the durable record, never a lane's cache.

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

#### Scenario: The stream was created again

- **WHEN** stream X is deleted and created again while graph-ingest runs, and E's record holds the old generation at a
  sequence at or above F
- **THEN** a request for E, X and F answers `reached` false
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_StreamRecreated`

### Requirement: Applied-sequence refusals

graph-ingest SHALL refuse an applied-sequence request with class invalid and code `invalid_request` when the request,
its entity ID or its stream is malformed, its sequence is zero, or it names a stream graph-ingest did not bind in this
`Start`; with class fatal and code `graph_state_reset_required` when the stored record cannot be decoded; and with
class transient and code `internal` when reading the record or the stream fails.

#### Scenario: A stream graph-ingest does not consume

- **WHEN** a request names a stream no graph-ingest input port binds
- **THEN** it is refused with class invalid and code `invalid_request`
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Refusals`

#### Scenario: A record that cannot be decoded

- **WHEN** E's stored record for X is three bytes long
- **THEN** a request for E and X is refused with class fatal and code `graph_state_reset_required`
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Refusals`
