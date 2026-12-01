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

#### Scenario: An every schedule

- **WHEN** a cron rule's schedule is `@every 1h`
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

### Requirement: A cron schedule is checked against the server's grammar

`Load` SHALL accept a cron rule's `schedule` only in a form the NATS server's scheduler accepts once translated: five
fields (minute, hour, day of month, month, day of week), or six with seconds first, each of `*`, `?`, numbers, month
and day names, ranges, steps and lists within its bounds; or one of `@yearly`, `@annually`, `@monthly`, `@weekly`,
`@daily`, `@midnight`, `@hourly`. It SHALL refuse `@every` in any form.

#### Scenario: Accepted and refused forms

- **WHEN** cron rules are loaded with `0 9 * * *`, `@daily`, `*/10 * * * * *` and `0 9 * * mon`, and with
  `0 9 * * 7`, `0 9 L * *`, `@every 90m` and `@reboot`
- **THEN** the first four load and the last four are refused naming `schedule`
- **AND** the test that verifies this is `TestLoadCronRule`

#### Scenario: Load and the server agree

- **WHEN** a corpus of schedules is checked by `Load` and published, translated, to a NATS server, and a schedule
  fires
- **THEN** each is accepted by both or refused by both, except `@every 1h`, which the server accepts and `Load`
  refuses; and each fired tick's `Nats-Schedule-Next` time is the instant `Load`'s schedule computes after the one the
  tick stood for
- **AND** the test that verifies this is `TestScheduleCheckMatchesServer`

#### Scenario: Instants across daylight-saving changes

- **WHEN** the next instants are computed for `0 9 * * *` in UTC and in `America/New_York`, and for
  `CRON_TZ=America/New_York 30 2 * * *` across 2027-03-14 and `30 1 * * *` across 2027-11-07
- **THEN** they equal the instants worked out by hand: 2:30 is skipped on the day it does not exist, and 1:30 fires
  twice on the day it repeats
- **AND** the tests that verify this are `TestScheduleParse` and `TestScheduleNext`

### Requirement: A cron schedule runs in UTC unless it names a zone

An optional `CRON_TZ=` or `TZ=` prefix SHALL name a zone `time.LoadLocation` knows. A schedule with no prefix SHALL
run in UTC, whatever the host's zone. The rule documentation SHALL say so, with the example
`CRON_TZ=America/New_York 0 9 * * *` for a rule that wants local time.

#### Scenario: Zones

- **WHEN** cron rules are loaded with `CRON_TZ=Asia/Tokyo 0 9 * * *` and `CRON_TZ=Mars/Base 0 9 * * *`
- **THEN** the first loads and the second is refused naming `schedule`
- **AND** the test that verifies this is `TestLoadCronRule`

#### Scenario: No zone on a non-UTC host

- **WHEN** a schedule `0 9 * * *` with no prefix is published by a processor whose host zone is `America/New_York`
- **THEN** the schedule is published with no zone header, and its next instant computed for 2027-01-15 is 09:00 UTC
- **AND** the test that verifies this is `TestScheduleHeaders`

## REMOVED Requirements

### Requirement: Load returns a ready rule or refuses it

**Reason**: Its scenario "An enabled cron rule is refused until timers exist" is no longer true: enabled cron rules
load and fire. OpenSpec's archive refuses a modified requirement that drops a scenario, so the requirement is re-added
above as "Load returns a checked rule or refuses it", with the same text and "An enabled cron rule loads" in place of
that scenario.

**Migration**: None. A pack with an enabled cron rule, refused before, now loads.
