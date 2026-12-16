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

### Requirement: Configured analysis adds the findings that need a setting

`composition.AnalyzeConfigured(declarations, streams, components)` SHALL return `Analyze`'s result for the declarations
and streams, with the `missing_responder` findings added and the status and order derived from all of them. `Validate` SHALL
report its result. `Analyze` SHALL report no `missing_responder`, having no settings to read.

#### Scenario: Boot and offline agree

- **WHEN** one configuration with a missing responder is judged by `Validate` and boots a component manager
- **THEN** both report the same warnings, and construction succeeds (`TestBootWarnsOfMissingResponder`)

#### Scenario: The graph cannot be built

- **WHEN** a composition with a missing responder also has two writers to one KV bucket
- **THEN** the result carries the `missing_responder` beside the `connection_pattern_error`, and its status is `errors`
  (`TestAnalyzeConfiguredWhenTheGraphCannotBeBuilt`)

### Requirement: A graph-query key with no responder is a warning finding

For each declared graph-query instance, configured analysis SHALL yield one `missing_responder` warning, on that
instance, for each of `embedding_enabled`, `spatial_enabled` and `temporal_enabled` that is true in that instance's
configuration while no declaration has the factory that answers it: graph-embedding, graph-index-spatial and
graph-index-temporal. The message SHALL name the instance, the key and the factory. A key that is absent or null SHALL
read false.

#### Scenario: Each key with and without its component

- **WHEN** graph-query is composed with each combination of the three keys, beside each combination of the three
  components
- **THEN** there is one `missing_responder` for each key that is true while its component is absent, naming that key and
  that factory, and none otherwise (`TestValidateReportsMissingResponder`)

#### Scenario: Keys left out or null

- **WHEN** the three keys are absent, or null, and none of the three components is configured
- **THEN** the result carries no `missing_responder` (`TestValidateMissingResponderEdges`)

#### Scenario: A disabled or refused responder

- **WHEN** `spatial_enabled` is true and the graph-index-spatial entry has `enabled` false, or a configuration its
  factory refuses
- **THEN** the result carries one `missing_responder` naming `spatial_enabled` (`TestValidateMissingResponderEdges`)

#### Scenario: A renamed responder

- **WHEN** `spatial_enabled` is true and graph-index-spatial runs under the instance name `places`
- **THEN** the result carries no `missing_responder` (`TestValidateMissingResponderEdges`)

#### Scenario: Every enable key graph-query has

- **WHEN** each key of graph-query's registered schema that ends in `_enabled` is set true alone, with no responder
- **THEN** the result carries one `missing_responder` naming that key (`TestEveryGraphQueryEnableKeyIsChecked`)
