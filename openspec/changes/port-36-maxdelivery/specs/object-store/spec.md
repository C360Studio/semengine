# Delta: object-store

## MODIFIED Requirements

### Requirement: The Component refuses other messages loudly

A message that does not decode, is not `ContentStorable`, or that `StoreContent` refuses SHALL store nothing, SHALL be
logged at error level and counted in `Health().ErrorCount`, and SHALL be terminated on a JetStream input. A core-NATS
input SHALL be at-most-once: such a message is dropped. A JetStream input SHALL be at-least-once. A redelivery after a
failed reference publish leaves one extra, unreferenced object; a delivery past `MaxDeliver` is counted by the
`max-delivery-observer` service.

#### Scenario: Each refusal on each lane

- **WHEN** each refused kind is published on a core-NATS input and on a JetStream input
- **THEN** nothing is stored, `ErrorCount` rises by one, and the JetStream delivery is terminated
- **AND** the test that verifies this is `TestWriteLaneRefusals`

#### Scenario: The reference cannot be published

- **WHEN** the body is stored but publishing the `StoredMessage` fails, and the redelivery succeeds
- **THEN** the first delivery is negatively acknowledged and the second acknowledged, leaving two stored objects of
  which one is referenced
- **AND** the test that verifies this is `TestStoredEmitFailureNaksThenRedeliveryStores`
