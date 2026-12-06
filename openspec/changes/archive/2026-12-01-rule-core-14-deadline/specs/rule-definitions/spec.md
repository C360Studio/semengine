# Delta: rule-definitions

## ADDED Requirements

### Requirement: A deadline is checked at load

A rule definition SHALL accept `deadline`, a Go duration, and `on_deadline`, an action list. `Load` SHALL refuse,
enabled or not, naming the rule, the source and the field, a `deadline` that does not parse or lies outside 1 s to
720 h, and either field without the other. `Load` SHALL check each `on_deadline` action as it checks an `on_enter`
action.

#### Scenario: A deadline loads

- **WHEN** an entity rule has `deadline` `10m` and one `on_deadline` action
- **THEN** `Load` returns the rule
- **AND** the test that verifies this is `TestLoadDeadline`

#### Scenario: A deadline out of range

- **WHEN** an entity rule's `deadline` is `500ms` or `721h`
- **THEN** `Load` fails naming the rule, the source and `deadline`
- **AND** the test that verifies this is `TestLoadDeadline`

### Requirement: A deadline goes only where every entry is recorded

`Load` SHALL refuse, enabled or not, naming the rule, the source and `deadline` or `on_deadline`: either field on a
cron rule or on a rule with no `entity.pattern`, and a `deadline` on a rule with a `cooldown` or a
`fire_every_n_events` above 1.

#### Scenario: A deadline with a cooldown

- **WHEN** a disabled entity rule has `deadline` `10m`, an `on_deadline` action and `cooldown` `1m`
- **THEN** `Load` fails naming the rule, the source and `deadline`
- **AND** the test that verifies this is `TestLoadDeadline`

#### Scenario: A deadline on a message rule

- **WHEN** a rule with no `entity.pattern` has a `deadline` and an `on_deadline` action
- **THEN** `Load` fails naming the rule, the source and `deadline`
- **AND** the test that verifies this is `TestLoadDeadline`
