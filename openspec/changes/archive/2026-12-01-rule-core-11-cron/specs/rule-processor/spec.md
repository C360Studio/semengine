# Delta: rule-processor

## MODIFIED Requirements

### Requirement: Only what an input can feed is accepted

Construction SHALL accept `nats` and `jetstream` inputs and at most one entity input: a `kv-watch` input of every
`ENTITY_STATES` key with no history. It SHALL refuse any other input, naming port and kind; an enabled entity or message
rule with no input of its kind, naming the rule; an entity input when no rule has an `entity.pattern`; and a message
input without a payload registry. Rule checks run after every rule loads. A cron rule needs no input: the processor's
timer feeds it.

#### Scenario: An enabled message rule with a message input

- **WHEN** the processor is built with an enabled expression rule that has no `entity.pattern` and a `nats` input port
- **THEN** construction succeeds
- **AND** the test that verifies this is `TestConstructionAdmitsMessageInputs`

#### Scenario: An enabled message rule with no message input

- **WHEN** the processor is built with an enabled expression rule that has no `entity.pattern` and no input port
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

`Stop` SHALL stop every input taking messages and stop the entity input's watch, let each accepted message, entity
update and admitted cron tick finish its evaluations, actions, saves and settlement under a live run context, join every
consumer's handlers, every delivery's heartbeat, the entity follower and the keyed pool, then end the run context and
return nil. When `Stop`'s context ends first it SHALL return that error, leave the run context live and keep what it
holds for a later `Stop`.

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

### Requirement: A message is decoded and reaches every message rule

Each message SHALL be decoded through the payload registry and validated. Every enabled expression rule with no
`entity.pattern` SHALL be evaluated for it, in load order, whatever the input it came from. Evaluations of one key
SHALL run one at a time. Message delivery SHALL skip cron rules.

#### Scenario: Two inputs, one rule

- **WHEN** a rule's conditions match messages arriving on two different message inputs
- **THEN** the rule is evaluated for the messages of both
- **AND** the test that verifies this is `TestEveryRuleSeesEveryInput`

#### Scenario: Message delivery in a pack with a cron rule

- **WHEN** a pack has an enabled message rule and an enabled cron rule, and a message arrives between scheduled ticks
- **THEN** message delivery evaluates only the message rule
- **AND** the test that verifies this is `TestMessageDeliverySkipsCronRules`

## ADDED Requirements

### Requirement: An enabled cron rule fires on its schedule

From `Start` until `Stop`, each enabled cron rule SHALL be ticked at each time its schedule names, by one in-process
timer that `Start` starts after the inputs. Each admitted tick SHALL run on the keyed pool under the rule's own lane
key and call `fire` with the cron kind, so cooldown, `fire_every_n_events` and each action's `when` apply, a deny
stops the list, and no firing cap binds. A tick's context SHALL have no entity and no message.

#### Scenario: Ticks on the schedule

- **WHEN** a timer holds a rule scheduled `0 * * * *` and three fake hours pass
- **THEN** the rule is ticked three times, on the hour
- **AND** the test that verifies this is `TestCronTimerTicksOnSchedule`

#### Scenario: A rule fires on a running processor

- **WHEN** a processor with an enabled cron rule scheduled `@every 1s` is started
- **THEN** the rule's action is called
- **AND** the test that verifies this is `TestCronRuleFires`

### Requirement: A cron tick reads and saves the rule's one record

A tick SHALL read the record, treating absence as first use, call `fire` with the cron kind, stamp `LastChecked` with
the handled tick's time, and save once at the revision read or by create, saving cooldown and every-N outcomes too. On
any other read error it SHALL count the failure and run nothing. A failed save SHALL be logged at Error and counted, and
the actions SHALL NOT run again for that tick.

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

### Requirement: Missed ticks are reported once at startup

At startup, before starting the timer, the processor SHALL take one report time for the pack. For each enabled cron
rule with a saved `LastChecked`, it SHALL evaluate the rule's current schedule from `LastChecked` converted to the
processor's local zone, respecting any explicit schedule zone, and count successive nonzero scheduled instants strictly
after `LastChecked` and through the report time, stopping at 100.

#### Scenario: A day down

- **WHEN** an hourly rule's record was last checked 24 hours and 30 minutes ago
- **THEN** 24 ticks are reported missed at startup and none is run
- **AND** the test that verifies this is `TestMissedTicks`

#### Scenario: Cooldown and every-N skips are not missed

- **WHEN** missed ticks are reported for a rule whose `LastChecked` is newer than its `FiredAt`, because its last
  ticks were held by its cooldown or skipped by every-N
- **THEN** the report counts only instants after `LastChecked`
- **AND** the test that verifies this is `TestMissedTicks`

### Requirement: The startup report is logged, counted and runs nothing

For a nonzero count the processor SHALL warn with the rule, count and counted interval, and add the count to
`semengine_rule_cron_missed_ticks_total`; at the cap it SHALL report "at least 100". A rule without a saved check
time SHALL contribute nothing. Reporting SHALL run no actions and write no state. A running timer SHALL do no gap
scan, and missed work SHALL never be replayed.

#### Scenario: The first live tick after a restart

- **WHEN** an hourly rule last checked at 08:00 is restarted at 10:30, and its 11:00 tick then runs
- **THEN** 09:00 and 10:00 are reported at startup, and after the 11:00 tick the missed counter stays at its startup
  value
- **AND** the test that verifies this is `TestCronStateSurvivesRestart`

### Requirement: A startup read error fails Start

A missing record SHALL be a normal first start. On any other startup read or decode error, the processor SHALL count
the read failure and return an error identifying the rule and cause through the existing failed-Start cleanup. If
the startup context ends, `Start` SHALL return its error. The timer SHALL start only after these checks succeed.

#### Scenario: A record that does not decode

- **WHEN** a cron rule's stored record holds undecodable bytes and the processor starts
- **THEN** `Start` fails naming the rule, the read failure is counted, no cron action ran, and the stored bytes remain
  intact
- **AND** the test that verifies this is `TestCronBootReadFails`

#### Scenario: The startup context ends during the report

- **WHEN** the startup context is cancelled while the report logs the missed ticks of a record it read
- **THEN** `Start` returns the cancellation, its cleanup releases everything, the timer does not start, and no cron
  action runs
- **AND** the test that verifies this is `TestCronBootCancelledDuringReport`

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

### Requirement: Stop stops the cron timer first

`Stop` SHALL stop the cron timer before anything else, so it admits no tick, and keep the timer's completion signal so
a later `Stop` waits for the same timer callbacks.

#### Scenario: A timer callback still running at Stop

- **WHEN** a timer callback is held before it submits its tick and `Stop`'s drain runs under a context the test then
  cancels
- **THEN** the drain does not return while the callback runs and returns the cancellation; once the callback is
  released, a second drain returns nil
- **AND** the test that verifies this is `TestCronDrainJoinsTimerCallback`

### Requirement: One copy of a pack with cron rules

The documentation SHALL state that each running copy of a pack with an enabled cron rule ticks it and runs its
actions, that the fenced save cannot undo a second copy's actions, and so such a pack runs as one copy.

#### Scenario: The limit is written down

- **WHEN** a reader opens `processor/rule/docs/configuration.md`
- **THEN** it states the one-copy limit for cron rules and why
