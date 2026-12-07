# Delta: component-registration

## ADDED Requirements

### Requirement: DecodeConfig decodes a configuration strictly

`component.DecodeConfig` SHALL decode a nonempty configuration into a non-nil pointer target, refusing with an
invalid-class error and without panicking a nil or non-pointer target, and the unknown keys, wrong types and trailing
data its strict decoder refuses. An empty configuration SHALL leave the target as it is. It SHALL NOT run the factory
security check or value validation.

#### Scenario: A key the target does not define

- **WHEN** `DecodeConfig` decodes `{"prot":7}` into a struct whose only field is tagged `port`
- **THEN** it returns an invalid-class error naming `prot`
- **AND** the test that verifies this is `TestDecodeConfig`

### Requirement: DecodeConfig refuses a case-only match on ordinary fields

`component.DecodeConfig` SHALL refuse, with an invalid-class error naming both spellings, a key that matches the JSON
name of an ordinary struct field, reached through struct fields, pointers and map values, only in letter case. It SHALL
NOT add a case check within slices or arrays, promoted embedded fields, or values that decode themselves, port
definitions included; those keep their decoder's behaviour.

#### Scenario: A key in another letter case

- **WHEN** `DecodeConfig` decodes `{"Port":7}` into a struct whose only field is tagged `port`
- **THEN** it returns an invalid-class error naming `Port` and `port`
- **AND** the test that verifies this is `TestDecodeConfig`

#### Scenario: A key inside a slice element

- **WHEN** `DecodeConfig` decodes `{"items":[{"Port":7}]}` into a struct whose `items` field is a slice of structs
  with a field tagged `port`
- **THEN** it does not refuse the key as a case mismatch
- **AND** the test that verifies this is `TestDecodeConfig`

### Requirement: Follower components refuse a top-level key in another letter case

graph-lexical, graph-index and graph-embedding SHALL refuse, at construction and at port declaration, a configuration
key that matches one of their ordinary fields only in letter case, within the boundary `DecodeConfig` checks, with an
invalid-class error naming both spellings.

#### Scenario: A component refuses a key in another letter case

- **WHEN** graph-index is constructed, or its ports declared, from `{"Workers": 2}`
- **THEN** both fail with an invalid-class error naming `Workers` and `workers`
- **AND** the tests that verify this are `TestConfigRefusesKeyInAnotherCase` in graph-lexical, graph-index and
  graph-embedding
