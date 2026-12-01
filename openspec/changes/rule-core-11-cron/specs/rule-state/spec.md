# Delta: rule-state

## ADDED Requirements

### Requirement: A cron rule keeps one record

A cron rule SHALL keep one `MatchState` at `<pack ID>.<rule ID>.schedule`, holding its firing state and the time its
last tick was handled (`LastChecked`), with no field the other rule types lack. No other bucket SHALL hold a cron
rule's fired time, and the timer SHALL persist nothing else.

#### Scenario: The record round-trips

- **WHEN** a cron rule's record with `FiredAt`, `MatchCount` and `LastChecked` is saved under its schedule key and read
  back
- **THEN** the record read equals the one saved
- **AND** the test that verifies this is `TestStateTrackerRoundTrip`
