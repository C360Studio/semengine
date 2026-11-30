# rule-state Specification

## MODIFIED Requirements

### Requirement: A rule's stored state is kept per rule and entity

`NewStateTracker` SHALL build a `StateTracker` over a `natsclient.KVStore`. `StateTracker` SHALL store one `MatchState`
per rule ID and entity key, its firing state included, under the key `<rule ID>.<entity key>`. `Set` followed by `Get`
for the same pair SHALL return an equal record. `Get` for a pair with no record SHALL return an error matching
`ErrStateNotFound`.

#### Scenario: A record round-trips

- **WHEN** a record with `IsMatching`, `Iteration`, `SourceRevision`, `FieldValues` and a firing state holding
  `FiredAt`, `MatchCount`, `ActionIterations` and a reported cap key is saved and read back
- **THEN** the record read equals the one saved
- **AND** the test that verifies this is `TestStateTrackerRoundTrip`

#### Scenario: No record yet

- **WHEN** `Get` is called for a rule and entity never saved
- **THEN** the error matches `ErrStateNotFound`
