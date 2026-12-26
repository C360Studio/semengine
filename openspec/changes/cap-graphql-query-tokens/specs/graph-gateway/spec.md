# graph-gateway Delta

## MODIFIED Requirements

### Requirement: An answer holds exactly the selected fields

The gateway SHALL answer each root field with the fields its selection set names, under their aliases, through
fragments, with `__typename` answered from the schema. It SHALL return no other field. An answer holds exactly the
selected names, at every level, for every selection and every reply. It SHALL compare a field with the first of its
response name in a selection, not with every other, and SHALL read a fragment once in one selection.

#### Scenario: A narrow selection

- **WHEN** a client asks `entity(id: $id) { kvRevision }` for a stored entity
- **THEN** `data.entity` has the one key `kvRevision` (`TestProjectionHoldsExactlySelectedNames`)

#### Scenario: Many operations over nested inline fragments

- **WHEN** a query holds 81 operations that name one fragment, whose 1,000 equal fields sit inside 166 nested inline
  fragments
- **THEN** it is answered (`TestSlowestCheckAnswers`)

#### Scenario: Fragments that name each other many times

- **WHEN** a query holds 100 fragments that each name the next one five times
- **THEN** it is answered with the fields of the last fragment (`TestRepeatedFragmentsAnswer`)

### Requirement: Refusals keep their class and code

A classified refusal SHALL answer HTTP 200 with the root field `null` and `errors[0].extensions` carrying `class` and
`code` (ADR-060), and none of the responder's text when its code is `internal` or it has class `fatal` and no code.
A request with no responder SHALL answer HTTP 500 with a transient error naming the subject. A request
past `query_timeout_ms` SHALL answer HTTP 504, a method other than POST 405, a query of over 2,000 tokens 400.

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

#### Scenario: A query over the token limit

- **WHEN** a client posts a query of 2,001 tokens, comments counted
- **THEN** the answer is HTTP 400 with an `errors` entry naming 2000, no `data`, and no request reaches NATS
- **AND** a query of exactly 2,000 tokens is served (`TestQueryTokenLimit`)
