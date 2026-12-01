# Delta: rule-definitions

## ADDED Requirements

### Requirement: Load returns a checked rule or refuses it

`Load` SHALL return a rule only when every condition and every action `when` has compiled and every action has passed
the check of its type's handler in the handler set given to `Load`. Otherwise it SHALL return an error classified
invalid that names the rule ID, the source (a file path, `inline_rules[<index>]`, or `rules.<id>@<revision>`), the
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

### Requirement: A rule carries only what its type can use

`Load` SHALL refuse, naming the rule, the source and the field, enabled or not: a cron rule with no `schedule`, a
`schedule` the parser refuses, no action, or any of `conditions`, `on_enter`, `on_exit`, `while_true`, `on_recovery`,
`rerun_on_recovery`, `max_iterations`, `entity.pattern`, or a `logic` of `or`; and an expression rule with a `schedule`
or an `actions` list.

#### Scenario: A cron rule with a condition

- **WHEN** a disabled cron rule has a condition
- **THEN** `Load` fails naming the rule, the source and `conditions`
- **AND** the test that verifies this is `TestLoadCronRule`

#### Scenario: A six-field schedule

- **WHEN** a cron rule's schedule is `0 0 9 * * *`
- **THEN** `Load` fails naming the rule, the source and `schedule`

#### Scenario: Actions on an expression rule

- **WHEN** an expression rule has an `actions` list
- **THEN** `Load` fails naming the rule, the source and `actions`, whose actions would never run
- **AND** the test that verifies this is `TestExpressionRuleRefusesCronFields`

### Requirement: A cron action's guard reads only what a tick fills

`Load` SHALL refuse a cron rule whose action `when` has a field starting with, or a string value containing,
`$entity.`, `$message.`, `$prev.` or `$state.`, naming the rule, the source and `actions[<j>].when[<i>]`, enabled or
not: a tick has no entity, no message and no match state.

#### Scenario: An entity field in a cron guard

- **WHEN** a cron rule's first action has a `when` on `$entity.id`
- **THEN** `Load` fails naming the rule, the source and `actions[0].when[0]`
- **AND** the test that verifies this is `TestCronWhenPathCheck`

### Requirement: A cron schedule has one parser

A cron rule's `schedule` SHALL be parsed as the five-field form (minute, hour, day of month, month, day of week) or
one of the descriptors `@yearly`, `@annually`, `@monthly`, `@weekly`, `@daily`, `@midnight`, `@hourly` and
`@every <duration>`, either with an optional `TZ=` or `CRON_TZ=` prefix naming a time zone. A schedule with no prefix
SHALL run in the processor's local time zone, and the rule documentation SHALL say so.

#### Scenario: Accepted forms

- **WHEN** cron rules are loaded with the schedules `0 9 * * *`, `@daily`, `@every 90m`, `0 9 * * MON-FRI` and
  `CRON_TZ=Asia/Tokyo 0 9 * * *`
- **THEN** each loads, and after 08:00 UTC the last is next due at 00:00 UTC the following day
- **AND** the test that verifies this is `TestLoadCronRule`

## REMOVED Requirements

### Requirement: Load returns a ready rule or refuses it

**Reason**: Its scenario "An enabled cron rule is refused until timers exist" is no longer true: enabled cron rules
load and fire. OpenSpec's archive refuses a modified requirement that drops a scenario, so the requirement is re-added
above as "Load returns a checked rule or refuses it", with the same text and "An enabled cron rule loads" in place of
that scenario.

**Migration**: None. A pack with an enabled cron rule, refused before, now loads.
