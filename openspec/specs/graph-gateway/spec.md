# graph-gateway Specification

## Purpose
The graph-gateway component (`gateway/graph-gateway`) is a read-only GraphQL endpoint over the graph for web front ends
and other HTTP callers. This capability states which read operations it answers and through which `graph.query.*`
verbs, how a request is validated against its schema, what an answer holds, how refusals and failures are reported,
when requests are served, and which configuration it accepts.

## Requirements

### Requirement: The gateway answers declared read operations through the verb table

The graph gateway SHALL answer the GraphQL root fields `entity`, `entitiesByPrefix`, `entitiesByPredicate` and
`pathSearch` by requesting the `graph.query.*` verbs `entity`, `prefix`, `predicate` and `pathSearch`. It SHALL take
each subject from `graph.QueryVerbs()` and SHALL write nothing to the graph. Its schema SHALL declare no mutation or
subscription. Remote reads of the graph use these operations (pin ADR-090, decision 6).

#### Scenario: The four reads answer from a real stack

- **WHEN** graph-ingest, graph-index, graph-query and the gateway run on one NATS server with seeded entities, and a
  client posts each of the four operations
- **THEN** each answer holds the seeded entity IDs and triples asked for (`TestGatewayAnswersFourOperations`)

#### Scenario: A mutation is refused

- **WHEN** a client posts `mutation { entity(id: "x") { kvRevision } }`
- **THEN** the answer is HTTP 400 with an `errors` entry and no request reaches NATS
  (`TestMutationAndIntrospectionRefused`)

### Requirement: Requests are parsed and validated against the schema

The gateway SHALL parse each request and validate it against its schema before any request. It SHALL refuse,
with HTTP 400 and, within `max_response_bytes`, an error naming the field, argument or variable, an unparsable document,
an unknown field or argument, a wrong-type value for an included field, a second root field besides `__typename`,
and `__schema` or `__type`. It SHALL NOT choose an operation by searching the query text. A body larger than
`max_request_bytes` SHALL answer HTTP 413.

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

### Requirement: An answer holds exactly the selected fields

The gateway SHALL answer each root field with the fields its selection set names, under their aliases, through
fragments, with `__typename` answered from the schema. It SHALL return no other field. An answer holds exactly the
selected names, at every level, for every selection and every reply. It SHALL read a fragment once in one
selection, however often the selection names it.

#### Scenario: A narrow selection

- **WHEN** a client asks `entity(id: $id) { kvRevision }` for a stored entity
- **THEN** `data.entity` has the one key `kvRevision` (`TestProjectionHoldsExactlySelectedNames`)

#### Scenario: Fragments that name each other many times

- **WHEN** a query holds 14 fragments that each name the next one five times
- **THEN** it is answered with the fields of the last fragment (`TestRepeatedFragmentRead`)

### Requirement: Answers follow the gateway's schema and are checked

Every root field SHALL be nullable. Within `max_response_bytes`, a reply that does not fit leaves its field `null`.
`entity` SHALL answer `{entity {id triples}, kvRevision}` from a stored value decoded by `graph.UnmarshalEntityState`,
refusing a missing entity or a zero KV revision (pin ADR-091, §4). `entitiesByPrefix` SHALL answer `{entities, total,
next_cursor}` after `graph.ValidateDecodedEntityStates`, an empty `prefix` matching every entity. `entitiesByPredicate`
SHALL answer `{entities}`.

#### Scenario: A reply that does not fit

- **WHEN** a verb's reply lacks a field the schema declares non-null, or the `entity` reply carries `kv_revision` 0
- **THEN** that root field is `null`, the rest of `data` stands, the error names its path, and no partial value is
  returned (`TestReplyNotFittingSchemaNamesPath`, `TestEntityZeroRevisionRefused`)

#### Scenario: A prefix page holding an invalid entity

- **WHEN** a `prefix` reply holds an entity that `graph.ValidateDecodedEntityStates` refuses
- **THEN** `data.entitiesByPrefix` is `null` with an error naming the path, HTTP 200 (`TestPrefixReplyValidated`)

### Requirement: Path answers name each edge as the graph holds it

`pathSearch` SHALL answer `entities` as `{id, depth}`, `truncated`, and `paths`, where `paths[k]` is the run of edges
from the start to `entities[k]` and `paths[0]` is empty; each step names the edge as the graph holds it. `direction`
SHALL be accepted in any letter case. `predicates` SHALL accept `[String]`, refusing a null item with HTTP 400.

#### Scenario: A path through an incoming edge

- **WHEN** the graph holds B -p-> A and a client asks `pathSearch` from A with `direction: "INCOMING"`, `maxDepth: 1`
- **THEN** `entities` is A at 0 and B at 1, and `paths` is `[[], [{from: B, predicate: p, to: A}]]`
  (`TestPathsFollowEdgesBack`, `TestDirectionIsCaseInsensitive`)

### Requirement: Refusals keep their class and code

A classified refusal SHALL answer HTTP 200 with the root field `null` and `errors[0].extensions` carrying `class` and
`code` (ADR-060), and none of the responder's text when its code is `internal` or it has class `fatal` and no code. A
request with no responder SHALL answer HTTP 500 with a transient error naming the subject. A request past
`query_timeout_ms` SHALL answer HTTP 504, a method other than POST 405, a query of over 250 tokens 400. All but
the 405 hold within `max_response_bytes`.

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

- **WHEN** a client posts a query of 251 tokens, comments counted
- **THEN** the answer is HTTP 400 with an `errors` entry naming 250, no `data`, and no request reaches NATS
- **AND** a query of exactly 250 tokens is served (`TestQueryTokenLimit`)

