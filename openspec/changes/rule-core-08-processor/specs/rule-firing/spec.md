# rule-firing Specification

## MODIFIED Requirements

### Requirement: A capped action is reported

Each skip at the cap SHALL increase `semengine_rule_action_capped_total` and log a warning naming rule, cap key, key,
count and cap. With triple writes on and a key that is an entity ID, the first skip for a rule, cap key and entity
SHALL add one `rule.action.capped` statement naming the rule and cap key, and later skips none; else the warning SHALL
say why. The `vocabulary` package SHALL declare `rule.action.capped`, so no program declares it. A failed write SHALL
be logged, counted as a `cap_fact` failure and tried at the next skip.

#### Scenario: A second rule reacts

- **WHEN** an action is skipped at its cap for entity E and another rule matches `rule.action.capped` on E
- **THEN** the metric rose by one, E holds one such statement, and the other rule's on_enter runs
- **AND** the test that verifies this is `TestCapFactFiresSecondRule`

#### Scenario: Later skips add nothing

- **WHEN** the same action is skipped three more times for E, across a restart
- **THEN** the metric rose by three and E still holds one such statement
- **AND** the test that verifies this is `TestCapReported`

#### Scenario: The predicate is declared with no call

- **WHEN** a program imports `processor/rule` and declares no predicate
- **THEN** `vocabulary.RequireDeclaredPredicate("rule.action.capped")` returns nil
- **AND** the test that verifies this is `TestCapPredicateDeclared`

#### Scenario: An undeclared predicate

- **WHEN** the triple writer refuses the statement, as it refuses any predicate the vocabulary does not declare,
  and an action is skipped at its cap twice for E
- **THEN** each skip logs the refused write and increases `semengine_rule_action_failures_total` for `cap_fact`
- **AND** the test that verifies this is `TestCapReported`
