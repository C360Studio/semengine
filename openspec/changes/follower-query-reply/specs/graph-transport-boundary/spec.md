# Delta: graph-transport-boundary

## ADDED Requirements

### Requirement: One refusal for a bad query request

`graph.InvalidQueryRequest` SHALL return the given error with class invalid, code `invalid_request` and the message
"invalid request: " followed by it, keeping it in the chain. `graph.DecodeQueryRequest` SHALL refuse through it, and
it SHALL replace the local `invalidRequest` of graph-index, graph-lexical and graph-embedding; graph-index's
`invalidPredicateQuery` ("invalid predicate query: ") stays its own.

#### Scenario: Class, code and message of a bad request

- **WHEN** `InvalidQueryRequest` is called with an error E
- **THEN** the result is class invalid, code `invalid_request`, message "invalid request: E", and `errors.Is` finds E
- **AND** the test that verifies this is `TestQueryRefusals`

### Requirement: One refusal for an internal query failure

`graph.InternalQueryError` SHALL return the given error with class transient, code `internal` and the message
"internal error: " followed by it, keeping it in the chain. It SHALL replace the local `internalError` of
graph-index, graph-lexical and graph-embedding.

#### Scenario: Class, code and message of an internal failure

- **WHEN** `InternalQueryError` is called with an error E
- **THEN** the result is class transient, code `internal`, message "internal error: E", and `errors.Is` finds E
- **AND** the test that verifies this is `TestQueryRefusals`
