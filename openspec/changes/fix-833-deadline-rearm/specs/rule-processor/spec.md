# Delta: rule-processor

## MODIFIED Requirements

### Requirement: Saved records outlive a reload

An apply SHALL write and delete no `RULE_STATE` record, fire no exits and replay no entities; it SHALL read records
only through the deadline re-arm sweep ("A deadline rule that becomes live re-arms its pending deadlines"), which runs
after the switch. A rule's records, a cron rule's schedule record included, SHALL be used again under its ID after an
edit, a removal or a re-add; an action whose cap key changed SHALL start a new count.

#### Scenario: Remove and re-add

- **WHEN** an entity rule that has fired for an entity is removed, then added again
- **THEN** its cooldown from the earlier firing still holds for that entity
- **AND** the test that verifies this is `TestReloadKeepsRecords`

## ADDED Requirements

### Requirement: A deadline rule that becomes live re-arms its pending deadlines

When an enabled entity rule with a deadline becomes live, at `Start` or by an apply, the processor SHALL, in the
background and on each entity's lane, read the rule's records and publish again the timer of each matching record with
a pending deadline: the record's own revision and due time, scheduled at the due time or one second from now,
whichever is later. The sweep SHALL evaluate no rule and write no record, and SHALL run no action.

#### Scenario: Re-enabled after a dropped firing

- **WHEN** an entity enters a rule with a deadline, the rule is disabled by an apply, the timer falls due and is
  settled stale, and the rule is enabled again while the entity still matches
- **THEN** `on_deadline` runs once for that entity
- **AND** the test that verifies this is `TestDeadlineReenabled`

#### Scenario: Re-enabled after the entity left

- **WHEN** the same happens but the entity left the condition before the rule was enabled again
- **THEN** nothing runs
- **AND** the test that verifies this is `TestDeadlineReenabled`

#### Scenario: Re-enabled across a restart

- **WHEN** the rule is disabled, its timer falls due and is settled stale, and the pack restarts with the rule enabled
- **THEN** `on_deadline` runs once for that entity
- **AND** the test that verifies this is `TestDeadlineRestartReenabled`

#### Scenario: A pending timer swept again

- **WHEN** a pack starts while a pending deadline's timer is still in the future
- **THEN** `on_deadline` runs once, at its due time, from the normal firing path, and the record is unchanged until
  that firing saves it
- **AND** the test that verifies this is `TestDeadlineSweepPending`

### Requirement: A failed re-arm is retried, then declared

A transient failure to list, read or re-arm a record in the re-arm sweep SHALL be retried three times, then logged and
counted as a failure of the deadline input. The sweep SHALL go on with the next record and SHALL end at `Stop`.

#### Scenario: A record that cannot be read

- **WHEN** a record's read fails transiently on every attempt during the sweep
- **THEN** the failure is logged naming the rule and entity and counted once, and the next record is re-armed
- **AND** the test that verifies this is `TestDeadlineSweepFailure`
