# Delta: graph-lexical

## ADDED Requirements

### Requirement: A second instance is refused at composition

graph-lexical's inputs SHALL include the required `nats-request` input `lexical_queries` on `graph.lexical.query.*`,
interface `graph.lexical` v1, in its default configuration and in every configuration it accepts; one that lacks it,
changes it or lists it twice SHALL be refused class invalid naming the port, at construction and in `DeclarePorts`.

#### Scenario: Two instances

- **WHEN** a composition holds two graph-lexical instances
- **THEN** analysis reports a `request_subject_conflict` error on the second, which refuses boot, and one instance
  alone reports none
- **AND** the test that verifies this is `TestTwoLexicalInstancesRefused` in `composition`

#### Scenario: A ports block without the input

- **WHEN** a configuration's `ports.inputs` holds only the `ENTITY_STATES` watch, or a changed or repeated
  `lexical_queries`
- **THEN** construction and `DeclarePorts` fail naming `lexical_queries`
- **AND** the test that verifies this is `TestConfigRequiresQueriesPort`
