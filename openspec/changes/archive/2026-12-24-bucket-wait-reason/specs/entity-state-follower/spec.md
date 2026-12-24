# entity-state-follower

## MODIFIED Requirements

### Requirement: Open waits for ENTITY_STATES within a bound

`follower.Open` SHALL try `ENTITY_STATES` up to `StartupAttempts` times, `StartupInterval` apart (zeros mean 30 and
500 ms). Each lookup SHALL use a 5 s context. A held write may delay it past 5 s and the end of `Open`'s context.
A failed wait SHALL leave nothing open and return the context error if it ended the wait, else a transient error naming
the bucket and last lookup error. Missing inputs or negative waits SHALL fail as invalid before waiting. The status key
sets the gauges' subsystem.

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
