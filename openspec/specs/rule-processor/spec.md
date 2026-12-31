# rule-processor Specification

## Purpose
The rule processor is the component that holds one rule pack: how it is registered and configured, which rules
it accepts at construction, what it acquires at `Start` and releases at `Stop`, and the metrics and status it reports.

## Requirements

### Requirement: The rule processor is registered by one call

`rule.Register(registry)` and `rule.RegisterWith(registry, rule.Extensions{Handlers, LifecycleManager})` SHALL each
register the `rule-processor` factory through `component.Registry.Register`, with its schema and port declarer.
`RegisterWith` SHALL keep its own copy of the handlers and SHALL refuse, classified invalid and naming the type, a
handler `NewHandlers` refuses, registering nothing. With a lifecycle manager, the processor's handler set SHALL have
lifecycle actions on; without one, off.

#### Scenario: A product type reuses a built-in name

- **WHEN** `RegisterWith` is given a handler named `publish`
- **THEN** it fails naming `publish`, and no factory is registered

#### Scenario: A lifecycle rule with no manager

- **WHEN** the processor is built from `Register` with a rule holding `lifecycle_transition`
- **THEN** construction fails naming the rule and saying the rule processor has no lifecycle manager
- **AND** the test that verifies this is `TestLifecycleRuleNeedsManager`

### Requirement: The configuration is strict

Construction SHALL refuse, classified invalid and naming the key, a configuration key the processor does not define,
`message_cache`, `buffer_window_size`, `alert_cooldown_period`, `consumer` and `entity_watch_buckets` included, and
`debounce_delay_ms`, `startup_attempts` or `startup_interval_ms` without an entity input. It SHALL refuse a missing
or invalid `pack_id`, a `projection_contracts` of null, and data after the configuration object.

#### Scenario: A dead key

- **WHEN** the configuration holds `buffer_window_size`, or `entity_watch_buckets`
- **THEN** construction and the port declarer both fail naming that key
- **AND** the test that verifies this is `TestConfigRefusesUnknownKeys`

#### Scenario: An entity key with no entity input

- **WHEN** the configuration holds `debounce_delay_ms` and no `kv-watch` input
- **THEN** construction and the port declarer both fail naming `debounce_delay_ms`
- **AND** the test that verifies this is `TestEntityInputAdmission`

### Requirement: The port declarer refuses what the raw configuration shows

The port declarer SHALL refuse what construction refuses from the raw configuration alone, doing no I/O; reading
rules files is construction's alone.

#### Scenario: What the raw configuration shows

- **WHEN** the configuration has an unknown key, an entity key with no entity input, a missing or invalid `pack_id`,
  a null `projection_contracts`, data after the object, an input port of a kind other than `nats`, `jetstream` or
  `kv-watch`, a `kv-watch` input that is not of `ENTITY_STATES` or has a key filter or history, a second `kv-watch`
  input, a `jetstream` input port whose name cannot be part of a consumer name or holds `-`, a `jetstream` input whose
  ack policy is `none` or `all` or whose `max_ack_pending` is `-1`, or a `max_live_deliveries` below 1
- **THEN** the port declarer refuses it, as construction does

#### Scenario: The declarer and construction agree

- **WHEN** a configuration with an unknown key, or with a `kv-watch` input holding a key filter, is given to the port
  declarer and to construction
- **THEN** both refuse it, naming the same key or port, and the declarer reads no rules file
- **AND** the test that verifies this is `TestDeclarePortsMatchesConstruction`

### Requirement: Construction loads every rule or refuses

Construction SHALL read each rules file once, an array or one object, decode each rule with `DecodeDefinition`
naming as source its file, `<path>[<i>]` for an array element, or `inline_rules[<i>]`, derive the pack's projection
contracts once, and `Load` every rule, disabled ones included. The first refusal SHALL fail construction naming rule,
source, position and cause. No rule SHALL be skipped. Disabled rules SHALL be held and never given to an input.

#### Scenario: A broken rule in a file

- **WHEN** a rules file holds two disabled rules and the second has an unknown action type
- **THEN** construction fails naming the rule, `<path>[1]` and `on_enter[0]`
- **AND** the test that verifies this is `TestConstructionLoadsOrRefuses`

### Requirement: Start acquires the rule-state bucket, builds the executor once

`Start` SHALL refuse, before any I/O, a pack whose projection contracts were never given a predicate reconciler, naming
the pack. It SHALL then acquire `RULE_STATE` through the catalog and build the publisher, the KV writer, the triple
writer when graph integration is on, and the executor, once. An error acquiring the bucket SHALL fail `Start`, which
holds nothing.

#### Scenario: Contracts with no reconciler

- **WHEN** a pack with projection contracts is started and `SetPredicateReconciler` was never called
- **THEN** `Start` fails naming the pack, and no bucket is created
- **AND** the test that verifies this is `TestStartRefusesContractsWithoutReconciler`

### Requirement: The rule pack's binding is handed over once, before Start

`ProjectionBindings` SHALL return the pack ID and a copy of the contracts derived at construction;
`PreflightProjectionMutations` SHALL return nil. `SetPredicateReconciler` SHALL refuse a nil reconciler, a pack with
no contracts, a second call, and a call after `Start`.

#### Scenario: A reconciler after Start

- **WHEN** `SetPredicateReconciler` is called on a started processor
- **THEN** it fails, and the executor keeps the reconciler it was built with
- **AND** the test that verifies this is `TestSetPredicateReconciler`

### Requirement: Metrics are on the injected registry, per pack

The processor SHALL register `semengine_rule_active_rules{pack_id}` (enabled rules, set at `Start` and each applied set,
removed at `Stop`), `semengine_rule_reloads_total{pack_id,outcome}` and
`semengine_rule_events_published_total{pack_id,event_type}` through `metric.RegisterOrGet` on the registry it is given,
and none without one. It SHALL hand that registry and its pack ID to the executor and register nothing under the
executor's keys.

#### Scenario: Published messages are counted by type

- **WHEN** a pack sends a publish action's message and a rule event
- **THEN** its `action_publish` and `rule_event` series each rise by one
- **AND** the tests that verify this are `TestMetricsTwoPacksOneRegistry` and `TestRuleEventNotification`

#### Scenario: Two packs, one registry

- **WHEN** two processors with different pack IDs are built and started on one registry
- **THEN** both start, the registry holds one active-rules series per pack, and the executor's two counters once each
- **AND** the test that verifies this is `TestMetricsTwoPacksOneRegistry`

#### Scenario: Reloads are counted

- **WHEN** a running processor is given one set it accepts and one it refuses
- **THEN** its reloads counter reads one `applied` and one `refused`, and active rules match the accepted set
- **AND** each `ApplyRules` call and each config-manager candidate, one refused before the apply included, counts once
- **AND** the tests that verify this are `TestReloadMetrics` and `TestConfigManagerRefusedInitialSet`

#### Scenario: Two packs with the same rule ID

