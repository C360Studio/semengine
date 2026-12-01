# Delta: rule-processor

## MODIFIED Requirements

### Requirement: Only what an input can feed is accepted

Construction SHALL accept `nats` and `jetstream` inputs and at most one entity input: a `kv-watch` input of every
`ENTITY_STATES` key with no history. It SHALL refuse any other input, naming port and kind; an enabled entity rule
with no entity input, or an enabled message rule with no message input, naming the rule; an entity input when no
rule has an `entity.pattern`; and a message input without a payload registry. Rule checks run after every rule loads.
A cron rule is fed by the processor's timer and needs no input port.

#### Scenario: An enabled message rule with a message input

- **WHEN** the processor is built with an enabled rule that has no `entity.pattern` and a `nats` input port
- **THEN** construction succeeds
- **AND** the test that verifies this is `TestConstructionAdmitsMessageInputs`

#### Scenario: An enabled message rule with no message input

- **WHEN** the processor is built with an enabled rule that has no `entity.pattern` and no input port
- **THEN** construction fails naming the rule

#### Scenario: An enabled entity rule

- **WHEN** the processor is built with an enabled rule that has an `entity.pattern`, once with the entity input and
  once without it
- **THEN** the first succeeds and the second fails naming the rule and saying no entity input feeds it
- **AND** the test that verifies this is `TestEntityInputAdmission`

#### Scenario: An entity input with no entity rule

- **WHEN** the processor is built with the entity input and only message rules
- **THEN** construction fails naming the port

#### Scenario: Only disabled rules

- **WHEN** the processor is built with two disabled rules and no input port
- **THEN** construction succeeds, and status reports two rules loaded and none enabled

#### Scenario: A pack of cron rules alone

- **WHEN** the processor is built with one enabled cron rule and no input port
- **THEN** construction succeeds, and status reports one rule loaded and one enabled
- **AND** the test that verifies this is `TestConstructionAdmitsCronOnlyPack`

### Requirement: Stop finishes every accepted message before the run context ends

`Stop` SHALL first stop the cron timer so it admits no tick, then stop every input taking messages and the entity
input's watch, let each admitted cron tick, accepted message and entity update finish its evaluations, actions, saves
and settlement under a live run context, join every consumer's handlers, every delivery's heartbeat, the entity
follower and the keyed pool, then end the run context and return nil. When `Stop`'s context ends first it SHALL
return that error, leave the run context live and keep what it holds for a later `Stop`.

#### Scenario: A message held in an action

- **WHEN** an action is held mid-message and a first `Stop`, under a context the test then cancels, returns that error
- **THEN** the action is still held with its context live; once released, the record reads back as saved, for a
  JetStream input the server shows no acknowledgement pending and the ack floor at the message's sequence, and a
  second `Stop` returns nil
- **AND** the test that verifies this is `TestStopFinishesHeldMessage`

#### Scenario: An entity update held in an action

- **WHEN** an entity rule's action is held and a first `Stop`, under a context the test then cancels, returns that
  error
- **THEN** the action is still held with its context live; once released, the record reads back as saved and a
  second `Stop` returns nil
- **AND** the test that verifies this is `TestStopFinishesHeldEntityEvaluation`

#### Scenario: A cron tick held in an action

- **WHEN** a cron rule's action is held and a first `Stop`, under a context the test then cancels, returns that error
- **THEN** the action is still held with its context live; once released, the record reads back as saved, and a
  second `Stop` returns nil
- **AND** the test that verifies this is `TestStopFinishesHeldCronFire`

## ADDED Requirements

### Requirement: An enabled cron rule fires on its schedule

From `Start` until `Stop`, each enabled cron rule SHALL be ticked at each time its schedule names, by one in-process
timer that `Start` starts after the inputs. Each tick SHALL run on the keyed pool under the rule's own lane key and
call `fire` with the cron kind, so cooldown, `fire_every_n_events` and each action's `when` apply, a deny stops the
list, and no firing cap binds. A tick's context SHALL have no entity and no message.

#### Scenario: Ticks on the schedule

- **WHEN** a timer holds a rule scheduled `0 * * * *` and three fake hours pass
- **THEN** the rule is ticked three times, on the hour
- **AND** the test that verifies this is `TestCronTimerTicksOnSchedule`

#### Scenario: A rule fires on a running processor

- **WHEN** a processor with an enabled cron rule scheduled `@every 1s` is started
- **THEN** the rule's action is called
- **AND** the test that verifies this is `TestCronRuleFires`

### Requirement: A cron tick reads and saves the rule's one record

