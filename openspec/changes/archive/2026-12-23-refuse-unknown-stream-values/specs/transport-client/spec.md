# Delta: transport-client

## ADDED Requirements

### Requirement: Stream auto-creation refuses an unknown storage or retention

When `StreamConsumerConfig.AutoCreate` is set, consumer setup SHALL accept a `StreamAutoCreateConfig.Storage` of `file`,
`memory` or empty, and a `Retention` of `limits`, `interest`, `workqueue` or empty, and SHALL refuse any other value,
`work_queue` included, whether or not the stream exists, before creating a stream or a consumer. The error SHALL be
classed as invalid input and SHALL name the field and the value. An empty `Storage` SHALL mean `file`, and an empty
`Retention` `limits`.

#### Scenario: A value the client does not know

- **WHEN** a caller sets `AutoCreate` with a misspelled `Storage`, a misspelled `Retention` or `Retention` `work_queue`,
  for a stream that is absent and for one that exists
- **THEN** the call returns an invalid-input error naming the field and the value
- **AND** no stream and no consumer has been created
- **AND** the test that verifies this is `TestIntegration_AutoCreateRefusesUnknownStreamValues`

#### Scenario: Every accepted value, and none

- **WHEN** a caller sets `AutoCreate` for an absent stream with each accepted value, or none
- **THEN** the stream is created with that storage and retention, or with `file` and `limits` for none
- **AND** the test that verifies this is `TestIntegration_AutoCreateRefusesUnknownStreamValues`
