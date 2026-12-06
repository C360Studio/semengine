# rule-state Specification

## Purpose
`processor/rule` keeps one stored record per rule and entity in the `RULE_STATE` bucket: whether the rule last
matched, its last transition and when, and how many times it has entered matching. `StateTracker` reads and writes
these records over a `natsclient.KVStore`, checking every key before the bucket is touched.

## Requirements

### Requirement: A rule's stored state is kept per rule and entity

`NewStateTracker` SHALL build a `StateTracker` over a `natsclient.KVStore` for one rule pack. `StateTracker` SHALL
store one `MatchState` per rule ID and entity key, its firing state included, under the key
`<pack ID>.<rule ID>.<entity key>`, so two packs never share a record. A save followed by `Get` for the same pair SHALL
return an equal record. `Get` for a pair with no record SHALL return an error matching `ErrStateNotFound`.

#### Scenario: A record round-trips

- **WHEN** a record with `IsMatching`, `Iteration`, `SourceRevision`, `FieldValues` and a firing state holding
  `FiredAt`, `MatchCount`, `ActionIterations` and a reported cap key is saved and read back
- **THEN** the record read equals the one saved
- **AND** the test that verifies this is `TestStateTrackerRoundTrip`

#### Scenario: No record yet

- **WHEN** `Get` is called for a rule and entity never saved
- **THEN** the error matches `ErrStateNotFound`

#### Scenario: Two packs, one rule ID

- **WHEN** packs `a` and `b` each save a record for rule `steer` and entity E
- **THEN** each reads back its own record
- **AND** the test that verifies this is `TestStateTracker`

### Requirement: Keys are checked before the bucket

`StateTracker` SHALL refuse a pack ID or a rule ID that is not one literal KV key token, and a key that is not a
literal KV key, before any bucket call, with an error classified invalid. It SHALL refuse a nil context.

#### Scenario: A wildcard in the entity key

- **WHEN** `Get` or a save is called with an entity key holding `*` or `>`, or a rule ID holding a dot
- **THEN** it returns an error classified invalid, and no record is written

#### Scenario: A pack ID that is not one token

- **WHEN** a tracker built with a pack ID of `*`, `>`, `a.b` or the empty string is asked to read, save or delete
- **THEN** it returns an error classified invalid, and nothing is written or deleted
- **AND** the test that verifies this is `TestStateTracker`

### Requirement: An entity's records are deleted together

`DeleteAllForEntity` SHALL refuse an entity ID that is not a literal KV key, classified invalid, before listing any
key. It SHALL delete every record of its own pack whose entity key is the given entity ID and no other record, SHALL
return nil on a bucket with no matching record, and SHALL return an error naming each record it failed to delete.

#### Scenario: Other entities are kept

- **WHEN** records exist for rules `r1` and `r2` on entity A and for `r1` on entity B, and `DeleteAllForEntity(A)` is
  called
- **THEN** both of A's records are gone and B's remains

#### Scenario: Another pack's records are kept

- **WHEN** packs `a` and `b` hold records for entity A and pack `a` calls `DeleteAllForEntity(A)`
- **THEN** pack `b`'s record remains

#### Scenario: A wildcard entity ID

- **WHEN** `DeleteAllForEntity` is called with `>` or with an ID holding `*`
- **THEN** it returns an error classified invalid, and every record remains

#### Scenario: An empty bucket

- **WHEN** `DeleteAllForEntity` is called on a bucket with no records
- **THEN** it returns nil

### Requirement: The rule-state bucket is the rule engine's own

`RULE_STATE` SHALL have a row in `graph/kvcatalog` naming the rule processor as owner, with no lifecycle retention,
owner-only writes and history 1, and `kvcatalog.CheckGenericWrite` SHALL refuse it.

#### Scenario: A rule writes the state bucket

- **WHEN** an `update_kv` action names `RULE_STATE`
- **THEN** `Load` refuses it, naming the bucket's owner

### Requirement: A save does not overwrite a record changed since it was read

A save SHALL be written only at the revision the evaluation read (a create when it read none). A save that finds the
record changed SHALL write nothing and return an error that matches `errs.ErrRevisionMismatch`, is classified invalid
and for which `natsclient.IsKVConflictError` holds, never classified transient, leaving the record the other writer
saved.

#### Scenario: Another writer saved first

- **WHEN** an evaluation reads a record, another writer saves it, and the evaluation then saves
- **THEN** the evaluation returns that error, it is not transient, and the stored record is the other writer's
- **AND** the test that verifies this is `TestStateTrackerRefusesChangedRecord`

### Requirement: A cron rule keeps one record

A cron rule SHALL keep one `MatchState` at `<pack ID>.<rule ID>.schedule`, holding its firing state and the time its
last tick was handled (`LastChecked`), with no field the other rule types lack. No other bucket SHALL hold a cron
rule's fired time, and the timer SHALL persist nothing else.

#### Scenario: The record round-trips

- **WHEN** a cron rule's record with `FiredAt`, `MatchCount` and `LastChecked` is saved under its schedule key and read
  back
- **THEN** the record read equals the one saved
- **AND** the test that verifies this is `TestStateTrackerRoundTrip`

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