#### Scenario: A timeout over the answer limit

- **WHEN** a request passes `query_timeout_ms` and its answer is larger than `max_response_bytes`
- **THEN** the answer is HTTP 400 naming `max_response_bytes`, not 504 (`TestResponseLimitStatus`)

### Requirement: Requests are served only while running

The gateway SHALL answer HTTP 503 to every request before `Start` and once `Stop` begins, admitting requests through
`internal/httpadmission.Requests`. `Stop` SHALL return once no admitted request is running, or once its context ends,
with that error.

#### Scenario: A request in flight at Stop

- **WHEN** a request is waiting on its verb and `Stop` is called
- **THEN** `Stop` returns after that request has answered, and a later request gets 503
  (`TestStopWaitsForInFlightRequest`, `TestRefusedOutsideStartStop`)

### Requirement: Configuration is strict and read

The gateway SHALL accept `ports`, with exactly one required `graph_queries` NATS-request output on `graph.query.*`,
interface `graph.query v1`, `query_timeout_ms` (default 60000), `max_request_bytes` (default 1048576) and
`max_response_bytes` (default 16777216). It SHALL refuse at construction any other key, naming it, any other port, and
a negative value of any of the three numbers. It SHALL be mounted at `/<instance>/graphql` by the service manager.

#### Scenario: A pin key

- **WHEN** a config holds `enable_playground`
- **THEN** construction fails naming `enable_playground` (`TestConfigRefusesRemovedKeys`)

#### Scenario: The timeout is read

- **WHEN** `query_timeout_ms` is 50 and the verb never answers
- **THEN** the answer is HTTP 504 (`TestQueryTimeoutIsRead`)

#### Scenario: The body limit is read

- **WHEN** `max_request_bytes` is omitted or `0`
- **THEN** the limit is 1048576 bytes
- **AND** `-1`, `1.5` and `"1MiB"` fail construction, naming `max_request_bytes` (`TestConfigBodyLimitDefaultAndRange`)

#### Scenario: The answer limit is read

- **WHEN** `max_response_bytes` is omitted or `0`
- **THEN** the limit is 16777216 bytes
- **AND** `-1`, `1.5` and `"16MiB"` fail construction, naming `max_response_bytes`
  (`TestConfigResponseLimitDefaultAndRange`)

### Requirement: An answer counts the damaged entities its replies left out

When a root field's reply carries `damaged_entities` above 0, the answer SHALL carry top-level
`extensions.damagedEntities`, the largest such count among the request's root fields, and SHALL carry no such key
otherwise. No root field's selected fields change. The size refusal carries no such key.

#### Scenario: One root field over a reply with a count

- **WHEN** a client asks `pathSearch` and graph-query's reply carries `damaged_entities` 1
- **THEN** the answer carries `extensions.damagedEntities` 1 and `data.pathSearch` holds exactly the selected fields
  (`TestAnswerCarriesDamagedCount`)

### Requirement: An answer has a size limit

The gateway SHALL answer the size refusal to a request whose answer would be larger than `max_response_bytes`: HTTP
400, no `data` or `extensions`, and one `errors` entry naming the key and its value. The size is the bytes of the body
that would be sent, errors in their final form, or of the error alone when an argument is refused. This covers every
answer to a body read as one JSON object, and no 503, 405, 413 or 400 for any other body.

#### Scenario: One byte over the limit

- **WHEN** a client asks for an answer one byte larger than `max_response_bytes`
- **THEN** the answer is HTTP 400 with one `errors` entry naming `max_response_bytes`, and no `data`
- **AND** the same query is answered when the limit is one byte higher (`TestResponseLimit`)

#### Scenario: A list of errors over the limit

- **WHEN** a query fails validation, and its errors, encoded with their locations, are one byte larger than
  `max_response_bytes`
- **THEN** the answer is the size refusal
- **AND** the whole list is answered when the limit is one byte higher (`TestErrorListLimit`)

#### Scenario: An argument refused beside a long alias

- **WHEN** a query names `__typename` with a long alias before `pathSearch` with a null item in `predicates`, and the
  limit is above the size of the error alone and below that of the alias
- **THEN** the answer is HTTP 400 naming `predicates` (`TestResponseLimitArgumentRefusal`)

#### Scenario: A very small limit

- **WHEN** `max_response_bytes` is 1
- **THEN** a method other than POST answers 405, a body over `max_request_bytes` 413, and a body that is not JSON 400
  naming the body, as at any limit
- **AND** a request past `query_timeout_ms` answers the size refusal and counts one error in the component's health
  (`TestResponseLimitStatus`)

### Requirement: Building an answer stops at the size limit

The gateway SHALL stop building an answer, or the list of errors of a refused query, at the first part that would pass
`max_response_bytes`, and answer the size refusal. A value that does not fit the schema and comes before that part makes
its root field `null`, and what was built of the field is not counted. The size refusal SHALL NOT count as an error in
the component's health; a request that got no answer from the graph SHALL still count once.

#### Scenario: A long alias repeated for every triple

- **WHEN** a query of 250 tokens or fewer names one field with an alias of 20,000 characters, on an entity whose
  answer would be 100 MB
- **THEN** the answer is HTTP 400, and the memory allocated does not grow with the size the answer would have had
  (`TestResponseLimitStopsWork`)

#### Scenario: A value that does not fit comes late

- **WHEN** the last item of a reply does not fit the schema
- **THEN** the root field is `null` with an error naming the path when the limit is above what comes before that item
- **AND** the answer is the size refusal when the limit is below it (`TestResponseLimitLateMisfit`)
