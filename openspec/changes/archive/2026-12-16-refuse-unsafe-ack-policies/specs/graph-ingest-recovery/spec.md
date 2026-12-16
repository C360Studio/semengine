# Delta: graph-ingest-recovery

## ADDED Requirements

### Requirement: A graph-ingest input acknowledges each message explicitly

Each JetStream input of graph-ingest SHALL use the `explicit` ack policy, which an omitted `ack_policy` SHALL mean, so
that acknowledging one input never settles another. Configuration validation SHALL refuse the ack policies `all` and
`none` as invalid configuration whose error names the port and the policy, so that construction and port declaration
both fail.

#### Scenario: An ack policy that cannot settle each message

- **WHEN** a JetStream input declares the ack policy `all`, or `none`
- **THEN** `DeclarePorts`, `CreateGraphIngest` and `Config.Validate` each fail, classified invalid, naming the port and
  the policy
- **AND** the test that verifies this is `TestConfigRefusesAckPolicy`

#### Scenario: Explicit or omitted

- **WHEN** a JetStream input declares `explicit`, or no ack policy
- **THEN** graph-ingest is built, and its consumer settings carry `explicit`
- **AND** the test that verifies this is `TestConfigRefusesAckPolicy`

#### Scenario: A later input finishes first

- **WHEN** two inputs are in different lanes, the first still being applied, and the second is applied and acknowledged
- **THEN** the first is still pending on the server, and is acknowledged only after its own application
- **AND** the test that verifies this is `TestIntegration_Settlement_LaterInputFinishesFirst`
