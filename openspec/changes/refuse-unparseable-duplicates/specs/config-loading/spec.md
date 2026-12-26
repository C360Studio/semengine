# config-loading Delta

## MODIFIED Requirements

### Requirement: Validation refuses an unknown stream value

`Config.Validate` and `Config.ValidateDocument` SHALL refuse a `streams` entry whose nonempty `storage` or `retention`
is not an accepted name, `work_queue` included, whose nonempty `max_age` or `duplicates` is neither a Go duration nor
a number of days from `-106751d` to `106751d`, or whose `replicas` is negative, with one error that names every such
stream, its field and its value. Once every declaration is resolved, this error SHALL come before those
about port mismatches and missing bounds.

#### Scenario: A misspelled value in the streams section

- **WHEN** a configuration declares one stream with `retention: "work_queue"` and another with `storage: "Memory"`
- **THEN** `Validate` returns one error naming both streams, both fields and both values
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnknownStreamValues`

#### Scenario: An age that is not a duration

- **WHEN** an ordinary stream declares `max_age: "soon"` or `"106752d"`, with or without a port that sets
  `retention_days: 2` for it
- **THEN** `Validate` returns that error, naming the stream and the value, and it does not match
  `ErrStreamBoundsUndeclared`
- **AND** an ordinary stream whose `max_age` is omitted, `0s` or `-5h` is refused with `ErrStreamBoundsUndeclared` when
  no port sets `retention_days` for it, and as a port mismatch, which does not match that error, when one does
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnknownStreamValues`

#### Scenario: A negative replica count

- **WHEN** a stream, archival or not, declares `replicas: -2`, with or without a port that sets `replicas: 3` for it
- **THEN** `Validate` returns that error, naming the stream and the value
- **AND** a stream whose `replicas` is omitted or `0` is accepted when no port sets a replica count for it, and created
  with one replica
- **AND** the test that verifies this is `TestConfigValidate_RefusesNegativeReplicas`

#### Scenario: A duplicate window that is not a duration

- **WHEN** a stream, archival or not, declares `duplicates: "soon"`, `"106752d"` or `" "`
- **THEN** `Validate` returns that error, naming the stream and the value
- **AND** a stream whose `duplicates` is omitted, `0s`, `30m` or `7d` is accepted
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnparseableDuplicates`

#### Scenario: An earlier check refuses first

- **WHEN** a stream declares `max_age: "soon"`, and a port sets `retention_days: 106752` for it or its `archival_streams`
  entry has no reason
- **THEN** `Validate` returns the error about the port's value or about the `archival_streams` entry
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnknownStreamValues`

#### Scenario: An archival stream is not exempt

- **WHEN** a stream listed in `archival_streams` declares an unknown `retention`, or `max_age: "soon"` or `"106752d"`
- **THEN** `Validate` refuses it
- **AND** it accepts an archival stream whose `max_age` is omitted, `7d`, `0s` or `-5h` and for which no port sets a policy
- **AND** the tests that verify this are `TestConfigValidate_RefusesUnknownStreamValues` and
  `TestArchivalStream_UnparseableAgeIsRefusedBeforeAnyJetStreamCall`

#### Scenario: The offline check reports it

- **WHEN** `composition.Validate` judges a configuration with an unknown stream `retention`, a stream with
  `max_age: "soon"`, archival or not, a stream with `replicas: -2`, or one with `duplicates: "soon"`
- **THEN** it reports one `config_invalid` finding naming the stream and the value
- **AND** the tests that verify this are `TestUnknownStreamValueRefused` and `TestArchivalAgeRefused`

### Requirement: EnsureStreams refuses an unknown stream value before any change

`StreamsManager.EnsureStreams` SHALL refuse a configuration with an unknown stream `storage` or `retention`, a
`max_age` or `duplicates` that validation refuses as unknown, or a negative `replicas`, with a fatal error, before it
creates or changes any stream.

#### Scenario: Boot creates nothing

- **WHEN** `EnsureStreams` is given a configuration with an unknown `retention` or `storage` value, a stream with
  `max_age: "soon"`, archival or not, a stream with `replicas: -2`, or one with `duplicates: "soon"`
- **THEN** it returns a fatal error before any JetStream call
- **AND** the tests that verify this are `TestEnsureStreams_UnknownStreamValueFailsBeforeAnyJetStreamCall` and
  `TestArchivalStream_UnparseableAgeIsRefusedBeforeAnyJetStreamCall`
