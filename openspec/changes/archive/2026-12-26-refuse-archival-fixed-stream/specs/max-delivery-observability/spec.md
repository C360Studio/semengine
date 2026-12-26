# max-delivery-observability Delta

## MODIFIED Requirements

### Requirement: The capture stream is fixed and bounded

`config.StreamsManager.EnsureStreams` SHALL create `MAX_DELIVERY_EVENTS` on every call, capturing exactly
`$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES.>`, with file storage, limits retention, discard old, a seven-day maximum
age, a 64 MiB maximum size and one replica. It SHALL refuse, before any NATS call, a configuration that names the
stream in `streams`, in `archival_streams` or in a component's output port. The stream is a bounded record of notices,
not the set of messages parked now.

#### Scenario: The declaration

- **WHEN** the stream declarations are resolved from an empty configuration
- **THEN** `MAX_DELIVERY_EVENTS` is declared with exactly that subject and those bounds
- **AND** the tests that verify this are `TestMaxDeliveryEventsDeclarationIsFixedAndBounded` and
  `TestEnsureStreams_FrameworkStreamsCarryDeclaredBounds`

#### Scenario: A configuration declares the stream

- **WHEN** the `streams` section, or a component's output port, names `MAX_DELIVERY_EVENTS`
- **THEN** stream resolution fails with the fixed-framework-stream collision and no NATS call is made
- **AND** the tests that verify this are `TestMaxDeliveryEventsOperatorCollisionFailsBeforeNATSAccess` and
  `TestMaxDeliveryEventsComponentCollisionIsRejected`

#### Scenario: A configuration declares the stream archival

- **WHEN** the `archival_streams` section names `MAX_DELIVERY_EVENTS`, with or without an `owner` and a `reason`
- **THEN** `Config.Validate` and `EnsureStreams` fail with the same collision, telling the operator to remove the
  declaration, and no NATS call is made
- **AND** `composition.Validate` reports one `config_invalid` finding naming the stream
- **AND** an `archival_streams` entry for another framework stream, such as `LOGS`, is accepted
- **AND** the tests that verify this are `TestMaxDeliveryEventsArchivalCollisionFailsBeforeNATSAccess` and
  `TestArchivalFixedStreamRefused`
