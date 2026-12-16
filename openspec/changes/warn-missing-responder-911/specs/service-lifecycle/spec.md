# service-lifecycle delta

## MODIFIED Requirements

### Requirement: An error finding in the boot composition refuses construction

`NewComponentManager` SHALL run `composition.AnalyzeConfigured` over the admitted declarations, the configuration's
explicit streams and its components, log every finding, keep the result, and refuse construction when any finding has
error severity, naming each; then it SHALL seal the component registry.

#### Scenario: An error finding refuses construction

- **WHEN** the boot composition has a finding of error severity
- **THEN** `NewComponentManager` returns an error naming the finding, and nothing is started
- **AND** the test that verifies this is `TestComponentManagerRefusesBootOnErrorFinding`

#### Scenario: A warning finding does not

- **WHEN** the boot composition's findings are all warnings, a `missing_responder` among them
- **THEN** `NewComponentManager` succeeds and keeps the warnings
- **AND** the test that verifies this is `TestBootWarnsOfMissingResponder`
