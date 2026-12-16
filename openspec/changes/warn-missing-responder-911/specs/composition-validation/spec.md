# composition-validation delta

## MODIFIED Requirements

### Requirement: Finding types are a closed list

`type` SHALL be one of the exported constants `config_invalid`, `unknown_component`, `component_type_mismatch`,
`component_config_invalid`, `port_declaration_error`, `exclusive_resource_conflict`, `connection_pattern_error`,
`stream_requirement`, `disconnected_node`, `orphaned_port`, `interface_mismatch`, `missing_interface`,
`empty_composition`, `reserved_subject_capture`, `malformed_subject`, `request_subject_conflict` and
`missing_responder`.

#### Scenario: The vocabulary is closed

- **WHEN** compositions exhibiting each condition are validated
- **THEN** every emitted `type` is one of the seventeen constants and each constant is emitted by at least one case
  (`TestValidateFindingsVocabularyIsClosed`)

### Requirement: Finding severity is fixed per type

Severity SHALL be warning for `disconnected_node`, `missing_interface`, `empty_composition`, `missing_responder` and for
every `orphaned_port` except a required stream input with no publisher. Severity SHALL be error for every other type.

#### Scenario: Warning and error types

- **WHEN** a `disconnected_node`, a `missing_interface`, an `empty_composition`, a `missing_responder`, an
  `orphaned_port` that is not a required stream input without a publisher, a required stream input with no publisher,
  and a `stream_requirement` are each reported
- **THEN** the first five are warnings and the last two are errors

## ADDED Requirements

### Requirement: An enabled key with no responder is a warning finding

For each responder a component's declaration says its configuration turns on, `Analyze` SHALL yield one
`missing_responder` warning, on that component, when no declaration in the composition has that responder's factory
identity. The message SHALL name the instance, the configuration key and the missing factory. An instance of the factory
under any instance name SHALL satisfy the key.

#### Scenario: The graph cannot be built

- **WHEN** a composition with a missing responder also has two writers to one KV bucket
- **THEN** the result carries the `missing_responder` beside the `connection_pattern_error`
  (`TestAnalyzeReportsMissingResponderWhenTheGraphCannotBeBuilt`)

#### Scenario: A responder in another process

- **WHEN** graph-embedding runs in another process and this composition sets `embedding_enabled` true
- **THEN** the warning is reported: the check sees one composition (`TestValidateReportsMissingResponder`)

#### Scenario: Each graph-query enable key

- **WHEN** graph-query is composed with each combination of `embedding_enabled`, `spatial_enabled` and
  `temporal_enabled`, beside each combination of graph-embedding, graph-index-spatial and graph-index-temporal
- **THEN** there is one `missing_responder` for each key that is true while its component is absent, naming that key and
  that factory, and none otherwise (`TestValidateReportsMissingResponder`)

#### Scenario: A disabled responder

- **WHEN** `spatial_enabled` is true and the graph-index-spatial entry has `enabled` false
- **THEN** the result carries one `missing_responder` naming `spatial_enabled`
  (`TestValidateReportsDisabledResponder`)

#### Scenario: Boot goes on

- **WHEN** the component manager boots a composition whose only findings include a `missing_responder`
- **THEN** construction succeeds and the kept result carries the warning (`TestBootWarnsOfMissingResponder`)
