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

Each listing, record read and timer publish of the re-arm sweep SHALL get at most three attempts in total. An
exhausted read or publish SHALL be logged naming the rule and entity and counted once, and the sweep SHALL go on with
the next record. An exhausted listing SHALL be logged naming the rule and counted once, and SHALL end that rule's sweep
only.

#### Scenario: A record that cannot be read

- **WHEN** a record's read fails transiently on all three attempts during the sweep
- **THEN** the failure is logged naming the rule and entity and counted once, and the next record is re-armed
- **AND** the test that verifies this is `TestDeadlineSweepFailure`

#### Scenario: A rule whose records cannot be listed

- **WHEN** listing one rule's records fails transiently on all three attempts, and a second rule is to be swept
- **THEN** the failure is logged naming the first rule and counted once, and the second rule's records are re-armed
- **AND** the test that verifies this is `TestDeadlineSweepFailure`

### Requirement: The re-arm sweep stops when input stops

The sweep SHALL run as one `Run(ctx)` worker per run, refusing a nil context. Its context SHALL end when the processor
stops taking input, before `Stop` waits for delivery helpers, and SHALL reach every listing, lane submission, read,
publish and retry wait. `Stop` SHALL return only after the worker and every job it submitted have ended, bounded by
`Stop`'s context alone. No apply SHALL request a sweep once `Stop` has begun.

#### Scenario: Stopped mid-sweep

- **WHEN** `Stop` is called while the sweep is listing, waiting to submit to a full lane, or waiting to retry
- **THEN** the worker returns its context's error, each job it submitted returns without I/O before the lanes shut,
  and no goroutine it started is left running
- **AND** the test that verifies this is `TestDeadlineSweeperStop`

#### Scenario: A nil context

- **WHEN** the worker's `Run` is given a nil context
- **THEN** it returns an error and starts nothing
- **AND** the test that verifies this is `TestDeadlineSweeperStop`

#### Scenario: An apply after Stop began

- **WHEN** an apply enabling a deadline rule arrives after `Stop` has begun
- **THEN** it is refused and no sweep is requested
- **AND** the test that verifies this is `TestDeadlineSweeperStop`

### Requirement: A stalled re-arm sweep degrades Health

While a rule's re-arm sweep is in progress and has made no progress for one minute (no listing returned, key submitted,
record job completed or retry started), `Health` SHALL report the processor degraded, naming the rule, its step and its
listed, submitted and completed counts, and SHALL clear at the next progress. The sweep SHALL count as finished only
when every submitted record job has completed. Nothing SHALL be cancelled or retried because of it.

#### Scenario: Submission held behind a full lane

- **WHEN** the sweep's submission is held for more than a minute while the pack runs
- **THEN** `Health` names the rule and the `submitting` step, and once the submission goes through the state clears
- **AND** the test that verifies this is `TestDeadlineSweeperStall`

#### Scenario: Record jobs held after the last submission

- **WHEN** every key has been submitted but a record job is held for more than a minute
- **THEN** `Health` names the rule and `waiting for records`, with more submitted than completed, and the sweep's
  finished line is logged only after that job completes
- **AND** the test that verifies this is `TestDeadlineSweeperStall`
