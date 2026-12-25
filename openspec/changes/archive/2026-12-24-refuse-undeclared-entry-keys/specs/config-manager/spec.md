# Delta: config-manager

## ADDED Requirements

### Requirement: Stored component and model registry keys are checked

Start SHALL fail in the way the requirement "Start fails closed on the bucket it cannot use" states when it reads a
stored `components.<name>` or `model_registry` value that sets a key `config-loading` refuses in that section of a
document: an undeclared key, or a key in another letter case. When such a value arrives from the watch, the Manager SHALL
log an error naming the key and SHALL leave the configuration `GetConfig` returns unchanged.

#### Scenario: A stored component with a misspelt key

- **WHEN** the selected bucket holds `components.udp` with the key `"confg"`
- **THEN** Start returns an error naming `components.udp.confg`
- **AND** the test that verifies this is `TestStoredUndeclaredKeyFailsStart`

#### Scenario: A model registry written while running

- **WHEN** a `model_registry` value with the key `"endpoint"` is applied from the watch
- **THEN** the update is refused with an error naming `model_registry.endpoint` and the registry keeps its previous value
- **AND** the test that verifies this is `TestUpdateConfigRefusesUndeclaredKey`

### Requirement: A stored value Start cannot apply names its repair

When Start fails because it cannot apply a stored `services.*`, `components.*`, `nats` or `model_registry` value, the
error SHALL say how to repair it: correct the stored value or, if the file has the same entry and the versions compare,
set the file's `version` higher than the bucket's to push the file's settings, which can overwrite other stored settings
too.

#### Scenario: The operator reads the repair at the failed boot

- **WHEN** the selected bucket holds `components.udp` with the key `"confg"`
- **THEN** the error Start returns names both repairs, and that the second needs the entry in the file
- **AND** the test that verifies this is `TestStoredUndeclaredKeyFailsStart`

## REMOVED Requirements

### Requirement: A refused stored nats value names its repair

**Reason**: replaced by "A stored value Start cannot apply names its repair", which covers `nats` too.

**Migration**: none.
