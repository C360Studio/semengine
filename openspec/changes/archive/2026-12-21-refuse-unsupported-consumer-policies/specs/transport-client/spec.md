# Delta: transport-client

## ADDED Requirements

### Requirement: Consumer setup refuses a policy name it cannot honour

`ConsumeStreamWithConfig`, `ConsumeStreamWithConfigContexts` and `ConsumeInternalStreamWithConfig` SHALL accept a
`StreamConsumerConfig.DeliverPolicy` of `all`, `last`, `last_per_subject`, `new` or empty, and an `AckPolicy` of
`explicit`, `none`, `all` or empty, and SHALL refuse any other value before creating a stream or a consumer, with an
error classed as invalid input that names the field and the value. An empty `DeliverPolicy` SHALL mean `all`, and an
empty `AckPolicy` `explicit`.

#### Scenario: A name the client cannot honour

- **WHEN** a caller passes `DeliverPolicy` `by_start_time` or a misspelled name, or a misspelled `AckPolicy`, with
  `AutoCreate` set, to any of the three entry points
- **THEN** the call returns an invalid-input error naming the field and the value
- **AND** neither the stream nor the consumer exists on the server afterwards
- **AND** the test that verifies this is `TestIntegration_ConsumerSetupRefusesPolicyNames`

#### Scenario: Every accepted name, and none

- **WHEN** a caller passes each accepted name, or none
- **THEN** the consumer is created with that policy, or with `all` and `explicit` for none
- **AND** the test that verifies this is `TestIntegration_ConsumerSetupRefusesPolicyNames`
