# config-manager Specification Delta

## RENAMED Requirements

- FROM: `### Requirement: Stored component and model registry keys are checked`
- TO: `### Requirement: Stored service, component and model registry keys are checked`

## MODIFIED Requirements

### Requirement: Start fails closed on a stored value it cannot use

Start SHALL fail in the way the requirement "Start fails closed on the bucket it cannot use" states when reading the
stored `version` fails other than as not-found, when a stored `services.*`, `components.*`, `nats` or `model_registry`
entry does not decode, or when a stored `nats` value sets a key `config-loading` refuses in that section of a document.
Start SHALL ignore a key that adds a name to `nats` or `model_registry`, such as `nats.x`, and log a warning naming it.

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

#### Scenario: A key beside the stored NATS settings

- **WHEN** the selected bucket holds `nats.anything` with other `urls`, or `model_registry.anything` with another registry
- **THEN** Start succeeds, `GetConfig` returns the settings it would return without that key, and a warning names the key
- **AND** the test that verifies this is `TestStartIgnoresKeysBesideASingleKeySection`

### Requirement: Stored service, component and model registry keys are checked

Start SHALL fail in the way the requirement "Start fails closed on the bucket it cannot use" states when it reads a
stored `services.<name>`, `components.<name>` or `model_registry` value that sets a key `config-loading` refuses in that
section of a document: an undeclared key, or a key in another letter case. When such a value arrives from the watch, the
Manager SHALL log an error naming the key and SHALL leave the configuration `GetConfig` returns unchanged.

#### Scenario: A stored component with a misspelt key

- **WHEN** the selected bucket holds `components.udp` with the key `"confg"`
- **THEN** Start returns an error naming `components.udp.confg`
- **AND** the test that verifies this is `TestStoredUndeclaredKeyFailsStart`

#### Scenario: A model registry written while running

- **WHEN** a `model_registry` value with the key `"endpoint"` is applied from the watch
- **THEN** the update is refused with an error naming `model_registry.endpoint` and the registry keeps its previous value
- **AND** the test that verifies this is `TestUpdateConfigRefusesUndeclaredKey`

#### Scenario: A stored service with a key in another letter case

- **WHEN** the selected bucket holds `services.metrics` with the key `"Enabled"`
- **THEN** Start returns an error saying that `services.metrics.Enabled` must be written `services.metrics.enabled`
- **AND** the test that verifies this is `TestStoredUndeclaredKeyFailsStart`
