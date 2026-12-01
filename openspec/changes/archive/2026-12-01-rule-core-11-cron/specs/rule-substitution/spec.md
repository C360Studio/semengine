# Delta: rule-substitution

## ADDED Requirements

### Requirement: Schedule names read the tick

A context built for a cron tick SHALL resolve `$schedule.id` to the rule's ID, `$schedule.spec` to its schedule as
written, and `$schedule.last_fired_at` to the time of the rule's last tick that attempted an action, as RFC 3339 in
UTC, or to the empty string before the first. A context built for any other evaluation SHALL leave each `$schedule.`
name as written and report it.

#### Scenario: The first and a later tick

- **WHEN** the template is `[$schedule.id] [$schedule.last_fired_at]` for rule `pulse`, once with no fired time and
  once with a fired time of 2026-11-30 09:00 in New York
- **THEN** the results are `[pulse] []` and `[pulse] [2026-11-30T14:00:00Z]`
- **AND** the test that verifies this is `TestScheduleSubstitution`
