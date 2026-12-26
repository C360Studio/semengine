# Delta: config-loading

## ADDED Requirements

### Requirement: A port's stream policy matches the stream's declaration

When a JetStream port in an enabled component's configuration sets `retention`, `storage`, `replicas`, `retention_days`
or `max_size_gb` and the configuration declares its stream elsewhere, `Config.Validate` and `Config.ValidateDocument`
SHALL refuse a declaration that has another value or omits it. One error SHALL name every such stream, component, port,
field and value, and SHALL say to remove the field from the port to keep the declared policy.

#### Scenario: The entry has another value or none

- **WHEN** an output port sets one of the five fields and the stream's `streams` entry sets another value or omits it
- **THEN** `Validate` returns an error naming the stream, the component, the port, the field and both values
- **AND** the test that verifies this is `TestConfigValidate_RefusesPortPolicyMismatch`

#### Scenario: An input port

- **WHEN** an input port sets `retention: "workqueue"` for a stream whose entry omits `retention`
- **THEN** `Validate` refuses the configuration
- **AND** it refuses the same input port when only an output of a component later in name order declares the stream, with
  another value
- **AND** an input port that names a stream the configuration does not declare is accepted
- **AND** the test that verifies this is `TestConfigValidate_RefusesInputPortPolicyMismatch`

#### Scenario: The offline check reports it

- **WHEN** `composition.Validate` judges a configuration with such a mismatch
- **THEN** it reports one `config_invalid` finding naming the stream, the component and the value
- **AND** the test that verifies this is `TestPortPolicyMismatchRefused`

#### Scenario: Boot creates nothing

- **WHEN** `EnsureStreams` is given a configuration with such a mismatch
- **THEN** it returns a fatal error before any JetStream call
- **AND** the test that verifies this is `TestEnsureStreams_PortPolicyMismatchFailsBeforeAnyJetStreamCall`

### Requirement: One declaration decides a stream's policy

The declaration a port is compared with SHALL be the stream's `streams` entry, else the framework's own declaration,
else the first output port by component name and then port order. `retention_days` SHALL be compared with its `max_age`
and `max_size_gb`, in GiB, with its `max_bytes`, as amounts.

#### Scenario: The same amount in another spelling

- **WHEN** a port sets `retention_days: 2` and `max_size_gb: 1`, and the entry sets `max_age: "48h"` and
  `max_bytes: 1073741824`
- **THEN** `Validate` accepts the configuration
- **AND** the test that verifies this is `TestConfigValidate_RefusesPortPolicyMismatch`

#### Scenario: Another declaration decides

- **WHEN** a port sets a field that the framework's own declaration of its stream omits, or two output ports of one
  archival stream with no entry set different values
- **THEN** `Validate` refuses the configuration
- **AND** the test that verifies this is `TestConfigValidate_PortPolicyAgainstOtherDeclarations`
