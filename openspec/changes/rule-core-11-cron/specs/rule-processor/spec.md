# Delta: rule-processor

## MODIFIED Requirements

### Requirement: Only what an input can feed is accepted

Construction SHALL accept `nats` and `jetstream` inputs and at most one entity input: a `kv-watch` input of every
`ENTITY_STATES` key with no history. It SHALL refuse any other input, naming port and kind; an enabled entity rule
with no entity input, or an enabled message rule with no message input, naming the rule; an entity input when no
rule has an `entity.pattern`; and a message input without a payload registry. Rule checks run after every rule loads.
A cron rule is fed by the processor's timer input and needs no input port.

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

`Stop` SHALL stop every input taking messages, the timer input included, and stop the entity input's watch, let each
admitted cron tick, accepted message and entity update finish its evaluations, actions, saves and settlement under a
live run context, join every consumer's handlers, every delivery's heartbeat, the entity follower and the keyed pool,
then end the run context and return nil. When `Stop`'s context ends first it SHALL return that error, leave the run
context live and keep what it holds for a later `Stop`.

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
- **THEN** the action is still held with its context live; once released, the record reads back as saved, the timer
  consumer has no acknowledgement pending, and a second `Stop` returns nil
- **AND** the test that verifies this is `TestStopFinishesHeldCronFire`

## ADDED Requirements

### Requirement: Start ensures the timer stream

When the pack has a cron rule, `Start` SHALL ensure the stream `RULE_TIMERS`, under `Start`'s context: subjects
`rule.timer.schedule.>` and `rule.timer.tick.>`, message schedules allowed, limits retention, at most 100 messages per
subject, no age limit. A stream of that name that does not allow schedules SHALL fail `Start`, naming it, with
nothing left bound.

#### Scenario: A foreign stream

- **WHEN** `RULE_TIMERS` exists without message schedules and a pack with a cron rule starts
- **THEN** `Start` fails naming the stream, and no consumer or subscription is left bound
- **AND** the test that verifies this is `TestStartFailsOnForeignTimerStream`

### Requirement: The timer consumer exists before any schedule

When the pack has a cron rule, `Start` SHALL bind the durable consumer `rule-<pack ID>-timer` on
`rule.timer.tick.<pack ID>.>`, with explicit acknowledgement and deliver-new, before it publishes any schedule, so no
tick is stored before the consumer exists. A consumer that already exists SHALL keep its place. Its ack wait SHALL be
30 seconds with no backoff, whatever the pack's input ports declare.

#### Scenario: First start

- **WHEN** a pack with a cron rule starts against an empty `RULE_TIMERS`
- **THEN** the consumer's creation time is no later than the stored time of the first schedule message, and its
  configuration read back from the server has explicit acknowledgement, deliver-new, a 30 s ack wait and no backoff,
  with a jetstream input port in the pack declaring another `ack_wait`
- **AND** the test that verifies this is `TestTimerConsumerPrecedesSchedules`

### Requirement: Start keeps one schedule per enabled cron rule

After the timer consumer is bound, `Start` SHALL keep the schedule of each enabled cron rule at
`rule.timer.schedule.<pack ID>.<rule ID>`, targeting `rule.timer.tick.<pack ID>.<rule ID>`: an unchanged schedule
left as stored, a changed one purged and published again, and the schedule and ticks of a rule that is not enabled
purged. `Stop` SHALL leave the schedules.

#### Scenario: Reconcile at Start

- **WHEN** a pack restarts with one cron rule unchanged, one with a new schedule, and one now disabled
- **THEN** the first schedule keeps its stream sequence, the second holds only the new schedule, and the third subject
  holds nothing
- **AND** the test that verifies this is `TestTimerReconcile`

### Requirement: A cron tick on time fires the rule once

The timer input SHALL read ticks through the durable consumer `rule-<pack ID>-timer`. An on-time tick of an enabled
rule SHALL run on the keyed pool under the rule's own lane key: one read of the rule's record, one call of `fire`
with the cron kind, one save fenced at the revision read, then one acknowledgement. Its context SHALL have no entity
and no message.

#### Scenario: A rule fires on a running processor

- **WHEN** a processor with an enabled cron rule scheduled `*/10 * * * * *` is started
- **THEN** the rule's action is called and the tick is acknowledged
- **AND** the test that verifies this is `TestCronRuleFires`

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
- **AND** the test that verifies this is `TestTickStep`

### Requirement: A tick's actions run at most once for an unsettled delivery

A failed read of a tick's record SHALL run nothing. A failed save SHALL be logged at Error and counted. Both SHALL be
acknowledged. A tick left unsettled by a crash between its actions and its acknowledgement, and delivered again on the
same durable consumer, SHALL be late and SHALL NOT run them again. The timer path SHALL never nak a tick.

#### Scenario: A failed save

- **WHEN** a tick's actions run and its save fails
- **THEN** the failure is counted under `save`, the tick is acknowledged, and its actions ran once
- **AND** the test that verifies this is `TestCronTickSaveFails`

