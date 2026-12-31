# graph-transport-boundary delta

## ADDED Requirements

### Requirement: A transient refusal with no code means that nothing was done

graph-ingest SHALL send a transient refusal with no code only for a request that arrives before its `Start` has
completed. Every other transient refusal of a mutation SHALL carry a code. `graph.ExactEntityReader` and the internal
mutation client SHALL return that refusal as an error that matches `errs.ErrNotStarted` and is still transient, and
SHALL return no other reply as one that matches it.

#### Scenario: A request before Start completes

- **WHEN** a read or a mutation is answered with class transient and no code
- **THEN** the caller's error matches `errs.ErrNotStarted` and `errs.IsTransient` reports true
- **AND** the tests that verify this are `TestExactEntityReaderNamesANotStartedRefusal` and
  `TestClientNamesANotStartedRefusal`

#### Scenario: Another transient refusal

- **WHEN** a read or a mutation is answered with class transient and code `internal`
- **THEN** the caller's error does not match `errs.ErrNotStarted`

#### Scenario: An append whose context has ended

- **WHEN** graph-ingest handles an append whose context has ended before its first write
- **THEN** the refusal carries code `internal`
- **AND** the test that verifies this is `TestAppendRefusalAlwaysCarriesACode`
