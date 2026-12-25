# rule-definitions Specification

## MODIFIED Requirements

### Requirement: Load returns a checked rule or refuses it

`Load` SHALL return a rule only when every condition and every action `when` has compiled and every action has passed
the check of its type's handler in the handler set given to `Load`. Otherwise it SHALL return an error classified
invalid that names the rule ID, the source (a file path, `inline_rules[<index>]`, or `rules.<pack_id>.<id>`), the
position (such as `on_enter[1].when[0]`) and the cause. A disabled rule SHALL be checked the same way. Nothing SHALL
skip a refused rule and continue.

#### Scenario: An unregistered action type is refused at load

- **WHEN** a rule's `on_enter[0]` has a type that is not in the handler set given to `Load`
- **THEN** `Load` fails naming the type, the rule, the source and `on_enter[0]`

#### Scenario: Rule-level checks

- **WHEN** a rule has a dotted ID, a negative `fire_every_n_events`, a condition on an undeclared or rule-opaque
  predicate, a refused regex pattern, or `rerun_on_recovery` with neither `on_enter` nor `on_recovery`
- **THEN** `Load` fails naming the rule, the source and the cause, whether the rule is enabled or not

#### Scenario: A condition that nothing fills is refused

- **WHEN** a rule condition reads a `$state.` field, or a condition or action `when` reads an `$entity.lifecycle.`
  field other than `phase`, `terminal` and `workflow`
- **THEN** `Load` fails naming the rule, the source, the position and the field, whether the rule is enabled or not

#### Scenario: Lifecycle fields need a lifecycle manager

- **GIVEN** an otherwise valid expression rule with an `entity.pattern` whose condition or action `when` reads
  `$entity.lifecycle.phase`
- **WHEN** the handler set has lifecycle actions off
- **THEN** `Load` fails naming the rule, the source, the position and the missing lifecycle manager
- **AND** with lifecycle actions on, the same rule loads

#### Scenario: An enabled cron rule loads

- **WHEN** an enabled rule has `type: "cron"`, a schedule the parser accepts and one action
- **THEN** `Load` returns it

#### Scenario: A disabled cron rule gets the common checks

- **WHEN** a disabled rule has `type: "cron"`, a schedule the parser accepts and one action, and passes the checks
  every rule gets
- **THEN** `Load` returns it

#### Scenario: A core-only pack loads with no product handler

- **WHEN** semboids' zone-steering rules are loaded with the set `NewHandlers` builds from no product handlers
- **THEN** every rule loads
