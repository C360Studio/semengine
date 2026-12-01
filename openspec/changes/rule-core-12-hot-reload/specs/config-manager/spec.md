# Delta: config-manager

## MODIFIED Requirements

### Requirement: A registered key family is delivered to its owner

`NewConfigManager` SHALL accept `WithKeyFamily(family)` and SHALL refuse a nil family or a prefix the Manager owns.
Start SHALL open the family's watch `<prefix>.*` and then read the family's last stream sequence before publishing its
handles, and SHALL fail when it cannot do either.

#### Scenario: Nil family or a prefix the Manager owns

- **WHEN** `NewConfigManager` is given `WithKeyFamily` with a nil family, or with a prefix the Manager owns
- **THEN** it refuses; `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys` verifies the prefix the Manager owns

### Requirement: A key family handler receives its snapshot and then its changes

After Start the handler SHALL receive, marked initial, every entry until the family's initial set is complete: the
watch's end-of-snapshot marker has come and an entry at or past the last sequence read at Start has been delivered, or
the marker has come and the family had no message. It SHALL then receive one entry with the operation `KeyFamilySynced`
and no name, also for an empty family, then each put and delete with its member name, value and operation, until Stop
returns.

#### Scenario: Snapshot then changes

- **WHEN** a bucket holds `rules.a`, the Manager starts with a `rules` family, then `rules.b` is put and `rules.a`
  deleted
- **THEN** the handler receives `a` marked initial, then the sync, then `b` as a put and `a` as a delete, and nothing
  outside `rules.*`
- **AND** the tests that verify this are `TestKeyFamilyDeliversSnapshotThenChanges`,
  `TestBoundKeyFamilyRefusesBeforeAnyStoreAccess` and `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys`

#### Scenario: Sync under concurrent writes

- **WHEN** the watch opens while one member is overwritten in a loop and another is deleted and put again, many times
- **THEN** every set the handler holds at the sync has every member that existed throughout, and no member's value is
  older than one delivered before it
- **AND** the test that verifies this is `TestKeyFamilySyncsUnderConcurrentWrites`

#### Scenario: An empty family syncs

- **WHEN** the Manager starts with a `rules` family that has no message
- **THEN** the handler's first entry is the sync
- **AND** the test that verifies this is `TestKeyFamilySyncsEmptyFamily`
