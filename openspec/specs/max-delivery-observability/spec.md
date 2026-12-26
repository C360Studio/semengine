# max-delivery-observability Specification

## Purpose
A JetStream consumer stops delivering a message after its delivery limit, and the NATS server publishes a notice
naming the stream, the consumer and the message. `internal/maxdelivery` reads those notices from the
`MAX_DELIVERY_EVENTS` stream and counts and logs each one, so a parked message is visible. This spec states the
stream's fixed shape, what the observer records for valid and malformed notices, how observers share one durable
consumer, and how the observer starts and stops.

## Requirements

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

### Requirement: A parked message is recorded, counted and logged

When a consumer stops delivering a message at its delivery limit, the server's notice SHALL be kept in
`MAX_DELIVERY_EVENTS`, and the observer SHALL, before acknowledging it, add one to
`semengine_nats_max_delivery_exhaustions_total{domain,stream,consumer}` and write one error-level log record with the
notice's ID, time, domain, stream, consumer, stream sequence and delivery count. A notice whose acknowledgement does
not reach the server MAY be counted again.

#### Scenario: A message exhausts its deliveries

- **WHEN** the observer runs on a server where `EnsureStreams` has run, and a consumer with `MaxDeliver: 3`, the
  default a SemEngine JetStream input gets, refuses each delivery of a message
- **THEN** `MAX_DELIVERY_EVENTS` holds the notice for that stream, consumer and sequence, and the counter with that
  stream and consumer reads 1
- **AND** the test that verifies this is `TestParkedMessageIsRecordedAndCounted`

#### Scenario: The notice arrives while no observer runs

- **WHEN** a message is parked while no observer runs, and an observer starts afterwards
- **THEN** the observer counts that notice
- **AND** the test that verifies this is `TestNoticeRetainedUntilObserverStarts`

#### Scenario: The handling order

- **WHEN** a valid notice is handled
- **THEN** the counter reads 1 before the notice is acknowledged, and it is acknowledged once
- **AND** the test that verifies this is `TestHandleMessageDisposition`

### Requirement: Metric labels stay bounded

The observer's counters SHALL carry only the labels `domain`, `stream` and `consumer` (occurrences), `reason`
(malformed notices) and `operation` (failed acknowledgements); a notice's ID and sequence SHALL NOT be labels.

#### Scenario: A notice with an ID and a sequence

- **WHEN** a notice with an ID and a stream sequence is counted
- **THEN** the counter's labels hold its domain, stream and consumer and neither the ID nor the sequence
- **AND** the test that verifies this is `TestOccurrenceLabelsStayBounded`

### Requirement: A malformed notice is counted and acknowledged once

A stored event that is not valid JSON (`malformed`), is not a max-deliver notice (`wrong_type`), lacks its ID, time,
stream, consumer, sequence or delivery count (`missing_field`), or whose subject does not name its stream and consumer
(`subject_mismatch`) SHALL add one to `semengine_nats_max_delivery_advisory_decode_errors_total` with that `reason`,
be logged at error level, and be acknowledged, so it is never delivered again.

#### Scenario: Each malformed kind

- **WHEN** each kind is decoded and handled
- **THEN** decoding refuses it with its reason, the decode counter for that reason reads 1, and it is acknowledged once
- **AND** the tests that verify this are `TestDecodeAdvisory`, `TestHandleMessageDisposition` and
  `FuzzDecodeAdvisory`

### Requirement: A failed acknowledgement is counted

When acknowledging a valid notice or a malformed one fails, the observer SHALL add one to
`semengine_nats_max_delivery_advisory_settlement_errors_total` with `operation` `ack_valid` or `ack_poison`, and log
the failure at error level.

#### Scenario: The server refuses an acknowledgement

- **WHEN** acknowledging a valid notice returns an error
- **THEN** the settlement counter for `ack_valid` reads 1
- **AND** the test that verifies this is `TestHandleMessageDisposition`

### Requirement: One durable observer per deployment

Every observer SHALL bind the durable consumer `semengine-max-delivery-observer` on `MAX_DELIVERY_EVENTS`, filtered on
`$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES.>`, delivering every stored notice, with explicit acknowledgement and no
delivery limit, and SHALL NOT create the stream. Observers on several connections SHALL share that one consumer, so a
notice is handled by one of them. Stopping an observer SHALL NOT delete the consumer.

#### Scenario: The consumer's settings, and Stop

- **WHEN** an observer has started and then stopped
- **THEN** the server holds `semengine-max-delivery-observer` with an unlimited delivery count
- **AND** the test that verifies this is `TestObserverDeliveryIsUnlimitedAndStopKeepsTheDurable`

#### Scenario: Two observers on two connections

- **WHEN** two observers run on two connections sharing one registry and one message is parked
- **THEN** the stream holds one observer consumer, its acknowledgement floor reaches the notice with nothing pending,
  and the counter reads 1
- **AND** the test that verifies this is `TestTwoObserversShareOneDurable`

#### Scenario: Three clustered servers, one replica

- **WHEN** observers run on two nodes of a three-node cluster and one message is parked
- **THEN** the stream holds the notice once and it is counted once
- **AND** the test that verifies this is `TestThreeNodeClusterReplicasOneRetainsAndHandlesOccurrenceOnce`

### Requirement: A second observer on one connection is refused

Starting an observer on a connection that already runs one SHALL be refused as invalid input, and the running observer
SHALL keep counting.

#### Scenario: A second start on one connection

- **WHEN** a second observer starts on the connection of a running one, and a message is then parked
- **THEN** the second start is refused and the first counts the notice
- **AND** the test that verifies this is `TestSecondObserverOnOneConnectionRefused`

### Requirement: The observer does not start without its stream

Starting an observer when `MAX_DELIVERY_EVENTS` does not exist SHALL fail, once natsclient's stream-visibility wait
has passed, with an error matching `natsclient.ErrStreamNotVisible`, holding nothing.

#### Scenario: The stream was never created

- **WHEN** an observer starts on a server where `EnsureStreams` has not run
- **THEN** the start fails with an error matching `natsclient.ErrStreamNotVisible` and no consumer is left on the
  connection
- **AND** the test that verifies this is `TestStartRefusedWhenCaptureStreamIsMissing`

### Requirement: Stopping the observer joins its handlers

A stop that returns nil SHALL mean that no handler of the observer is still running and that the connection's claim on
the durable is released, so a new observer can start on the same connection. A stop whose context ends first SHALL
return that context's error, and a later stop SHALL finish the job.

#### Scenario: Restart on one connection

- **WHEN** an observer is stopped with a nil result and another is started on the same connection
- **THEN** the second start succeeds and counts the next notice
- **AND** the test that verifies this is `TestStopJoinsHandlers`

### Requirement: The observer's NATS permissions

A NATS user allowed to publish to the stream info, create and update subjects, the observer's consumer info, create and
next-message subjects, and its acknowledgement subjects, and to subscribe to its reply inbox, SHALL be able to provision
the streams and run the observer. For a user without the consumer-create subject, the observer's start SHALL fail; the
server's refusal reaches the client only as a logged permissions violation naming the subject.

#### Scenario: Sufficient and missing permissions

- **WHEN** the streams are ensured and the observer started by a user holding exactly the listed permissions, and
  again by one without the consumer-create subject
- **THEN** the first counts a parked message and its acknowledgement floor reaches it; the second's start fails, after
  the client's request timeout, and the client logs a permissions violation naming the consumer-create subject
- **AND** the test that verifies this is `TestRestrictiveAuthorizationRuntimeContract`
