# rule-actions delta

## MODIFIED Requirements

### Requirement: A graph write retries only what committed nothing

A remove, update or reconcile whose write meets a revision mismatch SHALL retry, at most five attempts in all, and then
SHALL return the last mismatch, classified: a remove or update reads the entity again; a reconcile re-sends its first
request, its templates never filled again. A request proven not taken (`rule-processor`) SHALL be sent again and SHALL
not use or reset attempts. Otherwise an add SHALL be sent once, and a write whose commit is unknown SHALL fail and
SHALL NOT be retried.

#### Scenario: A mismatch, then success

- **WHEN** a remove's first conditional replace meets a revision mismatch and its second is applied
- **THEN** the action succeeds after two reads and two replaces
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: Mismatches every time

- **WHEN** every conditional replace of a remove meets a revision mismatch
- **THEN** the action fails after exactly five replaces and `errors.Is(err, errs.ErrRevisionMismatch)` holds
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: An outage between mismatches

- **WHEN** four conditional replaces of a remove or update meet a revision mismatch, the next read finds no responder,
  graph-ingest then answers, and the next replace meets a mismatch
- **THEN** the action fails with that mismatch after exactly five replaces, though a sixth would succeed
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: Commit unknown

- **WHEN** a remove's conditional replace fails with its commit unknown and no proof that it was not taken
- **THEN** the action fails with that classification after exactly one replace
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: A reconcile meets a concurrent change

- **WHEN** a reconcile's first request fails with a revision conflict that did not commit, and its object reads a
  message field the test changes after that first request
- **THEN** the second request equals the first, request ID included, and the action succeeds after two requests
- **AND** the test that verifies this is `TestReconcileRun`
