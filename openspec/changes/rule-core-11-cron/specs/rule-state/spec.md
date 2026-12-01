# Delta: rule-state

## ADDED Requirements

### Requirement: A cron rule keeps one record with its next tick

A cron rule SHALL keep one `MatchState` at `<pack ID>.<rule ID>.schedule`, holding its firing state, the time its last
tick was handled (`LastChecked`) and `NextTick`: the `Nats-Schedule-Next` time of its last handled tick, zero when
none is known. No other bucket SHALL hold a cron rule's fired time.

#### Scenario: The record round-trips with its next tick

- **WHEN** a cron rule's record with `FiredAt`, `MatchCount`, `LastChecked` and `NextTick` is saved and read back
- **THEN** the record read equals the one saved
- **AND** the test that verifies this is `TestStateTrackerRoundTrip`
