# Delta: config-manager

## MODIFIED Requirements

### Requirement: A registered key family is delivered to its owner

`NewConfigManager` SHALL accept `WithKeyFamily(family)` and SHALL refuse a nil family or a prefix the Manager owns.
Start SHALL read the family's last stream sequence, then open the family's watch `<prefix>.*` before publishing its
handles, and SHALL fail when it cannot do either.

#### Scenario: Nil family or a prefix the Manager owns

- **WHEN** `NewConfigManager` is given `WithKeyFamily` with a nil family, or with a prefix the Manager owns
- **THEN** it refuses; `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys` verifies the prefix the Manager owns

## ADDED Requirements

### Requirement: A key family's owner can wait for a complete initial set

`KeyFamily.WaitInitial(ctx)` SHALL return nil only once the handler has received every entry up to the watch's
end-of-snapshot marker and the family's last stream sequence, read again then, equals the one read before the watch
opened. It SHALL return an error naming both sequences when they differ, and an error when the watch ends or the Manager
stops before the marker. The caller's context SHALL bound the wait. An empty family SHALL complete.

#### Scenario: The backlogged witness

- **WHEN** a family holds 768 members of 64 KiB, an invalid member `x` and `tail`, and `other` and six overwrites of `x`
  are written after the watch opens and before its entries are read
- **THEN** either `WaitInitial` fails, or it returns nil and the handler has received `x`; a nil result without `x`
  fails the test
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
