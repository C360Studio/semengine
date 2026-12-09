# Delta: graph-gateway

## MODIFIED Requirements

### Requirement: Refusals keep their class and code

A classified refusal SHALL answer HTTP 200 with the root field `null` and `errors[0].extensions` carrying `class` and
`code` (ADR-060), and none of the responder's text when its code is `internal` or it has class `fatal` and no code.
A request with no responder SHALL answer HTTP 500 with a transient error naming the subject. A request
past `query_timeout_ms` SHALL answer HTTP 504. A method other than POST SHALL answer HTTP 405.

#### Scenario: An entity that does not exist

- **WHEN** a client asks `entity` for an ID with no record
- **THEN** the answer is HTTP 200, `data.entity` is `null`, and the error carries the not-found class and code
  (`TestClassifiedRefusalCarriesClassAndCode`)

#### Scenario: graph-query is not composed

- **WHEN** nothing serves `graph.query.entity`
- **THEN** the answer is HTTP 500 naming `graph.query.entity` (`TestNoResponderNamesSubject`)

#### Scenario: A pathSearch refused while the index warms up

- **WHEN** graph-query refuses `pathSearch` with the transient class and the code `index_not_ready`
- **THEN** the answer is HTTP 200, `data.pathSearch` is `null`, and `errors[0].extensions` is
  `{class: transient, code: index_not_ready}` (`TestIndexNotReadyRefusalCarriesCode`)

#### Scenario: A failure with no class or code

- **WHEN** graph-query fails `pathSearch` with an error that names no class or code and holds an internal detail
- **THEN** the answer is HTTP 200, `data.pathSearch` is `null`, `errors[0].extensions` is `{class: fatal}` with no
  `code`, the message names `graph.query.pathSearch`, and no part of the answer holds the internal detail
  (`TestUnclassifiedFailureDisclosesNoDetail`)

#### Scenario: graph-query's own failure

- **WHEN** graph-query refuses `pathSearch` with the transient class, the code `internal`, and a message holding an
  internal detail
- **THEN** the answer is HTTP 200, `data.pathSearch` is `null`, `errors[0].extensions` is
  `{class: transient, code: internal}`, the message names `graph.query.pathSearch`, and no part of the answer holds
  the internal detail (`TestInternalRefusalDisclosesNoDetail`)
