# Delta: composed-stack

## ADDED Requirements

### Requirement: A start loses no graph write of a rule

When graph-ingest and a rule processor start in one process, and graph-ingest answers requests within the limit of the
rule processor's wait, every entity that a graph-writing entity rule of the pack's set at its start matches SHALL hold
the rule's statement once the pack has dealt with the entities stored at the start and the inputs that were waiting for
it.

#### Scenario: Inputs waiting at a start

- **WHEN** entities the rule matches are published while the stack is down, and it starts
- **THEN** each of them holds the rule's statement (`TestSmoke_RuleWritesForInputsWaitingAtStart`)

#### Scenario: A new rule over stored entities

- **WHEN** a graph-writing rule is added to the configuration of a stack that stores matching entities, and it starts
- **THEN** each of them holds the rule's statement (`TestSmoke_NewRuleWritesForStoredEntities`)
