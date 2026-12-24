# entity-state-follower

## MODIFIED Requirements

### Requirement: Open waits for ENTITY_STATES within a bound

`follower.Open` SHALL look for `ENTITY_STATES` at most `StartupAttempts` times, `StartupInterval` apart, then return a
transient error naming the bucket and the last lookup's error, or the context's error when the context ended the wait,
holding nothing. Each lookup's context SHALL end after 5 s. A lookup behind a write the server is not reading is held
as every other call is, and may outlast those 5 s and `Open`'s context. A zero `StartupAttempts` SHALL mean 30 attempts
and a zero `StartupInterval` 500 ms. It SHALL refuse a missing input or a negative wait, class invalid, before any
wait. The gauges' subsystem SHALL be derived from the status key.

#### Scenario: A missing input

- **WHEN** `Open` is given a nil context, a nil client, an empty status key, a nil `Deliver` or a nil `Failed`
- **THEN** it returns an invalid-class error at once and waits for nothing
- **AND** the test that verifies this is `TestOpenRefusesMissingInputs`

#### Scenario: The bucket never appears

- **WHEN** `Open` is called and `ENTITY_STATES` does not exist
- **THEN** `Open` returns a transient error naming `ENTITY_STATES` after the bounded wait, and no watcher exists
- **AND** the test that verifies this is `TestFollowerOpenRefusesAbsentBucket`

#### Scenario: The client is not connected

- **WHEN** `Open` is called with a client that is not connected and every lookup fails
- **THEN** `Open` returns a transient error that matches `natsclient.ErrNotConnected`

#### Scenario: The server does not answer a lookup

- **WHEN** a lookup that no held write delays gets no answer for 5 s, as when the server denies it, and attempts remain
- **THEN** that lookup ends and `Open` makes the next one, also when `Open`'s context has a later deadline

#### Scenario: The context ends during the wait

- **WHEN** `Open`'s context is cancelled, or its deadline expires, while `ENTITY_STATES` does not exist
- **THEN** `Open` returns no follower and an error matching the context's error with `errors.Is`, `context.Canceled`
  for cancellation and `context.DeadlineExceeded` for the expired deadline, for which `errs.IsTransient` holds and
  which does not report the bucket as unavailable
- **AND** the test that verifies this is `TestFollowerOpenReturnsTheContextsEnd`

#### Scenario: A zero wait takes the default

- **WHEN** `Open` is given a zero `StartupAttempts` and a zero `StartupInterval`
- **THEN** it waits for the bucket at most 30 times, 500 milliseconds apart
- **AND** the test that verifies this is `TestStartupWaitDefaults`

#### Scenario: A negative wait

- **WHEN** `Open` is given a negative `StartupAttempts` or `StartupInterval`
- **THEN** it returns an invalid-class error at once and waits for nothing
- **AND** the test that verifies this is `TestOpenRefusesMissingInputs`
