# Delta: graph-index

## MODIFIED Requirements

### Requirement: Inputs name the one source graph-index reads

graph-index SHALL have exactly one input port, a KV watch of every `ENTITY_STATES` key with no history, the one source
it reads. Construction and port declaration SHALL refuse any other input, a second such watch included, with an
invalid-configuration error naming the port (#424).

#### Scenario: An input graph-index does not read

- **WHEN** graph-index is constructed, or its ports declared, with an input that watches another bucket, filters keys,
  asks for history, or is not a KV watch, or with a second full watch of `ENTITY_STATES`
- **THEN** both fail with an invalid-configuration error naming the input port
- **AND** the test that verifies this is `TestConfigRefusesInputsTheFollowerDoesNotRead`
