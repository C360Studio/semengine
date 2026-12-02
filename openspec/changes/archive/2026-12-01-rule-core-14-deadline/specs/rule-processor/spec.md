# Delta: rule-processor

## ADDED Requirements

### Requirement: A pack with an entity input starts its deadline input

At Start, every pack with an entity input SHALL ensure `RULE_DEADLINES` with subjects `rule-deadline.>`, scheduling
enabled, one message per subject, finite age and byte limits, and discard-old. It SHALL bind its durable consumer with
explicit acknowledgements, deliver-all and a filter for that pack's due subjects, including when the pack has no
deadline rules. Each delivery SHALL run on its entity's lane and settle by its JetStream outcome.

#### Scenario: The stream and the consumer

- **WHEN** a pack with an entity input starts on a server with no `RULE_DEADLINES` stream
- **THEN** the live stream has schedules allowed, one message per subject and finite bounds, the pack's consumer
  delivers all and is filtered on its own pack's firings, and a short schedule fires within retention
- **AND** the test that verifies this is `TestDeadlineStream`

#### Scenario: The first deadline rule arrives by apply

- **WHEN** a pack with an entity input starts with no deadline rules, then applies a rule with a deadline, and an
  entity enters it
- **THEN** that entry's deadline fires
- **AND** the test that verifies this is `TestDeadlineFirstRuleApplied`

### Requirement: The live deadline stream is verified at Start

`Start` SHALL verify that the live `RULE_DEADLINES` stream supports the declared subjects, scheduling and retention
settings before accepting work, and SHALL fail, naming the conflicting setting, if an existing stream cannot meet that
contract.

#### Scenario: A conflicting existing stream

- **WHEN** a `RULE_DEADLINES` stream already exists without `AllowMsgSchedules`
- **THEN** `Start` fails naming that setting
- **AND** the test that verifies this is `TestDeadlineStream`

### Requirement: A firing waits for the entity path

A firing SHALL be decided from one selected rule per delivery. A confirmed absent entity or record, an ineligible
rule, a nonmatching record or a different pending pair SHALL settle it stale, and a failed read SHALL follow normal
error settlement. An otherwise current firing whose entity revision is ahead of the record SHALL run no action, count
waiting, release the lane and return delayed redelivery after the existing five-second delay.

#### Scenario: Catch-up with a still-matching write

- **WHEN** a firing is delivered while the entity holds a newer revision the entity path has not evaluated, and that
  revision still matches
- **THEN** the firing waits, and its redelivery after catch-up runs `on_deadline` once
- **AND** the test that verifies this is `TestDeadlineCatchUp`

#### Scenario: Catch-up with an exit

- **WHEN** a firing is delivered while the entity holds a newer revision the entity path has not evaluated, and that
  revision exits
- **THEN** the firing waits, and its redelivery after catch-up is stale
- **AND** the test that verifies this is `TestDeadlineCatchUp`

#### Scenario: An exit made while the pack was down

- **WHEN** an entity leaves the condition while the pack is stopped, and its deadline falls due before the pack starts
  again
- **THEN** `on_deadline` does not run
- **AND** the test that verifies this is `TestDeadlineRestart`

#### Scenario: No change while the pack was down

- **WHEN** a deadline falls due while the pack is stopped and the entity still matches when it starts again
- **THEN** `on_deadline` runs once
- **AND** the test that verifies this is `TestDeadlineRestart`

### Requirement: Deadlines are counted

`semengine_rule_deadlines_total`, labelled by pack and status, SHALL count each armed timer, each `on_deadline` run,
each stale firing and each wait.

#### Scenario: A stale firing is counted

- **WHEN** a firing finds its entity no longer matching
- **THEN** the counter's `stale` series rises by one and nothing is logged
- **AND** the test that verifies this is `TestDeadlineReentry`
