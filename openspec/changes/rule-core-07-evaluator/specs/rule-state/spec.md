# rule-state Specification

## MODIFIED Requirements

### Requirement: A rule's stored state is kept per rule and entity

`NewStateTracker` SHALL build a `StateTracker` over a `natsclient.KVStore`. `StateTracker` SHALL store one `MatchState`
per rule ID and entity key, under the key `<rule ID>.<entity key>`. Besides the match fields, the record SHALL hold
when the rule last fired for the key (`FiredAt`), how many matching evaluations it has counted (`MatchCount`), how
many times each action ran by its firing-cap key (`ActionIterations`), and which capped actions have been reported.
`Set` followed by `Get` for the same pair SHALL return an equal record. `Get` for a pair with no record SHALL return an
error matching `ErrStateNotFound`.

#### Scenario: A record round-trips

- **WHEN** a record with `IsMatching`, `Iteration`, `SourceRevision`, `FieldValues`, `FiredAt`, `MatchCount` and
  `ActionIterations` set is saved and read back
- **THEN** the record read equals the one saved

#### Scenario: No record yet

- **WHEN** `Get` is called for a rule and entity never saved
- **THEN** the error matches `ErrStateNotFound`