- **WHEN** two packs on one registry each hold a rule `x`, and each skips an action of `x` at its cap, fails an action
  and publishes a message
- **THEN** `semengine_rule_action_capped_total{pack_id,rule_id,action_type}`,
  `semengine_rule_action_failures_total{pack_id,action_type,class}` and
  `semengine_rule_events_published_total{pack_id,event_type}` each have one series per pack for that work, counting only
  that pack's
- **AND** the test that verifies this is `TestMetricsTwoPacksOneRegistry`

### Requirement: Status reports the loaded rules

`DebugStatus` SHALL return the number of rules in the live set and the number enabled, and SHALL never wait on `Start`,
`Stop` or an apply.

#### Scenario: Status across the lifecycle

- **WHEN** `DebugStatus` is called before `Start`, after `Start` and after `Stop` on a processor built with two disabled
  rules
- **THEN** each call reports two rules loaded and none enabled
- **AND** the test that verifies this is `TestDebugStatus`

#### Scenario: Status after an apply

- **WHEN** a set with three rules, one enabled, is applied
- **THEN** `DebugStatus` reports three loaded and one enabled
- **AND** the test that verifies this is `TestReloadMetrics`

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

### Requirement: A message's entity ID decides its stored state

A message SHALL be keyed by a `message.GenericJSONPayload`'s string `entity_id` or by a `message.RuleKeyed`
payload's `RuleEntityID()`, and evaluated over its record, read before and saved after. A key the shared entity-ID
validator refuses SHALL fail each rule's evaluation, classified invalid, before any action. Any other message SHALL be
evaluated unkeyed, with no record read or saved, so no gate or cap binds. Each rule SHALL log one Warn the first time
it is evaluated unkeyed.

#### Scenario: A keyed message

- **WHEN** two messages carrying `entity_id` E match a rule with `cooldown` set
- **THEN** the first runs `on_enter` and saves the record under E, and the second is held by the cooldown
- **AND** the test that verifies this is `TestMessageKey`

#### Scenario: A keyed typed message

- **WHEN** two typed messages whose `RuleEntityID()` is E match a rule with `cooldown` set
- **THEN** the first runs `on_enter` and saves the record under E, and the second is held by the cooldown
- **AND** the test that verifies this is `TestMessageKey`

#### Scenario: A typed and a generic message for one entity share a record

- **WHEN** a generic message with `entity_id` E and then a typed message whose `RuleEntityID()` is E match a rule with
  `cooldown` set
- **THEN** the first runs `on_enter`, the second is held by the cooldown, and the rule-state bucket holds one record
  for the rule, under E
- **AND** the test that verifies this is `TestMessageKey`

#### Scenario: A typed payload is keyed only through RuleKeyed

- **WHEN** a typed payload with an `entity_id` rule field and an `EntityID()` method, and no `RuleEntityID()`, matches a
  rule twice
- **THEN** `on_enter` runs twice and the rule-state bucket holds no record for it
- **AND** the test that verifies this is `TestUnkeyedStoresNothing`

#### Scenario: An unkeyed message

- **WHEN** a typed payload with no `entity_id` matches a rule twice
- **THEN** `on_enter` runs twice, the rule-state bucket holds no record for it, and one Warn names the rule and
  `message.RuleKeyed`
- **AND** the test that verifies this is `TestUnkeyedStoresNothing`

#### Scenario: An entity_id that is not an entity ID

- **WHEN** a `GenericJSON` message's `entity_id` has three parts
- **THEN** no action runs and each rule's evaluation fails, classified invalid
- **AND** the test that verifies this is `TestMessageKey`

#### Scenario: A typed key that is not an entity ID

- **WHEN** a typed message's `RuleEntityID()` is empty, and another's has three parts
- **THEN** no action runs for either and each rule's evaluation fails, classified invalid
- **AND** the test that verifies this is `TestMessageKey`

### Requirement: A JetStream message is settled by its rules' outcomes

A JetStream message SHALL be acknowledged when every rule's evaluation returned, failed actions included, or its payload
is not rule-readable and offers no refused rule key. It SHALL be redelivered after 5 s only when every evaluation error
was a classified transient failure before any action, no action was attempted in the delivery, and another delivery is
allowed; a terminal outcome SHALL win whatever the rule order. Otherwise it SHALL be terminated, logged once and
counted.

#### Scenario: transient

- **WHEN** the only rule fails reading its record with a transient error
- **THEN** the message is redelivered with a higher delivery count, no action has run, and `reason="transient"` is
  counted
- **AND** the test that verifies this is `TestSettlementByOutcome/transient`

#### Scenario: exhausted

- **WHEN** the same failure happens on the consumer's last allowed delivery
- **THEN** the message is terminated and `reason="exhausted"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/exhausted`

#### Scenario: decode

- **WHEN** a message cannot be decoded or fails validation
- **THEN** it is terminated, no rule is evaluated, and `reason="decode"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/decode`

#### Scenario: conflict

- **WHEN** a rule's action runs and its save meets a record another writer changed
- **THEN** the message is terminated, not redelivered, and `reason="conflict"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/conflict`

#### Scenario: invalid

- **WHEN** a rule's condition value holds a template the message cannot fill
- **THEN** no action runs, the message is terminated, and `reason="invalid"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/invalid`

#### Scenario: save

- **WHEN** a rule's action runs and its save fails with a transient store error
- **THEN** the message is terminated, not redelivered, and `reason="save"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/save`

#### Scenario: partial

- **WHEN** one rule's action runs and another rule fails transiently before any action
- **THEN** the message is terminated, not redelivered, and `reason="partial"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/partial`

#### Scenario: A terminal outcome wins over a retry

- **WHEN** one rule fails transiently before any action and another fails invalid, in either rule order
- **THEN** the message is terminated, not redelivered, and `reason="invalid"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/precedence`

#### Scenario: Acknowledged

