# Delta: transport-client

## ADDED Requirements

### Requirement: Heartbeat delivery refuses an ack policy other than explicit

`ValidateHeartbeatDeliveryPolicy` SHALL accept a `StreamConsumerConfig.AckPolicy` of `explicit` or empty, which means
`explicit`, and SHALL refuse any other value, `all` and `none` included, with an error that names the value. A refused
configuration SHALL yield no usable policy: `ConsumeDeliveryWithHeartbeat` SHALL run no work for the policy returned with
the error. `SettleDelivery` and `SettleDeliveryWithRetry` receive no consumer configuration and SHALL NOT be promised to
refuse one.

#### Scenario: A policy that cannot settle each message

- **WHEN** a caller validates a heartbeat delivery whose configuration has the ack policy `all`, `none` or a name the
  client does not know
- **THEN** the call returns an error naming the value
- **AND** the test that verifies this is `TestValidateHeartbeatDeliveryPolicy`

#### Scenario: Explicit, and none given

- **WHEN** the configuration has the ack policy `explicit`, or leaves it empty, and its timing is valid
- **THEN** the call returns a policy
- **AND** the test that verifies this is `TestValidateHeartbeatDeliveryPolicy`

#### Scenario: The policy returned with an error

- **WHEN** a caller passes the zero policy to `ConsumeDeliveryWithHeartbeat`
- **THEN** no work runs, the message is not settled, and the result reports that the owner must stop
- **AND** the test that verifies this is `TestConsumeDeliveryWithHeartbeatPanicAndZeroPolicyFailClosed`
