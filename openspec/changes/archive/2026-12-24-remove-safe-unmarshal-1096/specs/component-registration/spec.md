# Delta: component-registration

## MODIFIED Requirements

### Requirement: The configuration check reads the whole input

`component.ValidateFactoryConfig`, which `Registry.CreateComponent` and `Registry.Declare` call, SHALL refuse with an
invalid-class error a configuration in which anything other than whitespace follows the first JSON value.

#### Scenario: A configuration object pasted twice

- **WHEN** a component is created from the configuration `{} {"s":"x"}`
- **THEN** creation fails with an invalid-class error, and the factory is never called

### Requirement: Components refuse a top-level key in another letter case

graph-lexical, graph-index, graph-embedding, graph-index-spatial, graph-index-temporal, graph-clustering, graph-query,
graph-ingest, graph-gateway, the object store, the websocket output and the rule processor SHALL refuse, at construction
and at port declaration, a configuration key that matches one of their ordinary fields only in letter case, within the
boundary `DecodeConfig` checks, with an invalid-class error naming both spellings.

#### Scenario: A component refuses a key in another letter case

- **WHEN** graph-index is constructed, or its ports declared, from `{"Workers": 2}`
- **THEN** both fail with an invalid-class error naming `Workers` and `workers`
- **AND** the tests that verify this are `TestConfigRefusesKeyInAnotherCase` in graph-lexical, graph-index,
  graph-embedding, graph-index-spatial, graph-index-temporal, graph-clustering, graph-query, graph-ingest,
  graph-gateway, objectstore, websocket and rule

## REMOVED Requirements

### Requirement: SafeUnmarshal refuses a nil target

**Reason**: `SafeUnmarshal` is removed. "DecodeConfig decodes a configuration strictly" holds the same refusal.

**Migration**: call `component.DecodeConfig`.

### Requirement: SafeUnmarshal refuses a key the target does not define

**Reason**: `SafeUnmarshal` is removed. "DecodeConfig decodes a configuration strictly" holds the same refusal.

**Migration**: call `component.DecodeConfig`, fill in defaults, then call the configuration's own `Validate`.
