# Delta: config-manager

## MODIFIED Requirements

### Requirement: A registered key family is delivered to its owner

`NewConfigManager` SHALL accept `WithKeyFamily(family)` and SHALL refuse a nil family or a prefix the Manager owns.
Start SHALL read the family's last stream sequence, then open the family's watch `<prefix>.*` before publishing its
handles, and SHALL fail when it cannot do either.

#### Scenario: Nil family or a prefix the Manager owns

- **WHEN** `NewConfigManager` is given `WithKeyFamily` with a nil family, or with a prefix the Manager owns
- **THEN** it refuses; `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys` verifies the prefix the Manager owns

### Requirement: A key family handler receives its snapshot and then its changes

The handler SHALL receive the watch’s named puts and deletes in delivery order, with entries before its initial marker
marked initial. A successful `WaitInitial(ctx)` SHALL establish that applying the initial entries yields the complete
family state at the verified sequence. The same watch SHALL continue delivering live changes until it ends or the
Manager stops.

#### Scenario: Snapshot then changes

- **WHEN** a bucket holds `rules.a`, the Manager starts with a `rules` family, then `rules.b` is put and `rules.a`
  deleted
- **THEN** the handler receives `a` marked initial, then `b` as a put and `a` as a delete, and nothing outside
  `rules.*`
- **AND** the tests that verify this are `TestKeyFamilyDeliversSnapshotThenChanges`,
  `TestBoundKeyFamilyRefusesBeforeAnyStoreAccess` and `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys`

## ADDED Requirements

### Requirement: A key family's owner can wait for a complete initial set

`KeyFamily.WaitInitial(ctx)` SHALL return nil only once the handler has received every entry up to the watch's
end-of-snapshot marker and the family's last stream sequence, read again then, equals the one read before the watch
opened. It SHALL return an error naming both sequences when they differ, and an error when the watch ends or the Manager
stops before the marker. The caller's context SHALL bound the wait. An empty family SHALL complete.

#### Scenario: The backlogged witness

- **WHEN** a family holds 768 members of 64 KiB, an invalid member `x` and `tail`, and `other` and six overwrites of `x`
  are written after the watch opens and before its entries are read
- **THEN** `WaitInitial` fails and reports the two different family sequences, whether or not the handler received `x`.
- **AND** the test that verifies this is `TestKeyFamilyWaitInitialBacklogWitness`

#### Scenario: A stable populated family

- **WHEN** a family holding members and deleted members starts with no concurrent write
- **THEN** `WaitInitial` returns nil, and the handler's desired map equals an independent record of acknowledged writes,
  deletes included
- **AND** the test that verifies this is `TestKeyFamilyWaitInitialStableFamily`

#### Scenario: An empty family

- **WHEN** the Manager starts with a family that has no message
- **THEN** `WaitInitial` returns nil
- **AND** the test that verifies this is `TestKeyFamilyWaitInitialEmpty`

#### Scenario: A watch lost before completion

- **WHEN** the family's watch ends before its marker while a caller waits
- **THEN** `WaitInitial` returns an error and the caller is released
- **AND** the test that verifies this is `TestKeyFamilyWaitInitialWatchLost`
