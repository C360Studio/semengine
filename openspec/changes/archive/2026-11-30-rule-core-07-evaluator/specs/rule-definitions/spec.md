# rule-definitions Specification

## MODIFIED Requirements

### Requirement: Load refuses a condition its path can never fill

An expression rule with no `entity.pattern` runs on messages: `Load` SHALL refuse it when a condition's or an action
`when`'s field starts with `$entity.` or a string value contains `$entity.`. One with an `entity.pattern` runs on
entities: `Load` SHALL refuse the same for `$message.`. The refusal names the rule, the source and the position
(`conditions[<i>]` or `<list>[<j>].when[<i>]`), enabled or not.

#### Scenario: An entity token in a message rule

- **WHEN** a rule with no `entity.pattern` has a condition whose value is `zone-$entity.id`
- **THEN** `Load` fails naming the rule, the source and `conditions[0]`

#### Scenario: A message field in an entity rule

- **WHEN** a disabled rule with an `entity.pattern` has a condition on `$message.x`
- **THEN** `Load` fails naming the rule, the source and `conditions[0]`

#### Scenario: A message field in an entity rule's action guard

- **WHEN** a rule with an `entity.pattern` has an on_enter action whose `when` reads `$message.x`
- **THEN** `Load` fails naming the rule, the source and `on_enter[0].when[0]`
- **AND** the test that verifies this is `TestLoadRefuses`

## ADDED Requirements

### Requirement: Load refuses a guard on a state field no evaluation fills

A guard is given only `$state.iteration` and `$state.max_iterations`. `Load` SHALL refuse an action `when` whose field
starts with `$state.` and is neither, naming the rule, the source and the position `<list>[<j>].when[<i>]`, for every
rule type, enabled or not.

#### Scenario: A guard on the last transition

- **WHEN** a rule's first while_true action has a `when` whose second guard reads `$state.last_transition`
- **THEN** `Load` fails naming the rule, the source and `while_true[0].when[1]`
- **AND** the test that verifies this is `TestLoadRefuses`
