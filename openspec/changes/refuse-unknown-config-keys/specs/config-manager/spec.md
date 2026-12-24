# Delta: config-manager

## MODIFIED Requirements

### Requirement: Start fails closed on a stored value it cannot use

Start SHALL fail in the way the requirement "Start fails closed on the bucket it cannot use" states when reading the
stored `version` fails other than as not-found, when a stored `services.*`, `components.*`, `nats` or `model_registry`
entry does not decode, or when a stored `nats` value sets a key `config-loading` refuses in a document's `nats` section:
an unapplied key in any letter case, a key in another letter case, or an undeclared key.

#### Scenario: A malformed stored service

- **WHEN** the selected bucket holds `services.metrics` with an unknown field
- **THEN** Start returns an error naming `services.metrics`
- **AND** the test that verifies this is `TestMalformedStoredServiceFailsStart`

#### Scenario: A stored NATS token

- **WHEN** the selected bucket's `nats` value sets `"token"`
- **THEN** Start returns an error naming `nats.token`
- **AND** the test that verifies this is `TestStoredNATSTokenFailsStart`

#### Scenario: A stored undeclared NATS key

- **WHEN** the selected bucket's `nats` value sets `"extra"`
- **THEN** Start returns an error naming `nats.extra`
- **AND** the test that verifies this is `TestStoredUndeclaredNATSKeyFailsStart`

#### Scenario: A newer file replaces the stored value

- **WHEN** the bucket's `nats` value sets `"extra"` and the file's `version` is newer than the stored one
- **THEN** Start succeeds and the bucket's `nats` value is the file's
- **AND** the test that verifies this is `TestStoredUndeclaredNATSKeyFailsStart`

## ADDED Requirements

### Requirement: A refused stored nats value names its repair

When Start fails because a stored `nats` value sets a key `config-loading` refuses, the error SHALL say how to repair it:
correct the stored value or, if the versions compare, set the file's `version` higher than the bucket's to push the
file's settings, which can overwrite other stored settings too.

#### Scenario: The operator reads the repair at the failed boot

- **WHEN** the selected bucket's `nats` value sets `"extra"`
- **THEN** the error Start returns names both repairs
- **AND** the test that verifies this is `TestStoredUndeclaredNATSKeyFailsStart`

### Requirement: A watched nats value is checked before it is applied

When a watched `nats` value sets a key `config-loading` refuses in a document's `nats` section, the Manager SHALL log an
error naming the key and SHALL leave the configuration `GetConfig` returns unchanged.

#### Scenario: An undeclared key written while running

- **WHEN** a `nats` value with new `urls` and the key `"extra"` is applied from the watch
- **THEN** the update is refused with an error naming `nats.extra` and `NATS.URLs` keeps its previous value
- **AND** the test that verifies this is `TestUpdateConfigRefusesUndeclaredNATSKey`
