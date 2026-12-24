# config-manager Specification

## ADDED Requirements

### Requirement: A nested key family can list the keys beside it

For a family whose prefix has more than one token, `KeyFamily.ParentNames(ctx)` SHALL return the names of the current keys
exactly one token below the prefix's parent, sorted, and SHALL NOT return their values. It SHALL refuse a nil context or
a prefix of one token before any bucket access, and SHALL return the not-acquired error until Start succeeds.

#### Scenario: Keys with no family of their own

- **WHEN** the bucket holds `rules.x`, `rules.a.y`, a deleted `rules.z` and `services.s`, and the family `rules.a` calls
  `ParentNames`
- **THEN** it returns `x` alone
- **AND** the test that verifies this is `TestKeyFamilyParentNames`

## MODIFIED Requirements

### Requirement: A registered key family is delivered to its owner

A key family's prefix SHALL be one NATS KV literal key of one or more tokens, and `NewKeyFamily` SHALL refuse one over 511
bytes or 63 tokens, so that the watch filter and the key of every valid member name are valid. The handler SHALL receive
the name of a key written outside the family unchecked. `NewConfigManager` SHALL accept
`WithKeyFamily(family)` and SHALL refuse a nil family or a prefix whose first token is a key the Manager owns.
Start SHALL read the family's last stream sequence, then open the family's watch `<prefix>.*` before publishing its
handles, and SHALL fail when it cannot do either.

#### Scenario: Nil family or a prefix the Manager owns

- **WHEN** `NewConfigManager` is given `WithKeyFamily` with a nil family, or with a prefix whose first token the
  Manager owns, such as `services` or `services.x`
- **THEN** it refuses; `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys` verifies the prefix the Manager owns

#### Scenario: The longest prefix

- **WHEN** a prefix has 511 bytes, and another 512, or one has 63 tokens, and another 64
- **THEN** the first of each pair is accepted, and a member with a 512-byte name is stored, delivered and listed; the
  second is refused, classified invalid
- **AND** the tests that verify this are `TestNewKeyFamilyPrefix` and `TestKeyFamilyLongestMember`

#### Scenario: Two families under one parent

- **WHEN** families `rules.a` and `rules.b` are registered and a member of each is put
- **THEN** each handler receives only its own member, and the write to one leaves the other's last sequence unchanged
- **AND** the test that verifies this is `TestNestedKeyFamiliesAreSeparate`

### Requirement: A key family's access is scoped to its prefix

The family's `Get`, `Put`, `Create`, `Delete` and `Names` SHALL be scoped to `<prefix>.<name>`. They SHALL refuse a nil
context or a name that is not one KV literal token before any bucket access, and SHALL return the not-acquired error
until Start succeeds. The one read outside the prefix is `ParentNames`. `Names` SHALL omit a key with more than one
token after the prefix, and log it.

#### Scenario: A nested key

- **WHEN** the bucket holds a key with more than one token after a family's prefix and the family calls `Names`
- **THEN** `Names` omits that key and logs it
