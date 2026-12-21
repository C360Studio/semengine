# Delta: component-registration

## ADDED Requirements

### Requirement: A JetStream port declares only a startable delivery policy

A JetStream port's `deliver_policy` SHALL be `all`, `last`, `last_per_subject`, `new`, or omitted. Port resolution, and
so component construction and the offline check, SHALL refuse any other value, `by_start_time` included, naming the
field and the value. The engine carries no start time, and the server refuses a consumer that asks to start at one
without it.

#### Scenario: A delivery policy that needs a start time

- **WHEN** a JetStream port declares `deliver_policy: by_start_time`
- **THEN** port resolution fails naming `deliver_policy` and `by_start_time`
- **AND** the test that verifies this is `TestResolvePortRejectsInvalidDeclarations`

#### Scenario: The offline check reports it

- **WHEN** a graph-ingest, objectstore or rule processor JetStream input declares `deliver_policy: by_start_time`
- **THEN** the offline check reports one `port_declaration_error` for that component naming the value
- **AND** the test that verifies this is `TestStartTimePolicyRefused`
