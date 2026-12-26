# Delta: component-registration

## ADDED Requirements

### Requirement: An output port names no subject that starts with a dollar sign

Port resolution, and so component construction, configuration validation and the offline check, SHALL refuse an output
port of kind `nats`, `jetstream` or `nats-request` any of whose subjects starts with `$`: NATS stores a message sent to
`$KV.<bucket>.<key>` in that bucket. An input port MAY name such a subject.

#### Scenario: An output port on a bucket's subject

- **WHEN** an output port of each of the three kinds declares `$KV.ENTITY_STATES.a`, `$O.CONTENT.M.a`,
  `$JS.edge.API.$KV.ENTITY_STATES.a` or `$SYS.a`, or a JetStream output declares one as its second subject
- **THEN** port resolution fails
- **AND** the test that verifies this is `TestResolveRefusesSystemOutputSubjects`

#### Scenario: Ports that stay accepted

- **WHEN** an input port declares one of those subjects, or an output port declares `KV.a`, `a.$KV.b` or `*.a`
- **THEN** port resolution succeeds
- **AND** the test that verifies this is `TestResolveAcceptsOtherSubjects`

#### Scenario: The offline check reports it

- **WHEN** a rule processor's `rule_events` port or an object store's `stored` port declares `$KV.ENTITY_STATES.a`
- **THEN** the offline check reports one `port_declaration_error` for that component naming the subject
- **AND** the test that verifies this is `TestSystemOutputSubjectRefused`

#### Scenario: A product component declares one in code

- **WHEN** the component manager builds a component whose Go code returns such an output port
- **THEN** the manager is not built, and the error names the component, the port and the subject
- **AND** the test that verifies this is `TestComponentManagerRefusesSystemOutputSubject`

### Requirement: A refused output subject names its port

The error for an output subject that starts with `$` SHALL name the port, its kind, the field (`subject`, or
`subjects[i]` for a JetStream port) and the subject.

#### Scenario: The second subject of a JetStream port

- **WHEN** a JetStream output port `out` declares `ok.a` and `$KV.ENTITY_STATES.a`
- **THEN** the error names `out`, `jetstream`, `subjects[1]` and `$KV.ENTITY_STATES.a`
- **AND** the test that verifies this is `TestResolveRefusesSystemOutputSubjects`
