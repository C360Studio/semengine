# Delta: rule-firing

## ADDED Requirements

### Requirement: An entry arms its deadline before its actions

When a rule with a deadline records an entity's entry, the processor SHALL publish one schedule whose body carries the
entering entity revision and the unrounded due time, before any entry action runs. Only the time sent to the server
SHALL be rounded up to a whole second. A failed publish SHALL run no action and save nothing, as a transient failure.
No timer SHALL be deleted to cancel a deadline.

#### Scenario: A failed arm

- **WHEN** publishing an entry's timer fails
- **THEN** no `on_enter` action runs and no record is saved
- **AND** the test that verifies this is `TestDeadlineArmFailure`

### Requirement: A deadline runs once while the entry still holds

For a firing that passes the rule-processor eligibility and revision checks, the processor SHALL run the selected rule's
`on_deadline` list and then save the record with its pending deadline cleared. A duplicate delivered after that save
SHALL settle stale. A delivery waiting for entity catch-up SHALL leave the pending deadline intact.

#### Scenario: The condition holds

- **WHEN** an entity enters a rule with `deadline` `1s` and still matches when the timer fires
- **THEN** `on_deadline` runs once and the record has no pending deadline
- **AND** the test that verifies this is `TestDeadlineFires`

#### Scenario: Leaving cancels and entering again starts fresh

- **WHEN** the entity exits before the due time and enters again, and the first entry's firing is injected
- **THEN** the injected firing runs nothing and is counted stale, and `on_deadline` runs once, at the second entry's
  due time
- **AND** the test that verifies this is `TestDeadlineReentry`

#### Scenario: Re-entry with the same due time

- **WHEN** an entity re-enters with a due time equal to its prior entry's, and the prior entry's firing is delivered
  first
- **THEN** that firing runs nothing and the new entry stays pending
- **AND** the test that verifies this is `TestDeadlineHistories`

#### Scenario: A second copy of a firing

- **WHEN** a firing that ran `on_deadline` is delivered again
- **THEN** nothing runs and it is counted stale
- **AND** the test that verifies this is `TestDeadlineDuplicateFiring`

#### Scenario: Histories against a reference model

- **WHEN** generated histories of writes, recoveries, firings and duplicate firings run
- **THEN** for an eligible rule and successful reads, the observed outcome agrees with the reference model: a missing or
  nonmatching record or pending-pair mismatch is stale, an otherwise current firing waits while the entity revision is
  ahead, and a caught-up current firing runs once
- **AND** the test that verifies this is `TestDeadlineHistories`

### Requirement: The deadline list has the exit's gates

`on_deadline` SHALL pass no cooldown or every-N gate and SHALL NOT set `FiredAt`; each action's `when` and firing cap
SHALL apply.

#### Scenario: A capped deadline action

- **WHEN** an `on_deadline` action with `max_iterations` 1 has run once for an entity, and the entity's next deadline
  fires
- **THEN** that action is skipped at its cap and `FiredAt` is unchanged
- **AND** the test that verifies this is `TestDeadlineRecordStep`
