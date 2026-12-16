# Spec delta: graph-transport-boundary

## MODIFIED Requirements

### Requirement: One strict query request decoder

`graph.DecodeQueryRequest` SHALL decode a request into the given value and SHALL refuse, with class invalid and code
`invalid_request` naming what it refused: a key the value's type does not define, malformed JSON, and data after the
JSON object. graph-lexical's `search` and graph-embedding's `search` and `similar` SHALL refuse requests as it does.

#### Scenario: An unknown key

- **WHEN** `DecodeQueryRequest` decodes `{"query":"x","min_revison":3}` into a `LexicalSearchRequest`
- **THEN** it returns class invalid, code `invalid_request`, naming `min_revison`
- **AND** the tests that verify this are `TestDecodeQueryRequest` and graph-embedding's `TestHandlersDecodeStrictly`

## ADDED Requirements

### Requirement: graph-index and graph-ingest decode requests strictly

Every verb `graph.QueryVerbs()` declares with responder `graph-index` or `graph-ingest` SHALL refuse a request as
`graph.DecodeQueryRequest` does, before any read. A `predicateList` request with no body SHALL still list every
predicate.

#### Scenario: An unknown key on any of their verbs

- **WHEN** an otherwise valid request on any verb of either responder also holds `min_revison`, or is followed by a
  second JSON value
- **THEN** it is refused class invalid, code `invalid_request`, naming the key or the trailing data
- **AND** the test that verifies this is `TestQueryRequestsDecodeStrictly` in each package

#### Scenario: A predicate list with no body

- **WHEN** a `predicateList` request has no body
- **THEN** it lists every predicate, as `{}` does
- **AND** the test that verifies this is `TestPredicateListEmptyBodyListsAll`

### Requirement: Authority reads accept and ignore `min_revision`

graph-ingest's `entity`, `batch`, `prefix` and `prefixIDs` SHALL accept `min_revision` and SHALL ignore it: they read
the authority, which has no index to catch up. `appliedSequence` SHALL refuse it as an unknown key.

#### Scenario: A revision no write has reached

- **WHEN** a request on `graph.query.entity`, `batch`, `prefix` or `prefixIDs` names a `min_revision` above every write
- **THEN** it is answered as the same request without `min_revision` is
- **AND** the test that verifies this is `TestAuthorityReadsIgnoreMinRevision`
