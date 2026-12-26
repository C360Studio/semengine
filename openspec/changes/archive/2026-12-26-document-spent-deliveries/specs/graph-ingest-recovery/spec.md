# graph-ingest-recovery changes

## MODIFIED Requirements

### Requirement: A failed application waits before its next delivery

When applying an input fails for a reason a later delivery can outlive, graph-ingest SHALL ask the server to deliver it
again after 5 seconds when this was its first delivery, and after 30 seconds when it was a later one. On the last
delivery the consumer's `max_deliver` allows, it SHALL negatively acknowledge the input with no delay, so that the
server gives it up without a further wait. An input sent back untried because graph-ingest is stopping SHALL carry no
delay.

#### Scenario: Storage is briefly unavailable

- **WHEN** an input's first delivery under the default settings fails only because storage is unavailable, the broker
  accepts the delayed negative acknowledgement before the acknowledgement wait expires, and storage recovers
  before the second delivery without a broker restart
- **THEN** the input is delivered again no sooner than 5 seconds later, is applied, and is not parked

#### Scenario: A second failure

- **WHEN** an input fails on its second delivery and the consumer allows more than two
- **THEN** graph-ingest asks for the next delivery after 30 seconds

#### Scenario: The last delivery fails

- **WHEN** an input fails on the last delivery `max_deliver` allows
- **THEN** it is negatively acknowledged with no delay

#### Scenario: graph-ingest is stopping

- **WHEN** an input cannot be submitted, or its delivery policy is refused, because graph-ingest is stopping
- **THEN** it is negatively acknowledged with no delay

#### Scenario: The stop cuts an application short

- **WHEN** the stop runs out of time while an input is being applied, on a delivery that is not its last, and the
  application fails
- **THEN** it waits before its next delivery like any other failed application
