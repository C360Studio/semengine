# Delta: graph-lexical

## ADDED Requirements

### Requirement: graph-lexical declares the search request it answers

`DeclarePorts` and `InputPorts` SHALL report the configured `ENTITY_STATES` watch and exactly one required
`nats-request` input on `graph.lexical.query.*`, interface `graph.lexical` v1, which the component adds itself. It SHALL
be named `lexical_queries`, or `graph_lexical_queries` when the watch has that name. A configuration that lists the
request input SHALL be refused class invalid, naming the port.

#### Scenario: The input comes from code

- **WHEN** a configuration omits `ports`, or lists only the watch, under `entity_watch`, another name or
  `lexical_queries`
- **THEN** it is accepted, and `DeclarePorts` and the built component report the watch as configured and exactly one
  search input, with no two inputs of one name
- **AND** the test that verifies this is `TestDeclaresSearchInput`

#### Scenario: A configuration that lists the search input

- **WHEN** `ports.inputs` holds the watch and a `nats-request` input named `lexical_queries`
- **THEN** construction and `DeclarePorts` fail naming `lexical_queries`
- **AND** the test that verifies this is `TestConfigRefusesPortsItDoesNotRead`

### Requirement: A second instance is refused at composition

A composition holding two graph-lexical instances SHALL be refused at boot, whether their configurations omit `ports`
or list only the watch; one instance SHALL be accepted.

#### Scenario: Two instances

- **WHEN** a composition holds two graph-lexical instances, with `ports` omitted or listing only the watch
- **THEN** analysis reports a `request_subject_conflict` error on the second, which refuses boot, and one instance
  alone reports none
- **AND** the test that verifies this is `TestTwoLexicalInstancesRefused` in `composition`
