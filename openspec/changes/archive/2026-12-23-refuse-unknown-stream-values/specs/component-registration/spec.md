# Delta: component-registration

## ADDED Requirements

### Requirement: A JetStream port spells work-queue retention workqueue

A JetStream port's `retention` SHALL be `limits`, `interest`, `workqueue`, empty or omitted. Port resolution, and so
component construction and the offline check, SHALL refuse any other value, `work_queue` included, naming the field, the
value and the accepted names.

#### Scenario: The former spelling

- **WHEN** a JetStream port declares `retention: work_queue`
- **THEN** port resolution fails naming `retention`, `work_queue` and `workqueue`
- **AND** the test that verifies this is `TestResolvePortRejectsInvalidDeclarations`

#### Scenario: A port's stream has work-queue retention

- **WHEN** a component's JetStream output port declares `retention: workqueue`
- **THEN** the stream derived from it is declared with `workqueue` retention
- **AND** the test that verifies this is `TestPortDerivedStreamPreservesCanonicalOutputPolicy`