- **WHEN** every rule is evaluated and one action fails, or the payload is not rule-readable and offers no rule key
- **THEN** the message is acknowledged and no message failure is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/ack`

#### Scenario: A refused key on an unreadable payload

- **WHEN** a payload that implements `message.RuleKeyed` and not `message.RuleReadable` returns an empty
  `RuleEntityID()`
- **THEN** each rule's evaluation fails, classified invalid, before any action, and the decision is to terminate with
  `reason="invalid"`
- **AND** the test that verifies this is `TestMessageKey`

### Requirement: A JetStream input acknowledges each message explicitly

A `jetstream` input SHALL use the `explicit` ack policy, which an omitted ack policy SHALL mean, and a bounded
`max_ack_pending`. The port declarer and construction SHALL refuse the ack policies `none` and `all`, naming the port
and the policy, and a `max_ack_pending` of `-1` (unlimited), naming the port.

#### Scenario: An ack policy that cannot settle each message

- **WHEN** a `jetstream` input declares the ack policy `none`, or `all`
- **THEN** the port declarer and construction both fail, naming the port and the policy
- **AND** the test that verifies this is `TestJetStreamInputAckPolicy`

#### Scenario: Unlimited unacknowledged messages

- **WHEN** a `jetstream` input declares `max_ack_pending` `-1`
- **THEN** the port declarer and construction both fail, naming the port
- **AND** the test that verifies this is `TestJetStreamInputAckPolicy`

#### Scenario: No ack policy given

- **WHEN** a `jetstream` input declares no ack policy
- **THEN** its consumer is created with the `explicit` ack policy

### Requirement: A delivery's progress is reported from the moment it is accepted

For a JetStream input, the delivery's heartbeat SHALL start on the run context when the input accepts the delivery,
before decode or any wait for a lane, on its own goroutine so the callback returns at once, and last until the lane's
result; only the lane SHALL evaluate the key's rules, and only the heartbeat helper SHALL attempt settlement. Queued
work whose delivery context has ended SHALL start no action; running work SHALL observe that context and be joined
first.

#### Scenario: A delivery waiting behind a busy lane

- **WHEN** one consumer delivers two messages for one key, or two consumers deliver one each, the first message's
  action is held, and a witness consumer the test owns, with twice the rule port's ack wait and never acknowledging,
  redelivers the second message fetched after the processor counted it
- **THEN** the rule consumer shows no message redelivered and the second still pending; once the first is released on
  a healthy connection, each message's outcome and action count is what one evaluation gives
- **AND** the test that verifies this is `TestBusyLaneKeepsWaitingDelivery`

### Requirement: Live delivery helpers are limited per input

Each JetStream input SHALL limit its live delivery helpers, counting every delivery attempt, redeliveries included:
`max_live_deliveries` when given, else twice the input's `max_ack_pending` (1000 when omitted or zero). Admission SHALL
reserve capacity before a helper starts and release it only after the helper has finished. A delivery at capacity SHALL
be left unsettled, start no action or helper, and be declared as interrupted work.

#### Scenario: A second attempt of a held sequence at a limit of one

- **WHEN** `max_live_deliveries` is 1, the first attempt's action is held, and a second attempt of the same stream
  sequence is presented to the consumer callback of the started processor
- **THEN** only one helper was admitted, the second attempt started no action, and `Stop` joins the held helper
- **AND** the test that verifies this is `TestHelperAdmissionLimit`

### Requirement: A rule's panic settles its message

A panic in a rule's evaluation SHALL be recovered by the processor and terminate the message as `panic`; the rules
after it SHALL still be evaluated. An evaluation that called an action's handler before the panic SHALL count as a
firing and send its rule-event notification; one that panicked before any handler was called SHALL count neither. A
core NATS message SHALL get the same keyed evaluation, signals and drain, and no settlement.

#### Scenario: A panicking action

- **WHEN** a product action panics while a message is evaluated, with a `rule_events` output and a second rule after
  the panicking one
- **THEN** the message is terminated and not redelivered, `reason="panic"` is counted, the second rule still runs, and
  each rule's firing is counted once and notified once
- **AND** the test that verifies this is `TestSettlementByOutcome/panic`

#### Scenario: A panic before any action

- **WHEN** a keyed message's evaluation panics, for each of two rules, before any action's handler is called
- **THEN** each outcome is a panic and no firing is counted for either rule
- **AND** the test that verifies this is `TestPanicBeforeAnyActionIsNoFiring`

### Requirement: Interrupted work stops the processor's input

When the heartbeat helper reports that its owner must stop, or a delivery arrives at the helper limit, the processor
SHALL leave that delivery unsettled, log it at Error, count `reason="interrupted"`, stop taking input on every input,
the entity input included, and report Health degraded, naming the input, until restarted. Work that has not started
an action SHALL start none and leave its delivery unsettled; the processor SHALL NOT retry or terminate a message
because of the stop.

#### Scenario: Owner stop with an action held and a message waiting

- **WHEN** a real delivery's product action is held and a second for the same lane waits on a live connection, and
  the consumer callback of the started processor is then given a recording message whose `Metadata()` returns an
  error, or, in a second case, a message for another key arrives at `max_live_deliveries` 2; the test waits for the
  `interrupted` count and then for no pull request outstanding on the processor's consumer before publishing a third
  message
- **THEN** Health reports the processor degraded, naming the input, the waiting message starts no action, and the third
  message stays pending on the stream; with the step that stops taking input removed, while the `interrupted` count
  and degraded Health remain, the test fails
- **AND** the test that verifies this is `TestOwnerStopStopsLane`

#### Scenario: The entity input stops too

- **WHEN** a processor with an entity input and a jetstream input stops taking input, and an entity is then written
- **THEN** no entity rule is evaluated for that write
- **AND** the test that verifies this is `TestHaltStopsEntityInput`

### Requirement: A failed settlement call is counted once

When an acknowledgement, retry or termination call returns an error, the processor SHALL log it at Error, count
`reason="settle"` and make no second settlement call for that delivery. A settlement call that returns no error SHALL
NOT be taken as proof that the server received it: the server MAY deliver the message again, actions included.

#### Scenario: The first terminal call fails

- **WHEN** the consumer callback of a started processor is given a test message implementing `jetstream.Msg` that
  records `Ack`, `Nak`, `NakWithDelay` and `Term` calls and returns an error on the first terminal call
- **THEN** after the delivery helpers have joined, one settlement failure is reported, no interruption is, and exactly
  one terminal call was made in total, so an extra call whose error is ignored fails the test
- **AND** the test that verifies this is `TestSettleFailureDeclared`

### Requirement: Each pack reads a stream through its own consumer

A `jetstream` input SHALL be consumed through a durable consumer named `rule-<pack ID>-<port name>`, created through
natsclient's policy entry point, with the stream required to exist. Two packs on one stream subject SHALL each receive
every message; processors of one pack SHALL share the consumer. A pack ID may hold `-` and a port name SHALL NOT, so
the port name is the consumer name's last `-`-separated part and no two packs' consumer names are equal, whichever
process or connection runs them.

#### Scenario: Two packs on one subject

- **WHEN** packs `a` and `b` each read one `jetstream` input on the same subject and one message is published
- **THEN** each pack evaluates the message once
- **AND** the test that verifies this is `TestTwoPacksOneSubject`

#### Scenario: Pack IDs that hold `-`

- **WHEN** pack `a-b` reads a `jetstream` input `c`, and pack `a` is configured with a `jetstream` input `b-c` on the
  same subject, which would also be consumer `rule-a-b-c`
- **THEN** construction refuses pack `a`'s port, naming it and the reason; with the port named `b_c` instead, each pack,
  started on its own connection, evaluates one published message once, through consumers `rule-a-b-c` and
  `rule-a-b_c`
- **AND** the test that verifies this is `TestHyphenatedPacksOneSubject`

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

### Requirement: Stop stops the cron timer first

`Stop` SHALL stop the cron timer before anything else, so it admits no tick, and keep the timer's completion signal so
a later `Stop` waits for the same timer callbacks.

#### Scenario: A timer callback still running at Stop

- **WHEN** a timer callback is held before it submits its tick and `Stop`'s drain runs under a context the test then
  cancels
- **THEN** the drain does not return while the callback runs and returns the cancellation; once the callback is
  released, a second drain returns nil
- **AND** the test that verifies this is `TestCronDrainJoinsTimerCallback`

### Requirement: The message path is counted

The processor SHALL register on the same registry `semengine_rule_messages_total{pack_id,port,keyed}`,
`semengine_rule_firings_total{pack_id,rule_id}` (evaluations whose list attempted an action),
`semengine_rule_message_failures_total{pack_id,reason}` (reasons set at each site, never read from error text) and
`semengine_rule_unreadable_payloads_total{pack_id,rule_id,payload_type}`. Each message SHALL count as input on the
component's data flow, and each message not fully evaluated as one error.

#### Scenario: A message that fires a rule

- **WHEN** a keyed message on port `in` matches one rule whose `on_enter` publishes
- **THEN** the messages counter for `in`, keyed, the firings counter for that rule and the publish count each rise by
  one
- **AND** the test that verifies this is `TestMessageMetrics`

### Requirement: A publish to a stream port's subject is acknowledged

A `publish` action whose subject a `jetstream` output port's subject matches under NATS wildcard rules (`*` one token,
`>` one or more) SHALL be sent to the stream and wait for the stream acknowledgement; a publish error SHALL be a
classified transient action failure that counts as an attempted action, with no fallback to core NATS, and the
processor SHALL NOT request redelivery of the input for it. Any other subject SHALL go out as a core NATS message.

#### Scenario: A wildcard stream port and no stream

- **WHEN** a `jetstream` output port declares `agent.task.*`, its stream is absent, and a rule publishes to
  `agent.task.coordinator`
- **THEN** the action fails, classified transient, and is not sent as a core NATS message
- **AND** the test that verifies this is `TestPublisherRoutesByPort`

### Requirement: A failed stream publish leaves the input's outcome to its rules

After a stream publish fails, the input's settlement SHALL be decided across all rules and saves as "A JetStream message
is settled by its rules' outcomes" requires: a reported publish failure with every evaluation otherwise complete SHALL
yield Ack, and a subsequent record revision conflict SHALL yield Terminate with reason `conflict`.

#### Scenario: The publish fails and the rest completes

- **WHEN** a rule's stream publish fails and every evaluation otherwise completes
- **THEN** the message is acknowledged and not redelivered
- **AND** the test that verifies this is `TestStreamPublishFailureSettlement`

#### Scenario: The publish fails and the save then conflicts

- **WHEN** a rule's stream publish fails and its record save then meets a record another writer changed
- **THEN** the message is terminated and `reason="conflict"` is counted
- **AND** the test that verifies this is `TestStreamPublishFailureSettlement`

### Requirement: A firing notifies the rule-events port

When an output port is named `rule_events`, each evaluation whose list attempted an action SHALL send through the
publisher one JSON object with exactly the keys `rule_id`, `pack_id`, `entity_id` (the key, empty when unkeyed),
`event_type` (`triggered`) and `timestamp`. A failed send SHALL be logged and counted and SHALL NOT change the
message's settlement.

#### Scenario: A firing with a rule-events port

- **WHEN** a rule fires and the configuration has a `rule_events` output
- **THEN** one notification with those keys is sent and `event_type="rule_event"` is counted
- **AND** the test that verifies this is `TestRuleEventNotification`

### Requirement: The entity input follows ENTITY_STATES from Start

The processor SHALL follow `ENTITY_STATES` through one keys-only `graph/follower` watch on the component's
connection, opened at `Start` after a startup wait of `startup_attempts` × `startup_interval_ms`. When the bucket
does not appear, `Start` SHALL fail, classified transient, and hold nothing.

#### Scenario: The bucket never appears

- **WHEN** the processor starts with an entity input and no `ENTITY_STATES` bucket
- **THEN** `Start` fails, classified transient, after the startup wait, and holds nothing
- **AND** the test that verifies this is `TestStartFailsWithoutEntityStates`

### Requirement: An entity update reaches every matching entity rule

For each entry, every enabled entity rule whose pattern matches the key SHALL be evaluated on that key's lane, under
the run context, over the entity read at evaluation time when its read revision equals its delivered revision. A put
whose read finds no entity, or a newer revision, SHALL evaluate nothing.

#### Scenario: A write fires a rule

- **WHEN** an entity matching a rule's pattern and conditions is written
- **THEN** the rule's `on_enter` runs once
- **AND** the test that verifies this is `TestEntityRuleFiresOnEntityWrite`

### Requirement: A put evaluates only its delivered revision

The processor SHALL hold to this: A put may evaluate a value only when its read revision equals the delivered
revision selected for that job (the greatest folded delivery for debounce). If the read is newer, the put is
superseded. Its job must not apply the newer value ahead of an intervening tombstone.

#### Scenario: A delete and recreate behind a held lane

- **WHEN** a lane is held and put, delete and recreate deliveries of one key arrive in order, including a detached
  debounce batch
- **THEN** the old saved match exits once, the recreated match enters once, the recreated record survives, and
  bootstrap completion waits for the admitted recovery to settle
- **AND** the test that verifies this is `TestPutDeleteRecreateOrder`

### Requirement: Bootstrap recovery follows its key

The processor SHALL hold to this: A pending bootstrap recovery follows the key, per rule, to the first evaluable value
of the same incarnation, or ends at its tombstone. A rule whose recovery ran out keeps owing it on the key's later
values; a rule whose recovery ran SHALL NOT run it again. Keep that replay work outstanding until every owed recovery
ran or ended.

#### Scenario: A superseded replay put

- **WHEN** a replayed put is superseded by a newer read before its recovery runs
- **THEN** the recovery runs on the first evaluable value of the same incarnation, or ends at its tombstone, and
  bootstrap completion waits for it
- **AND** the test that verifies this is `TestPutDeleteRecreateOrder`

#### Scenario: A later write while a recovery is owed

- **WHEN** at bootstrap one rule's recovery runs and another's runs out, and a still-matching write arrives before the
  failure clears
- **THEN** once it clears the second rule's recovery runs once in place of its `while_true`, the first rule's
  recovery does not run again, and `bootstrap_complete` is reported only after
- **AND** the test that verifies this is `TestOwedRecoveryFollowsLaterWrite`

#### Scenario: A tombstone while a recovery is owed

- **WHEN** at bootstrap a rule's recovery runs out and the entity is then deleted
- **THEN** the rule's `on_exit` runs once, its recovery never runs, no record remains, and `bootstrap_complete` is
  reported
- **AND** the test that verifies this is `TestOwedRecoveryEndsAtTombstone`

### Requirement: A delete applies before a recreated entity

The processor SHALL hold to this: Apply a delete before evaluating a recreated entity. A superseded debounce batch
must not submit stale work after the same key’s delete. Each delivered revision reaches a terminal outcome once. A
key-scoped completion may cover several folded revisions after the work they represent is terminal.

#### Scenario: Recreate after delete

- **WHEN** a saved match's entity is deleted and recreated while its lane is busy
- **THEN** the delete's cleanup runs before the recreated entity is evaluated, and the recreated record survives
- **AND** the test that verifies this is `TestPutDeleteRecreateOrder`

### Requirement: Every entity entry is completed once

Each delivered entry SHALL be completed exactly once: at delivery when its key is refused, or no enabled entity rule
matches it and it is a put or the pack has no message input; else after its work, whatever the outcome. It SHALL be left
incomplete only when input has stopped, the key is still folded at `Stop`, or the update waits after its retries ran
out. The processor SHALL report waiting updates, and no other failure, as unresolved to the follower.

#### Scenario: Unmatched entries and replay

- **WHEN** the store holds entities no rule matches and one a rule matches, and the processor starts
- **THEN** the envelope reports `bootstrap_complete` only after the matching entity's rule has run
- **AND** the tests that verify this are `TestUnmatchedEntryCompletes` and `TestEnvelopeCompletesAfterEvaluation`

### Requirement: A restart recovers each entity once

The first replay entry of a key that matches an entity rule SHALL be evaluated as a bootstrap snapshot; every later
entry of that key SHALL be evaluated as live. The processor does not rely on a watch delivering a key once during the
replay; that is not promised.

#### Scenario: A key replayed twice

- **WHEN** one key is delivered twice before the end of the replay, with a saved match and a recovery list
- **THEN** recovery runs once
- **AND** the test that verifies this is `TestBootstrapAdmitsOnePerKey`

### Requirement: A transient failure is retried alone

A rule whose evaluation failed transiently with no action attempted SHALL be evaluated again alone on the same
snapshot: at most three attempts, one then two seconds apart, then counted `exhausted` once and left waiting. No retry
SHALL start once input has stopped. A rule that attempted an action SHALL NOT be evaluated again for that snapshot. A
failure not classified transient SHALL NOT be retried.

#### Scenario: Two rules, one transient lookup

- **WHEN** opted-in rules A and B hold saved matches for one entity at revision 7, and at bootstrap B's first lifecycle
  lookup fails transiently and its second succeeds
- **THEN** A and B each publish exactly once
- **AND** the test that verifies this is `TestBootstrapRetryPublishesOnce`

#### Scenario: A permanent failure

- **WHEN** the lifecycle lookup fails with a decode error
- **THEN** the rule is evaluated once, nothing runs, and the failure is counted `invalid`
- **AND** the test that verifies this is `TestPermanentLookupNotRetried`

#### Scenario: Stopping during a retry

- **WHEN** a rule's lookup fails transiently and `Stop` begins before its second attempt
- **THEN** no second attempt runs, the failure is counted `exhausted`, and the rule's record is unchanged
- **AND** the test that verifies this is `TestNoRetryAfterStop`

### Requirement: A transient read is retried before any rule acts

The processor SHALL hold to this: Retry a transient Get before any rule acts. The first successful read supplies the
snapshot. Once acquired, keep that snapshot fixed for per-rule evaluation retries. Apply D7’s attempt limits and
intake-stop rule.

#### Scenario: A read that fails once

- **WHEN** the job's first read of an entity fails transiently and its second succeeds
- **THEN** no rule acts before the second read, and every per-rule retry evaluates that second read's snapshot
- **AND** the test that verifies this is `TestBootstrapRetryPublishesOnce`

### Requirement: A deleted entity exits and loses its records

A delete or purge entry SHALL be applied as delivered and never decoded: each matching entity rule is evaluated as not
matching, so a saved match runs `on_exit`. Then, when a matching rule had a record or the pack has a message input,
every record of the pack for that entity SHALL be deleted. A delivery at or below an applied revision, and a second
delete, SHALL run no action.

#### Scenario: Delete after a match

- **WHEN** a matching entity is deleted, and the same revision and a second delete are then delivered again
- **THEN** `on_exit` runs once and no record of the pack remains for the entity
- **AND** the tests that verify this are `TestEntityDeleteExitsAndClearsRecords` and `TestDuplicateDeliveryFiresOnce`

#### Scenario: A message rule's record outlives no entity

- **WHEN** a pack with a message input holds a message rule's record keyed by an entity no entity rule matches, and
  that entity is deleted
- **THEN** the record is deleted
- **AND** the test that verifies this is `TestDeleteClearsMessageRuleRecords`

#### Scenario: A replayed tombstone with no state

- **WHEN** a pack with no message input restarts over a deleted entity none of its rules holds a record for
- **THEN** no listing of the rule-state bucket runs for it
- **AND** the test that verifies this is `TestReplayedTombstoneListsNothing`

### Requirement: A damaged entity is skipped and reported until repaired

A stored value `graph.UnmarshalEntityState` refuses SHALL be reported to the follower as damaged, SHALL evaluate no
rule and SHALL count `reason="damaged"`; other entities SHALL keep being evaluated. A valid write or a delete of the
key SHALL clear it with no restart. Health SHALL be degraded, naming each follower stuck state and the intake-stop
reason, while any holds.

#### Scenario: Damage and repair

- **WHEN** one entity's stored value cannot be decoded and another entity is written
- **THEN** the other entity's rule fires, Health names the damaged entity, and after a valid write of it Health is
  healthy and its rule fires
- **AND** the test that verifies this is `TestDamagedEntitySkippedAndCleared`

### Requirement: A failed read keeps known damage

The processor SHALL hold to this: A read whose tries ran out leaves the revision waiting while preserving known damage.
Clear damage only on evidence of a higher valid decoded value or a higher delivered tombstone.

#### Scenario: Damage, then an exhausted read

- **WHEN** an entity is damaged, a later delivery's Get is exhausted, and then a valid write or a deletion arrives
- **THEN** Health names the damaged key through the failed read, and clears it only after the valid write or the
  deletion
- **AND** the test that verifies this is `TestFailedReadKeepsDamage`

#### Scenario: A superseded read over newer damage

- **WHEN** an entity is damaged, delivery of a newer corrupt revision is held, and an earlier live put reads that
  revision and finishes as superseded
- **THEN** after the earlier put completes Health still names the damaged key, and only a higher valid decoded
  delivery or a higher delivered tombstone clears it
- **AND** the test that verifies this is `TestFailedReadKeepsDamage`

### Requirement: Each pack publishes its own readiness

The follower SHALL publish the pack's envelope under the `GRAPH_STATUS` key `readiness.RuleKey(pack_id)`
(`rule.<pack_id>`), and the processor SHALL register no readiness gauges.

#### Scenario: Two packs

- **WHEN** two packs with entity rules run in one process
- **THEN** each key reports its own pack's bootstrap, and neither overwrites the other
- **AND** the test that verifies this is `TestReadinessPerPack`

### Requirement: Entity updates can be folded

With `debounce_delay_ms` above 0, live puts of one key SHALL be folded so the key is evaluated once per window over
its current state, and its greatest delivered revision completed; replay entries and deletes SHALL NOT be folded,
and a delete SHALL drop its key's folded put.

#### Scenario: Three quick writes

- **WHEN** an entity is written three times within one window
- **THEN** its rules are evaluated once, over the third write
- **AND** the test that verifies this is `TestDebounceFoldsUpdates`

### Requirement: The entity path is counted

The processor SHALL register `semengine_rule_entity_updates_total{pack_id}` and
`semengine_rule_entity_failures_total{pack_id,reason}`, with reasons `exhausted`, `invalid`, `conflict`, `save`,
`panic`, `damaged` and `notification` set at each site, and count entity firings in `semengine_rule_firings_total`.

#### Scenario: An update that fires

- **WHEN** an entity write fires one rule
- **THEN** the updates counter and that rule's firings counter each rise by one
- **AND** the test that verifies this is `TestEntityMetrics`

### Requirement: A rule's own write is bounded by its cap

The processor SHALL evaluate a rule over a revision its own action wrote, as over any other. A while_true rule with a
firing cap that writes its own entity SHALL stop at that cap.

#### Scenario: A rule writing its own entity

- **WHEN** a while_true rule with the default cap writes its own entity on each firing
- **THEN** its action runs three times and is then skipped at the cap
- **AND** the test that verifies this is `TestOwnWriteStopsAtCap`

### Requirement: One copy of a pack with entity rules

The documentation SHALL state that each running copy of a pack with an entity input evaluates every entity update and
runs its actions, so such a pack runs as one copy.

#### Scenario: The limit is written down

- **WHEN** a reader opens `processor/rule/docs/entity-watching.md`
- **THEN** it states the one-copy limit and why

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

### Requirement: One copy of a pack with cron rules

The documentation SHALL state that each running copy of a pack with an enabled cron rule ticks it and runs its
actions, that the fenced save cannot undo a second copy's actions, and so such a pack runs as one copy.

#### Scenario: The limit is written down

- **WHEN** a reader opens `processor/rule/docs/configuration.md`
- **THEN** it states the one-copy limit for cron rules and why

### Requirement: A rule set is applied whole or not at all

`ApplyRules` SHALL check the whole set with construction's `Load`, feed validation and existing duplicate-ID check,
using the handler set built at construction, and SHALL refuse, naming the rule and its source and changing nothing: a
rule `Load` refuses, an ID used twice, and an enabled entity or expression rule with no matching input. Otherwise it
SHALL publish the complete accepted set once; a refusal SHALL leave rules, timer entries and status intact.

#### Scenario: A refused set changes nothing

- **WHEN** a running processor is given a set whose second rule has an unknown action type
- **THEN** `ApplyRules` fails naming the rule, and `Rules` and the rules evaluated are the previous set
- **AND** the test that verifies this is `TestApplyRules`

#### Scenario: An entity rule with no entity input

- **WHEN** a processor with no entity input is given a set holding an enabled rule with an `entity.pattern`
- **THEN** `ApplyRules` fails naming the rule and saying no entity input feeds it
- **AND** the test that verifies this is `TestApplyRules`

### Requirement: Projection bindings stay as at boot

`ApplyRules` SHALL refuse, naming the rule, a projection obligation the bindings fixed at boot do not cover. Removing
a binding's last use SHALL not unbind it.

#### Scenario: An uncovered projection obligation

- **WHEN** a processor whose boot bindings cover contract `c1` is given a set with a reconcile action on contract `c2`
- **THEN** `ApplyRules` fails naming the rule, and nothing changes
- **AND** the test that verifies this is `TestApplyRules`

### Requirement: Rules is a copy, and apply follows the lifecycle

`Rules` SHALL return a caller-owned copy of the live set in order; changing a returned definition or one previously
given to `ApplyRules`, a nested action body included, SHALL not change live behaviour. `ApplyRules` SHALL do no I/O,
SHALL be accepted before `Start` and while running, and SHALL be refused once shutdown has closed admission. A set
applied before `Start` is the set `Start` starts with.

#### Scenario: An apply before Start

- **WHEN** a set adding an enabled message rule is applied before `Start`, and a matching message arrives after it
- **THEN** `Rules` returns the new set and the message runs the added rule's actions
- **AND** the test that verifies this is `TestApplyBeforeStart`

#### Scenario: A changed copy

- **WHEN** a caller changes an action body in a definition `Rules` returned, and in one it gave to `ApplyRules`
- **THEN** the live rule's actions run unchanged
- **AND** the test that verifies this is `TestApplyRulesCopies`

#### Scenario: An apply after Stop

- **WHEN** `ApplyRules` is called after `Stop` has returned
- **THEN** it is refused and `Rules` is unchanged
- **AND** the test that verifies this is `TestApplyAfterStopRefused`

### Requirement: Work in flight keeps its rule set

Each message, entity update and cron tick SHALL capture its selected rules once, when it is admitted, and use them to
the end, through the existing keyed execution paths: a message when its evaluation begins, an entity update when its job
is queued, a tick when it is admitted. A rule disabled or removed SHALL be given to no later delivery. A rule added or
enabled SHALL be evaluated from the next delivery on, with no replay of entities that did not change.

#### Scenario: An apply during an evaluation

- **WHEN** a set changing rule `a`'s condition is applied while a message held inside `a`'s action is being evaluated
- **THEN** the held message finishes under the old `a`, and the next message is evaluated under the new `a`
- **AND** the test that verifies this is `TestApplyDuringEvaluation`

### Requirement: Saved records outlive a reload

An apply SHALL write and delete no `RULE_STATE` record, fire no exits and replay no entities; it SHALL read records
only through the deadline re-arm sweep ("A deadline rule that becomes live re-arms its pending deadlines"), which runs
after the switch. A rule's records, a cron rule's schedule record included, SHALL be used again under its ID after an
edit, a removal or a re-add; an action whose cap key changed SHALL start a new count.

#### Scenario: Remove and re-add

- **WHEN** an entity rule that has fired for an entity is removed, then added again
- **THEN** its cooldown from the earlier firing still holds for that entity
- **AND** the test that verifies this is `TestReloadKeepsRecords`

### Requirement: A hot-added cron rule starts ticking

The first enabled cron rule applied to a running pack SHALL start ticking even if the pack started with none, on the
existing timer and keyed pool. An unchanged schedule SHALL be kept. A successful `Stop` SHALL join admitted work and
leave no timer or next-tick series.

#### Scenario: The first hot-added cron rule

- **WHEN** a running pack started with no cron rule is given a set adding enabled cron rule `a`
- **THEN** `a` ticks on its schedule through the normal admission path
- **AND** the test that verifies this is `TestApplyFirstCronRule`

### Requirement: Cron ticks across a switch

A tick admitted before a switch SHALL finish under its starting rule; after the switch an obsolete callback SHALL admit
no work and recreate no removed next-tick series. While a tick for an ID is queued or running, another tick for that
ID SHALL be skipped, across an edit or a remove and re-add too.

#### Scenario: Replacement while an old tick is held

- **WHEN** `a`'s schedule is changed while its tick is held, and its next tick comes before the held one ends
- **THEN** the held tick finishes under the old `a`, the next tick is skipped as overlapping, later ticks follow the
  new schedule, and removing `a` leaves no next-tick series
- **AND** the test that verifies this is `TestApplyCronReplaceWhileHeld`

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

### Requirement: An update whose retries ran out waits

An entity update whose read, rule evaluation or record cleanup failed after its last try SHALL NOT be completed: it
SHALL wait, and the pack SHALL report each waiting key as an unresolved `exhausted` failure to the follower. A later
entry of the key SHALL end a waiting put; a later entry of a key whose delete waits SHALL wait behind that delete.

#### Scenario: A read that fails through an outage

- **WHEN** every read of an entity fails until the failure clears, with no new write of the entity
- **THEN** while it fails Health and the envelope are degraded with one unresolved failure and the revision is not
  indexed; once it clears the rule's `on_enter` runs once, the revision is indexed and both are healthy
- **AND** the test that verifies this is `TestExhaustedReadEvaluatedAgain`

#### Scenario: A later write ends the wait

- **WHEN** an update waits and a later write of the same entity is evaluated
- **THEN** the waiting update runs nothing more and Health and the envelope are healthy
- **AND** the test that verifies this is `TestLaterWriteEndsTheWait`

#### Scenario: A recreate behind a waiting delete

- **WHEN** a saved match's entity is deleted while its rule's lifecycle lookup fails, and is then recreated
- **THEN** the recreated entity enters only after the failure clears, once the delete's `on_exit` ran and its records
  were removed
- **AND** the tests that verify this are `TestExhaustedDeleteEvaluatedAgain` and `TestCleanupOnlyRetry`

### Requirement: Waiting updates get a retry every five seconds

Every five seconds the processor SHALL submit each waiting update to its key's lane, waiting for the lane's capacity,
so a busy lane delays the retry. A retry SHALL run nothing when its update was completed or superseded after it was
queued; one that fails again SHALL wait for a later pass. No retry SHALL start once input has stopped, and `Stop` SHALL
return only after the retry driver has.

#### Scenario: A busy lane, a later write, then a stop

- **WHEN** a retry is queued behind a held lane, a later write of its entity arrives, and `Stop` begins
- **THEN** the queued retry runs nothing, no action runs twice, `Stop` returns, and the next start evaluates what was
  left once
- **AND** the test that verifies this is `TestRetryBehindBusyLaneAndStop`

### Requirement: A retry repeats only what is owed

A retry SHALL evaluate only the rules whose evaluation ran out, or every rule after a failed read of the entity. A
delete whose exits ran and whose record cleanup failed SHALL retry only the cleanup and SHALL evaluate no rule again.

#### Scenario: One rule of a bootstrap update runs out

- **WHEN** two rules hold saved matches at bootstrap and the second's lifecycle lookup fails until the failure clears
- **THEN** each rule's recovery list runs exactly once, and `bootstrap_complete` is reported only after
- **AND** the test that verifies this is `TestExhaustedRuleEvaluatedAgain`

#### Scenario: A cleanup-only retry

- **WHEN** a deleted entity's exits ran, its record cleanup fails with its records kept, the entity is recreated, and
  the cleanup later succeeds
- **THEN** no exit runs twice, the recreated entity enters once after the cleanup, and its new record survives
- **AND** the test that verifies this is `TestCleanupOnlyRetry`

#### Scenario: A retry's read runs out

- **WHEN** one rule attempted its action but its save was refused, another rule's tries ran out, and a later retry's
  reads of the entity all fail
- **THEN** the update still owes only the second rule, and once the failures clear the first rule's action does not
  run again for the same snapshot
- **AND** the test that verifies this is `TestRetryReadKeepsOwedRules`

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

### Requirement: A pack that can write the graph waits for graph-ingest at Start

When an enabled rule of the live set `Start` finds can write the graph, `Start` SHALL take no input and start no cron
rule before graph-ingest has answered a request. Only a reply from graph-ingest SHALL count as an answer, and not one
that refuses the request as transient. A request that gets no reply SHALL NOT count, whatever the class of its error.

#### Scenario: graph-ingest answers later than the rule processor starts

- **WHEN** the processor starts over a stored entity its graph-writing rule matches, while graph-ingest has no
  responder and then refuses requests as not started
- **THEN** no rule fires until graph-ingest answers, and the rule then fires once for the entity

#### Scenario: A firing cap reached before a restart

- **WHEN** graph integration is on, a rule with `rerun_on_recovery` whose only action is a `publish` with
  `max_iterations` 1 has published for an entity, and the processor restarts before graph-ingest answers
- **THEN** once graph-ingest answers, the entity holds the `rule.action.capped` statement once, and nothing is published
  again

#### Scenario: A stored rule writes the graph

- **WHEN** the pack's file rules cannot write the graph, a rule stored for it can, and the config manager and then the
  processor start before graph-ingest answers
- **THEN** no rule fires until graph-ingest answers, and the stored rule's statement is then written

#### Scenario: A first graph-writing rule applied live

- **WHEN** no enabled rule could write the graph when `Start` checked the live set, and the first writer was applied
  after that check, before graph-ingest answers
- **THEN** `Start` does not wait for it; its writes wait as "A graph request graph-ingest did not take is sent again" says

### Requirement: Which rules can write the graph

For the wait at `Start`, a rule SHALL count as able to write the graph when any of its action lists holds a triple,
reconcile or workflow action. With `enable_graph_integration` on it SHALL also count when a list holds a product's
action type or, for a rule other than a cron rule, any action whose `max_iterations` is omitted or above 0. A pack with
no such enabled rule SHALL NOT wait.

#### Scenario: A pack that only publishes, with graph integration on

- **WHEN** graph integration is on and an enabled entity rule holds one `publish` that omits `max_iterations`
- **THEN** `Start` waits for graph-ingest

#### Scenario: A pack that cannot write the graph

- **WHEN** every action of the enabled rules is a `publish` or an `update_kv`, and graph integration is off, or each has
  `max_iterations` 0, or each rule is a cron rule
- **THEN** `Start` sends graph-ingest no request and does not wait

### Requirement: The wait for graph-ingest is limited

`Start` SHALL stop asking after `startup_attempts` × `startup_interval_ms`, or 15 s for a pack with no entity input. It
SHALL then log one Warn with the pack and the measured time, add one to
`semengine_rule_starts_without_graph_ingest_total{pack_id}` and go on. A `Start` whose context ends during the wait
SHALL fail, classified transient, and hold nothing. Neither ends a request held by a write the server is not reading
(ADR-112).

#### Scenario: graph-ingest never answers

- **WHEN** the processor starts with a graph-writing rule and nothing answers within the limit
- **THEN** `Start` succeeds after the limit with one Warn naming the pack and one count, and the pack's rules are
  evaluated

#### Scenario: The start is given up during the wait

- **WHEN** the context given to `Start` ends while it waits for graph-ingest
- **THEN** `Start` fails, classified transient, and the processor holds nothing

### Requirement: A graph request graph-ingest did not take is sent again

When a graph operation a rule makes through the processor fails with proof that graph-ingest did nothing for its
request, the processor SHALL make that operation again until graph-ingest takes it or the wait ends. No earlier action
of the list SHALL run again, later ones SHALL run after it, and the action SHALL count once towards its firing cap.

#### Scenario: graph-ingest restarts alone

- **WHEN** the rules run throughout, graph-ingest stops, 20 entities that match a rule wait on its stream, and it
  starts again
- **THEN** each of the 20 holds the statement the rule writes, and the `publish` before it in the list ran once for each
- **AND** the test that verifies this is `TestGraphIngestRestartedAloneLosesNoWrite`

#### Scenario: A first graph-writing rule applied live

- **WHEN** no rule could write the graph at `Start`, the first one that can is applied while graph-ingest is down, and
  it fires before graph-ingest answers
- **THEN** once graph-ingest answers, the entity holds the rule's statement, and an earlier `publish` of the list ran once
- **AND** the test that verifies this is `TestFirstGraphWriterAppliedLiveKeepsItsWrite`

### Requirement: What proves that graph-ingest did nothing

The proof SHALL be one of: the client was not connected, no responder took the request, or graph-ingest refused it
because its start had not completed, an error that matches `errs.ErrNotStarted`. That error SHALL be proof also where
the typed client reports the commit as unknown. An operation that failed in any other way, one whose request may have
arrived included, SHALL NOT be made again for it.

#### Scenario: A request that may have arrived

- **WHEN** a write's request gets no reply before its timeout
- **THEN** it is sent once and fails, as `TestGraphRetry` verifies
- **AND** the failed action is logged and counted, as `TestFailedActionContinues` verifies for every failed action

### Requirement: Which graph operations wait

The operations SHALL be the triple, reconcile and workflow actions, a product action's `AddTriple`, the
`rule.action.capped` statement, and the engine's lookup of an entity's lifecycle state. A request a product action makes
over its own connection, or by calling the lifecycle manager it is given, is not one. That manager SHALL be the one the
product registered.

#### Scenario: Each kind of graph write

- **WHEN** a rule holding a `publish` and then a triple, reconcile or workflow action, or a product action that calls
  `AddTriple`, fires while graph-ingest is down, and graph-ingest then starts
- **THEN** the write is stored, and the `publish` ran once
- **AND** the test that verifies this is `TestEachGraphWriteWaitsForGraphIngest`

#### Scenario: A lookup for a rule's conditions

- **WHEN** an entity rule whose condition reads the lifecycle phase is evaluated while graph-ingest is down, and
  graph-ingest then starts
- **THEN** the rule fires once
- **AND** the test that verifies this is `TestLifecycleLookupWaitsForGraphIngest`

#### Scenario: A product action asks for its manager

- **WHEN** a product action runs in a pack registered with a lifecycle manager
- **THEN** `ExecutionContext.Lifecycle` is that manager
- **AND** the test that verifies this is `TestProductActionGetsItsOwnManager`

### Requirement: A call the processor repeats is safe to repeat

The doc comments of `rule.LifecycleManager`, `projection.PredicateReconciler` and `SetPredicateReconciler` SHALL say
that the processor can make a call again for one action, and that a repeated call must be safe: it commits at most one
graph write, or writes that end in the same state when they are made again. One call of the engine's own lifecycle
manager or mutation client SHALL commit at most one graph write. It can send more than one, after a mismatch.

#### Scenario: The write after a read is refused

- **WHEN** a workflow action's read is answered, its write finds no responder, and graph-ingest then answers
- **THEN** the entity moves once, by one committed write
- **AND** the test that verifies this is `TestEachGraphWriteWaitsForGraphIngest`

#### Scenario: A product's reconciler that writes twice

- **WHEN** a product's reconciler writes the group, its second request, which clears another source's statement, finds
  no responder, and graph-ingest then answers
- **THEN** the entity holds the rule's statement once and not the other source's
- **AND** the test that verifies this is `TestReconcilerOfTwoWritesIsRepeated`

### Requirement: The wait for a graph request is limited for each outage

The wait SHALL end `startup_attempts` × `startup_interval_ms` after the outage's first refusal, or after 15 s for a pack
with no entity input, for all requests of the pack together. From then on each request SHALL be sent once. A reply from
graph-ingest, a refusal other than "not started" included, SHALL end the outage, and nothing else. A pack
whose `Start` gave up SHALL begin past the limit. One Warn SHALL be logged when an outage begins to hold requests and
one when its limit has passed.

#### Scenario: graph-ingest stays away

- **WHEN** two writes are refused for longer than the limit, and a third follows
- **THEN** the first two fail when the limit passes, with nothing sent after it, and the third fails after one request,
  as `TestGraphRetry` verifies
- **AND** a write that fails past the limit is logged and counted, as `TestStartGivenUpSendsWritesOnce` verifies

#### Scenario: A later outage

- **WHEN** graph-ingest replies to a request after an outage that passed its limit, once with success and once with
  `entity_not_found`, and a later write is refused
- **THEN** the later write waits again
- **AND** the test that verifies this is `TestGraphRetry`

#### Scenario: A reply the operation's error does not show

- **WHEN** past the limit graph-ingest answers an operation's read, the operation is then refused in this process, as a
  remove of another source's statement or a transition the workflow does not have, and a later write is refused
- **THEN** the later write waits again; after an operation refused before anything was sent it does not
- **AND** the test that verifies this is `TestEachOperationTellsTheWaitOfItsReply`

#### Scenario: A failure without a reply

- **WHEN** a waiting request is sent again and its connection is lost, and a later write is refused past the limit
- **THEN** the later write is sent once
- **AND** the test that verifies this is `TestGraphRetry`

#### Scenario: A start without graph-ingest

- **WHEN** `Start` waited its limit in vain and a rule then writes the graph
- **THEN** the write fails after one request
- **AND** the test that verifies this is `TestStartGivenUpSendsWritesOnce`

### Requirement: A graph request stops waiting when input stops

Once the processor has stopped taking input, a waiting graph request SHALL fail with its last error, and none SHALL
begin to wait, so `Stop` does not wait for graph-ingest. A waiting request SHALL also fail once the context of its work
ends.

#### Scenario: Stopping during an outage

- **WHEN** a rule's write waits for graph-ingest and `Stop` begins
- **THEN** the write fails, logged and counted, the record is saved, and `Stop` returns
- **AND** the test that verifies this is `TestStopEndsTheWaitForGraphIngest`

#### Scenario: A delivery that ends

- **WHEN** a waiting request's context ends
- **THEN** the request fails without another attempt
- **AND** the test that verifies this is `TestGraphRetry`
