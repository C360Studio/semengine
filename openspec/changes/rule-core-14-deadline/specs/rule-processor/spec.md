# Delta: rule-processor

## ADDED Requirements

### Requirement: A pack with an entity input reads its deadline firings

`Start` SHALL, for a pack with an entity input, ensure the `RULE_DEADLINES` stream with subjects `rule-deadline.>`,
`AllowMsgSchedules`, one message per subject, a finite age and size limit, and discard-old. It SHALL bind the pack's
durable consumer, which reads only that pack's firings and delivers every stored firing, the ones stored while the
pack was down included. A firing SHALL run on its entity's lane and be settled by its outcome like a JetStream
message.

#### Scenario: The stream and the consumer

- **WHEN** a pack with an entity input starts on a server with no `RULE_DEADLINES` stream
- **THEN** the stream exists with schedules allowed, one message per subject and finite bounds, and the pack's
  consumer delivers all and is filtered on its own pack's firings
- **AND** the test that verifies this is `TestDeadlineStream`

### Requirement: A firing waits for the entity path

A firing whose entity's current revision is above its record's `SourceRevision` SHALL run nothing and be delivered
again after a delay, counted as waiting, until the entity path has evaluated the entity's current revision.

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
