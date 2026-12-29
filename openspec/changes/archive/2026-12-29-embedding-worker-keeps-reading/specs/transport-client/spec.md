# Delta: transport-client

## ADDED Requirements

### Requirement: The slow-consumer line names the stream and the consumer

When nats.go reports `nats.ErrSlowConsumer` for a JetStream subscription, the client SHALL ask the server for the
subscription's consumer, only while the connection is up, and its `NATS error` log line SHALL carry the attributes
`stream` and `consumer` beside the ones it carries today.

#### Scenario: A bucket's consumer drops messages

- **WHEN** an ordered consumer on a bucket's stream drops a message because its buffer is full
- **THEN** the line names the bucket's stream, `KV_` and the bucket's name, and the consumer the server lists there
- **AND** the test that verifies this is `TestIntegration_SlowConsumerLineNamesStreamAndConsumer`

### Requirement: The slow-consumer line is written without the names

When the server does not name the consumer, the line SHALL be written with `consumer_available` false and neither name.
For a subscription that is not a JetStream one, the client SHALL ask nothing and the line SHALL carry none of the three.

#### Scenario: The consumer is gone

- **WHEN** the subscription's consumer was deleted before the line is written
- **THEN** the line is written with `consumer_available` false and neither name
- **AND** the test that verifies this is `TestIntegration_SlowConsumerLineWithoutConsumer`

#### Scenario: The consumer is being made again

- **WHEN** a slow-consumer error of an ordered consumer is reported while nats.go makes that consumer again
- **THEN** the line is written with `consumer_available` false and neither name, whether or not the client is connected
- **AND** the test that verifies this is `TestIntegration_SlowConsumerLineDuringOrderedReset`

#### Scenario: A plain subscription

- **WHEN** a subscription that is not a JetStream one drops messages
- **THEN** the line carries `subject` and `dropped` as today, and none of the three
- **AND** the test that verifies this is `TestIntegration_ClientHandleErrorLogsObservedSlowConsumerDropCount`
