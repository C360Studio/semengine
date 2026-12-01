# Delta: rule-state

## ADDED Requirements

### Requirement: The record keeps the pending deadline

A rule's `MatchState` SHALL hold `DeadlineDue`, the time its pending deadline falls due, zero when none is pending.
An evaluation that records an entry of a rule with a deadline SHALL set it to the evaluation's time plus the
deadline. A while-true match and a recovery SHALL keep it. An exit SHALL clear it, and a firing that runs
`on_deadline` SHALL clear it.

#### Scenario: The due time round-trips

- **WHEN** a record with a `DeadlineDue` is saved and read back
- **THEN** the record read equals the one saved
- **AND** the test that verifies this is `TestStateTrackerRoundTrip`

#### Scenario: Recovery keeps the due time

- **WHEN** a bootstrap snapshot recovers a saved match of a rule with a deadline and a recovery list
- **THEN** the saved record keeps its `DeadlineDue`
- **AND** the test that verifies this is `TestDeadlineRecordStep`

#### Scenario: An exit clears the due time

- **WHEN** an entity with a pending deadline stops matching
- **THEN** the saved record's `DeadlineDue` is zero
- **AND** the test that verifies this is `TestDeadlineRecordStep`
