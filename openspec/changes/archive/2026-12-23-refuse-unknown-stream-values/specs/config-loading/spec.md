# Delta: config-loading

## ADDED Requirements

### Requirement: A stream declaration names a known storage and retention

After trimming surrounding whitespace, a `streams` entry's nonempty `storage` SHALL be `file` or `memory`, and its
nonempty `retention` SHALL be `limits`, `interest` or `workqueue`. Empty or omitted fields SHALL default to `file` for
storage and `limits` for retention at creation and SHALL leave those fields ungoverned on an existing stream.

#### Scenario: An omitted value on an existing stream

- **WHEN** a declaration omits `storage` and `retention` and the live stream is in memory with `interest` retention
- **THEN** neither field is reported as a difference from the declaration
- **AND** the test that verifies this is `TestNonEditableDrift`

### Requirement: Validation refuses an unknown stream storage or retention

`Config.Validate` and `Config.ValidateDocument` SHALL refuse a `streams` entry whose nonempty `storage` or `retention`
is not an accepted name, `work_queue` included, with one error that names every such stream, its field and its value.

#### Scenario: A misspelled value in the streams section

- **WHEN** a configuration declares one stream with `retention: "work_queue"` and another with `storage: "Memory"`
- **THEN** `Validate` returns one error naming both streams, both fields and both values
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnknownStreamValues`

#### Scenario: An archival stream is not exempt

- **WHEN** a stream listed in `archival_streams` declares an unknown `retention`
- **THEN** `Validate` refuses it
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnknownStreamValues`

#### Scenario: The offline check reports it

- **WHEN** `composition.Validate` judges a configuration with an unknown stream `retention`
- **THEN** it reports one `config_invalid` finding naming the stream and the value
- **AND** the test that verifies this is `TestUnknownStreamValueRefused`

### Requirement: EnsureStreams refuses an unknown stream value before any change

`StreamsManager.EnsureStreams` SHALL refuse a configuration with an unknown stream `storage` or `retention` with a fatal
error, before it creates or changes any stream.

#### Scenario: Boot creates nothing

- **WHEN** `EnsureStreams` is given a configuration with an unknown `retention` or `storage` value
- **THEN** it returns a fatal error before any JetStream call
- **AND** the test that verifies this is `TestEnsureStreams_UnknownStreamValueFailsBeforeAnyJetStreamCall`
