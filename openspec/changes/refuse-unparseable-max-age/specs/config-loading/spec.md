# Delta: config-loading

## RENAMED Requirements

- FROM: `### Requirement: Validation refuses an unknown stream storage or retention`
- TO: `### Requirement: Validation refuses an unknown stream value`

## MODIFIED Requirements

### Requirement: Validation refuses an unknown stream value

`Config.Validate` and `Config.ValidateDocument` SHALL refuse a `streams` entry whose nonempty `storage` or `retention`
is not an accepted name, `work_queue` included, or whose nonempty `max_age` is neither a Go duration nor a number of
days from `-106751d` to `106751d`, with one error that names every such stream, its field and its value.

#### Scenario: A misspelled value in the streams section

- **WHEN** a configuration declares one stream with `retention: "work_queue"` and another with `storage: "Memory"`
- **THEN** `Validate` returns one error naming both streams, both fields and both values
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnknownStreamValues`

#### Scenario: An archival stream is not exempt

- **WHEN** a stream listed in `archival_streams` declares an unknown `retention`, or `max_age: "soon"` or `"106752d"`
- **THEN** `Validate` refuses it
- **AND** it accepts an archival stream whose `max_age` is omitted, `7d`, `0s` or `-5h`
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnknownStreamValues`

#### Scenario: The offline check reports it

- **WHEN** `composition.Validate` judges a configuration with an unknown stream `retention`, or an archival stream with
  `max_age: "soon"`
- **THEN** it reports one `config_invalid` finding naming the stream and the value
- **AND** the test that verifies this is `TestUnknownStreamValueRefused`

### Requirement: EnsureStreams refuses an unknown stream value before any change

`StreamsManager.EnsureStreams` SHALL refuse a configuration with an unknown stream `storage` or `retention`, or a
`max_age` that validation refuses as unknown, with a fatal error, before it creates or changes any stream.

#### Scenario: Boot creates nothing

- **WHEN** `EnsureStreams` is given a configuration with an unknown `retention` or `storage` value, or an archival stream
  with `max_age: "soon"`
- **THEN** it returns a fatal error before any JetStream call
- **AND** the test that verifies this is `TestEnsureStreams_UnknownStreamValueFailsBeforeAnyJetStreamCall`
