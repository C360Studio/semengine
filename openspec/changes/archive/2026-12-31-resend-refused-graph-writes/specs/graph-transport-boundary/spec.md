# graph-transport-boundary delta

## ADDED Requirements

### Requirement: A transient refusal with no code means that nothing was done

graph-ingest SHALL send a transient refusal with no code only for a request that arrives before its `Start` has
completed. The one wrapper every mutation passes SHALL give code `internal` to any other transient error that has none.
`graph.ExactEntityReader` and the internal mutation client SHALL return the refusal with no code as an error that
matches `errs.ErrNotStarted` and is still transient, and no other reply as one that matches it.

#### Scenario: A request before Start completes

- **WHEN** a read or a mutation is answered with class transient and no code
- **THEN** the caller's error matches `errs.ErrNotStarted` and `errs.IsTransient` reports true
- **AND** the tests that verify this are `TestExactEntityReaderNamesANotStartedRefusal` and
  `TestClientNamesANotStartedRefusal`

#### Scenario: Another transient refusal

- **WHEN** a read or a mutation is answered with class transient and code `internal`
- **THEN** the caller's error does not match `errs.ErrNotStarted`

#### Scenario: A mutation handler that forgets its code

- **WHEN** a mutation's handler returns a transient error with no code, such as the bare error of an ended context
- **THEN** the refusal is transient with code `internal`, and is counted and logged once under that code
- **AND** the test that verifies this is `TestTransientMutationRefusalAlwaysCarriesACode`

### Requirement: A not-started refusal keeps the typed client's commit state

For a write that graph-ingest refuses because its `Start` has not completed, `projection.ClassifyMutationError` SHALL
still report commit-unknown and class fatal, and its error SHALL match `errs.ErrNotStarted`.

#### Scenario: A typed write before Start completes

- **WHEN** a typed client's write is answered with class transient and no code
- **THEN** its `MutationError` has `Commit` `CommitUnknown` and class fatal, and matches `errs.ErrNotStarted`
- **AND** the test that verifies this is `TestNotStartedWriteStaysCommitUnknown`
