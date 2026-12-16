# Delta: graph-lexical

## ADDED Requirements

### Requirement: graph-lexical declares the search request it answers

`DeclarePorts` and `InputPorts` SHALL report the configured `ENTITY_STATES` watch and exactly one required
`nats-request` input on `graph.lexical.query.search`, with no interface type, which the component adds itself. It SHALL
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
- **THEN** construction and `DeclarePorts` each fail class invalid naming `lexical_queries`
- **AND** the test that verifies this is `TestConfigRefusesPortsItDoesNotRead`

### Requirement: A second instance is refused at composition

A composition holding two graph-lexical instances SHALL be refused at boot, whether their configurations omit `ports`
or list only the watch; one instance SHALL be accepted.

#### Scenario: Two instances

- **WHEN** a composition holds two graph-lexical instances, with `ports` omitted or listing only the watch
- **THEN** analysis reports a `request_subject_conflict` error on the second, which refuses boot, and one instance
  alone reports none
- **AND** the test that verifies this is `TestTwoLexicalInstancesRefused` in `composition`

### Requirement: One instance boots beside a product's own request ports

Declaring the search input SHALL NOT refuse a composition of one graph-lexical for the interface type of another
component's request port.

#### Scenario: A product's own verb beside the search

- **WHEN** one graph-lexical runs beside a client and a server of `graph.lexical.query.sources`, both typed
  `app.sources`
- **THEN** the component manager is built with no error
- **AND** the tests that verify this are `TestLexicalBootsBesideTypedRequests` in `service` and
  `TestOneLexicalBesideTypedRequests` in `composition`

#### Scenario: A client of the search with its own type

- **WHEN** one graph-lexical runs beside a client of `graph.lexical.query.search` typed `app.search`
- **THEN** the component manager is built with no error
- **AND** the tests that verify this are `TestLexicalBootsBesideTypedRequests` in `service` and
  `TestOneLexicalBesideTypedRequests` in `composition`