A tick SHALL read the rule's record, fire from its firing state, set its last-checked time to the tick's time, and
save it once, at the revision read or as a create; a tick that a cooldown or every-N count held SHALL be saved too. A
failed read SHALL run nothing. A failed save SHALL be logged at Error and counted, and the actions SHALL NOT run again
for that tick.

#### Scenario: Cooldown and fired time survive a restart

- **WHEN** a cron rule with a cooldown fires, the processor is stopped, and a new processor for the pack is started
  and ticks the rule inside the cooldown, then after it
- **THEN** the first tick runs no action, and the second's `$schedule.last_fired_at` is the stored fired time
- **AND** the test that verifies this is `TestCronStateSurvivesRestart`

#### Scenario: The step

- **WHEN** the tick step runs over a record inside its cooldown, over one at a count that every-N skips, and over one
  whose first action denies
- **THEN** the first and second run no action and keep `FiredAt`, the third runs no later action, and each sets the
  last-checked time
- **AND** the test that verifies this is `TestCronStep`

### Requirement: Cron ticks are admitted in order

A tick SHALL be admitted in this order: after the processor stopped taking input it runs nothing and is counted
`halted`; while the rule's previous tick is queued or running it runs nothing, is logged at Warn and is counted
`inflight_skipped`; otherwise it goes to the keyed pool. The timer SHALL hold entries only for the enabled cron rules
loaded at `Start`.

#### Scenario: Overlap and halt

- **WHEN** a rule's first tick is held in its action while the next scheduled time passes, and a tick comes after the
  processor stopped taking input
- **THEN** the second tick is counted `inflight_skipped`, the last is counted `halted`, and the action is called once
- **AND** the test that verifies this is `TestCronTickAdmission`

#### Scenario: A pack whose last cron rule was removed

- **WHEN** a pack's cron rule fires, the processor is stopped, and a processor for the pack is started without that
  rule
- **THEN** no timer runs, no missed tick is counted, and the rule's old record is left as it was
- **AND** the test that verifies this is `TestRestartWithoutCronRules`

### Requirement: Missed ticks are counted from the firing record

A missed tick SHALL be a scheduled instant after the record's last-checked time that no tick handled. At `Start`,
before the timer starts, each enabled cron rule SHALL count its instants up to now; each tick SHALL count those before
its own instant; each count stops at 100. A non-zero count SHALL be logged at Warn and counted. Nothing SHALL be
replayed. A rule with no record reports nothing.

#### Scenario: A day down

- **WHEN** an hourly rule's record was last checked 24 hours and 30 minutes ago
- **THEN** 24 ticks are counted missed at boot and none is run
- **AND** the test that verifies this is `TestMissedTicks`

#### Scenario: Cooldown and every-N skips are not missed

- **WHEN** missed ticks are counted for a rule whose last ticks were held by its cooldown or skipped by every-N
- **THEN** those ticks are not counted, because the last-checked time covers them
- **AND** the test that verifies this is `TestMissedTicks`

### Requirement: A failed read at boot does not fail Start

A failed read of a cron rule's record while counting missed ticks at `Start` SHALL be logged and counted under `read`,
and SHALL NOT fail `Start`. When `Start`'s context ends during those reads, `Start` SHALL fail and start no timer.

#### Scenario: A record that does not decode

- **WHEN** a cron rule's stored record holds bytes that do not decode and the processor starts
- **THEN** `Start` succeeds, the failure is counted under `read`, and the rule ticks on its schedule
- **AND** the test that verifies this is `TestCronBootReadFails`

### Requirement: The cron path is counted

The processor SHALL register through `metric.RegisterOrGet` `semengine_rule_cron_ticks_total{pack_id,rule_id,status}`
(status `success`, `error`, `denied`, `cooldown_skipped`, `every_n_skipped`, `inflight_skipped` or `halted`),
`semengine_rule_cron_failures_total{pack_id,reason}` (reason `read`, `save` or `panic`),
`semengine_rule_cron_missed_ticks_total{pack_id,rule_id}` and
`semengine_rule_cron_next_tick_timestamp_seconds{pack_id,rule_id}`, whose series `Stop` removes.

#### Scenario: One tick

- **WHEN** a cron rule fires once and its action succeeds
- **THEN** its `success` series reads 1 and its next-tick series is set; after `Stop` the next-tick series is gone
- **AND** the test that verifies this is `TestCronMetrics`

### Requirement: One copy of a pack with cron rules

The documentation SHALL state that each running copy of a pack with an enabled cron rule ticks it and runs its
actions, that the fenced save cannot undo a second copy's actions, and so such a pack runs as one copy.

#### Scenario: The limit is written down

- **WHEN** a reader opens `processor/rule/docs/configuration.md`
- **THEN** it states the one-copy limit for cron rules and why
