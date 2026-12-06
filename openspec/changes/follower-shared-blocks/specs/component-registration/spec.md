# Delta: component-registration

## ADDED Requirements

### Requirement: DecodeConfig decodes a configuration strictly

`component.DecodeConfig` SHALL decode a nonempty configuration into a non-nil pointer target. It SHALL refuse, with
an invalid-class error and without panicking, a target that is nil or not a pointer, a key that matches a field only in
letter case, a key the target does not define, a value of the wrong type, and data after the first value. An empty
configuration SHALL leave the target as it is. It SHALL NOT run the security check or the target's `Validate`.

#### Scenario: A key the target does not define

- **WHEN** `DecodeConfig` decodes `{"prot":7}` into a struct whose only field is tagged `port`
- **THEN** it returns an invalid-class error naming `prot`
- **AND** the test that verifies this is `TestDecodeConfig`

#### Scenario: A key in another letter case

- **WHEN** `DecodeConfig` decodes `{"Port":7}` into a struct whose only field is tagged `port`
- **THEN** it returns an invalid-class error naming `Port` and `port`
- **AND** the test that verifies this is `TestDecodeConfig`

### Requirement: Follower components refuse a key in another letter case

graph-lexical, graph-index and graph-embedding SHALL refuse, at construction and at port declaration, a configuration
key that matches one of theirs only in letter case, with an invalid-class error naming both spellings.

#### Scenario: A component refuses a key in another letter case

- **WHEN** graph-index is constructed, or its ports declared, from `{"Workers": 2}`
- **THEN** both fail with an invalid-class error naming `Workers` and `workers`
- **AND** the tests that verify this are `TestConfigRefusesKeyInAnotherCase` in graph-lexical, graph-index and
  graph-embedding
