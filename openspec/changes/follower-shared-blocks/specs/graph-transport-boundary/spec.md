# Delta: graph-transport-boundary

## ADDED Requirements

### Requirement: One strict query request decoder

`graph.DecodeQueryRequest` SHALL decode a request into the given value and SHALL refuse, with class invalid and code
`invalid_request` naming what it refused: a key the value's type does not define, malformed JSON, and data after the
JSON object. graph-lexical's `search` and graph-embedding's `search` and `similar` SHALL refuse requests as it does.

#### Scenario: An unknown key

- **WHEN** `DecodeQueryRequest` decodes `{"query":"x","min_revison":3}` into a `LexicalSearchRequest`
- **THEN** it returns class invalid, code `invalid_request`, naming `min_revison`
- **AND** the tests that verify this are `TestDecodeQueryRequest` and graph-embedding's `TestHandlersDecodeStrictly`