#### Scenario: A crash before the acknowledgement

- **WHEN** a tick's action is held, the processor's connection is closed before the acknowledgement so the delivery
  stays unsettled, and a new processor for the pack starts and receives the tick again after the acknowledgement wait
- **THEN** the second delivery is counted missed and the action was called once
- **AND** the test that verifies this is `TestCronRedeliveryNotRun`

### Requirement: What the timer does not promise is documented

The rule documentation SHALL list what the timer does not promise: that every catch-up after a server outage is
suppressed; redelivery timing after an explicit nak; clustered streams and leader changes; a processor clock off from
the server's by more than the grace; ticks lost when an operator deletes the consumer or stream.

#### Scenario: The limits are written down

- **WHEN** a reader opens `processor/rule/docs/operations.md`
- **THEN** it lists each of these limits

### Requirement: A tick runs only within the grace window of an instant

A tick's instant SHALL be the latest instant of its rule's schedule at or before its stored time, and its grace the
smaller of 10 seconds and half the gap from that instant to the next. A tick SHALL run only when it is delivered within
the grace after its instant; any later tick SHALL be missed. A catch-up delivery inside a later instant's grace SHALL
run as that instant's tick. No stored state SHALL be read.

#### Scenario: Instants and grace

- **WHEN** lateness is computed for `*/20 * * * * *` for an on-time tick, one delivered late, a catch-up stored at
  11:30:35.261Z after the missed 11:30:20Z, a catch-up stored at 11:30:41Z, a backlog tick, and a live tick after it
- **THEN** the on-time tick, the catch-up at 11:30:41Z (as 11:30:40Z's tick) and the live tick run, and the others
  are missed
- **AND** the test that verifies this is `TestTickLateness`

### Requirement: A missed tick is logged, counted and acknowledged

A missed tick SHALL run no action, SHALL be logged at Warn with its stored time, its delivery time and its instant,
counted `missed`, and acknowledged.

#### Scenario: Ticks stored while the processor was stopped

- **WHEN** a pack's processor is stopped, its schedule stores ticks, and a new processor for the pack starts
- **THEN** each stored tick whose instant is more than its grace old is counted missed and its action is not called,
  the next live tick fires, and the rule's record holds that tick's time as its fired time
- **AND** the test that verifies this is `TestCronRestartWithPendingTick`

#### Scenario: A catch-up stored outside every window

- **WHEN** the NATS server stops before a rule's instant and returns more than the grace after it and before the next
- **THEN** the catch-up tick is counted missed, its action is not called, and the next instant's tick fires
- **AND** the test that verifies this is `TestCronCatchUpOutsideWindowMissed`

#### Scenario: A catch-up stored inside a later instant's window

- **WHEN** the NATS server stops before a rule's instant, stays down through the next, and returns within the grace of
  that later instant
- **THEN** the catch-up tick runs as the later instant's tick, and the rule's record holds its time as its fired time
- **AND** the test that verifies this is `TestCronCatchUpInLaterWindowRuns`

### Requirement: Cron ticks are admitted in order

A delivery SHALL be checked in this order: late ticks are counted missed; a tick for a rule that is
not an enabled cron rule of the pack is acknowledged and counted under `unknown_rule`; a tick that comes while the
rule's previous tick is queued or running is acknowledged, logged at Warn and counted `inflight_skipped`; any other is
admitted to its lane. A delivery that comes after the processor stopped taking input SHALL be left unsettled and
reported as interrupted work.

#### Scenario: Overlap, unknown rule, halt

- **WHEN** a rule's tick is held in its action while the next arrives, a tick arrives for a disabled rule, and a tick
  arrives after the processor stopped taking input
- **THEN** the second is counted `inflight_skipped`, the third under `unknown_rule`, the last is left unsettled, and
  the action is called once
- **AND** the test that verifies this is `TestCronTickAdmission`

### Requirement: The cron path is counted

The processor SHALL register through `metric.RegisterOrGet` `semengine_rule_cron_ticks_total{pack_id,rule_id,status}`
(status `success`, `error`, `denied`, `cooldown_skipped`, `every_n_skipped`, `inflight_skipped` or `missed`),
`semengine_rule_cron_failures_total{pack_id,reason}` (reason `read`, `save`, `panic` or `unknown_rule`) and
`semengine_rule_cron_next_tick_timestamp_seconds{pack_id,rule_id}`, set from each handled tick and removed by `Stop`.

#### Scenario: One tick

- **WHEN** a cron rule fires once and its action succeeds
- **THEN** its `success` series reads 1 and its next-tick series is set; after `Stop` the next-tick series is gone
- **AND** the test that verifies this is `TestCronMetrics`

### Requirement: Copies of a pack share the timer consumer

The documentation SHALL state that copies of a pack share the timer input's durable consumer, so each tick reaches
one copy; that the overlap skip holds within one copy only; and that one copy is recommended.

#### Scenario: Copies are written down

- **WHEN** a reader opens `processor/rule/docs/configuration.md`
- **THEN** it states how copies share ticks and why one copy is recommended
