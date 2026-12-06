# Delta: rule-state

## ADDED Requirements

### Requirement: The record keeps the pending deadline

A rule's `MatchState` SHALL hold one optional pending deadline: the entering entity revision and the unrounded due
time. An evaluation that records an entry of a rule with a deadline SHALL set it, with the due time at the
evaluation's time plus the deadline. While-true and recovery SHALL preserve the pending pair. An exit and a completed
deadline SHALL clear it. A missing pending value, including in an older record, SHALL mean there is nothing to fire.

#### Scenario: The pending deadline round-trips

- **WHEN** a record with a pending deadline is saved and read back
- **THEN** the record read equals the one saved
- **AND** the test that verifies this is `TestStateTrackerRoundTrip`

#### Scenario: Recovery keeps the pending pair

- **WHEN** a bootstrap snapshot recovers a saved match of a rule with a deadline and a recovery list
- **THEN** the saved record keeps its pending deadline, revision and due time unchanged
- **AND** the test that verifies this is `TestDeadlineRecordStep`

#### Scenario: An exit clears the pending deadline

- **WHEN** an entity with a pending deadline stops matching
- **THEN** the saved record has no pending deadline
- **AND** the test that verifies this is `TestDeadlineRecordStep`
