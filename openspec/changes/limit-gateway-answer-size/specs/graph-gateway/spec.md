# graph-gateway Delta

## ADDED Requirements

### Requirement: An answer has a size limit

The gateway SHALL refuse, with HTTP 400, no `data` and one `errors` entry naming `max_response_bytes` and its value, a
request whose answer would be larger than `max_response_bytes`. The size is the bytes of the HTTP body, `errors` and
`extensions` included; the refusal itself is not counted. The gateway SHALL stop building the answer, or the list of
errors of a refused query, when it reaches the limit. An answer of exactly the limit SHALL be served.

#### Scenario: One byte over the limit

- **WHEN** a client asks for an answer one byte larger than `max_response_bytes`
- **THEN** the answer is HTTP 400 with one `errors` entry naming `max_response_bytes`, and no `data`
- **AND** the same query is answered when the limit is one byte higher (`TestResponseLimit`)

#### Scenario: A long alias repeated for every triple

- **WHEN** a query of 250 tokens or fewer names one field with an alias of 20,000 characters, on an entity whose
  answer would be 100 MB
- **THEN** the answer is HTTP 400, and the memory allocated does not grow with the size the answer would have had
  (`TestResponseLimitStopsWork`)

#### Scenario: A list of errors over the limit

- **WHEN** a query fails validation with a list of errors larger than `max_response_bytes`
- **THEN** the answer is HTTP 400 with one `errors` entry naming `max_response_bytes` (`TestErrorListLimit`)

## MODIFIED Requirements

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
