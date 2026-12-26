# graph-gateway Delta

## MODIFIED Requirements

### Requirement: Requests are parsed and validated against the schema

The gateway SHALL parse each request and validate it against its schema before sending any request. It SHALL refuse,
with HTTP 400 and an error naming the field or argument, a document that does not parse, an unknown field or argument,
a variable of the wrong type, more than one root field other than `__typename`, and `__schema` or `__type`. It SHALL
NOT choose an operation by searching the query text. A request body larger than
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

### Requirement: Configuration is strict and read

The gateway SHALL accept `ports`, with exactly one required `graph_queries` NATS-request output on `graph.query.*`,
interface `graph.query v1`, `query_timeout_ms` (default 60000) and `max_request_bytes` (default 1048576). It SHALL
refuse at construction any other key, naming it, any other port, and a negative value of either number. It SHALL be
mounted at `/<instance>/graphql` by the service manager.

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
