# graph-gateway Delta

## MODIFIED Requirements

### Requirement: Requests are parsed and validated against the schema

The gateway SHALL parse each request and validate it against its schema before any request. It SHALL refuse,
with HTTP 400 and, within `max_response_bytes`, an error naming the field, argument or variable, a document that does
not parse, an unknown field or argument, a value of the wrong type for a field the query includes, a second root field
other than `__typename`, and `__schema` or `__type`. It SHALL NOT choose an operation by searching the query text. A
request body larger than `max_request_bytes` SHALL answer HTTP 413.

#### Scenario: A field the schema does not declare

- **WHEN** a client asks `pathSearch(startEntity: "a", direction: "outgoing", maxDepth: 1) { edges { from } }`
- **THEN** the answer is HTTP 400 naming `edges` (`TestSchemaRefusesUnknownFieldNamingIt`)

#### Scenario: A name inside an argument does not route

- **WHEN** a client asks `entity(id: "x.y.pathsearch.trajectory.a.b") { kvRevision }`
- **THEN** the request goes to the `entity` verb only (`TestGatewayAnswersFourOperations`)

#### Scenario: A body over the limit

- **WHEN** a client posts a body one byte larger than `max_request_bytes`, with or without a declared length, valid JSON
  or not
- **THEN** the answer is HTTP 413 with an `errors` entry naming `max_request_bytes`, no `data`, and no request reaches
  NATS
- **AND** a body of exactly `max_request_bytes` is served (`TestRequestBodyLimit`)

#### Scenario: A refusal over the answer limit

- **WHEN** the errors of a refused query are larger than `max_response_bytes`
- **THEN** the answer is HTTP 400 with the one error that names `max_response_bytes` (`TestErrorListLimit`)

#### Scenario: A number for a String argument

- **WHEN** a client asks `entitiesByPredicate(predicate: $p, value: $v)` with the variable `v` set to the number 85, or
  sends a number for any other `String` argument of a field the query includes
- **THEN** the answer is HTTP 400 with one error naming the argument, no `data`, and no request reaches NATS
- **AND** the same query with the string `"85"` is answered (`TestStringArgumentRefusesNumber`)

#### Scenario: A number for a field the query leaves out

- **WHEN** a variable set to a number is used only as the `prefix` of a field that `@skip` or `@include` leaves out
- **THEN** that field is not asked of the graph, and the rest of the query is answered
  (`TestStringArgumentOfSkippedField`)

#### Scenario: Null for an argument

- **WHEN** a client sends `null` for `cursor` or `value`
- **THEN** the request is answered as if the argument was left out
- **AND** `null` for `prefix`, through a variable that has a default value, is HTTP 400 naming `prefix`
  (`TestStringArgumentNull`)
