# Delta: rule-firing

## ADDED Requirements

### Requirement: An entry arms its deadline before its actions

When a rule with a deadline records an entity's entry, the processor SHALL arm one timer that falls due at the
record's `DeadlineDue`, never earlier, before any `on_enter` action runs. A failed arm SHALL run no action and save
nothing, as a transient failure. No timer SHALL be deleted to cancel a deadline.

#### Scenario: A failed arm

- **WHEN** publishing an entry's timer fails
- **THEN** no `on_enter` action runs and no record is saved
- **AND** the test that verifies this is `TestDeadlineArmFailure`

### Requirement: A deadline runs once while the entry still holds

When a timer fires, the processor SHALL run the rule's `on_deadline` list only if the stored record matches and holds
that firing's due time, and SHALL then save the record with `DeadlineDue` cleared. Every other firing SHALL run
nothing and be counted as stale.

#### Scenario: The condition holds

- **WHEN** an entity enters a rule with `deadline` `1s` and still matches when the timer fires
- **THEN** `on_deadline` runs once and the record's `DeadlineDue` is zero
- **AND** the test that verifies this is `TestDeadlineFires`

#### Scenario: Leaving cancels and entering again starts fresh

- **WHEN** the entity exits before the due time and enters again
- **THEN** the first firing runs nothing and is counted stale, and `on_deadline` runs once, at the second entry's due
  time
- **AND** the test that verifies this is `TestDeadlineReentry`

#### Scenario: A second copy of a firing

- **WHEN** a firing that ran `on_deadline` is delivered again
- **THEN** nothing runs and it is counted stale
- **AND** the test that verifies this is `TestDeadlineDuplicateFiring`

#### Scenario: Histories against a reference model

- **WHEN** generated histories of writes, recoveries, firings and duplicate firings run
- **THEN** `on_deadline` runs exactly when the reference model says the latest entry's deadline is due, unexited and
  unfired
- **AND** the test that verifies this is `TestDeadlineHistories`

### Requirement: The deadline list has the exit's gates

`on_deadline` SHALL pass no cooldown or every-N gate and SHALL NOT set `FiredAt`; each action's `when` and firing cap
SHALL apply.

#### Scenario: A capped deadline action

- **WHEN** an `on_deadline` action with `max_iterations` 1 has run once for an entity, and the entity's next deadline
  fires
- **THEN** that action is skipped at its cap and `FiredAt` is unchanged
- **AND** the test that verifies this is `TestDeadlineRecordStep`
