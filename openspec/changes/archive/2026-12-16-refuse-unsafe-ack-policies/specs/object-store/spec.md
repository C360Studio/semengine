# Delta: object-store

## ADDED Requirements

### Requirement: An objectstore input acknowledges each message explicitly

Each JetStream input of the Component SHALL use the `explicit` ack policy, which an omitted `ack_policy` SHALL mean, so
that acknowledging one message never settles another. The port declarer and construction SHALL refuse the ack policies
`all` and `none` on an input, naming the port and the policy.

#### Scenario: An ack policy that cannot settle each message

- **WHEN** a JetStream input declares the ack policy `all`, or `none`
- **THEN** the port declarer and construction both fail, naming the port and the policy
- **AND** the test that verifies this is `TestComponentRefusesAckPolicy`

#### Scenario: Explicit or omitted

- **WHEN** a JetStream input declares `explicit`, or no ack policy
- **THEN** the Component is built, and the input's consumer settings carry `explicit`
- **AND** the test that verifies this is `TestComponentRefusesAckPolicy`

#### Scenario: A later message succeeds while an earlier one waits for its retry

- **WHEN** the first message's reference cannot be published, and a second message is then stored, published and
  acknowledged before the first is delivered again
- **THEN** the first is still pending on the server, and is delivered again, published and acknowledged
- **AND** the test that verifies this is `TestFailedPublishStaysOwedAfterLaterSuccess`
