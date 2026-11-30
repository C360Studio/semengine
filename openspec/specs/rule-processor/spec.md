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
`message_cache`, `buffer_window_size`, `alert_cooldown_period` and `consumer` included. It SHALL refuse a missing or
invalid `pack_id`, a `projection_contracts` of null, and data after the configuration object.

#### Scenario: A dead key

- **WHEN** the configuration holds `buffer_window_size`
- **THEN** construction and the port declarer both fail naming `buffer_window_size`
- **AND** the test that verifies this is `TestConfigRefusesUnknownKeys`

### Requirement: The port declarer refuses what the raw configuration shows

The port declarer SHALL refuse what construction refuses from the raw configuration alone, doing no I/O; reading
rules files is construction's alone.

#### Scenario: What the raw configuration shows

- **WHEN** the configuration has an unknown key, a missing or invalid `pack_id`, a null `projection_contracts`, data
  after the object, an input port of a kind other than `nats` or `jetstream`, a `jetstream` input port whose name
  cannot be part of a consumer name or holds `-`, a `jetstream` input whose ack policy is `none` or `all` or whose
  `max_ack_pending` is `-1`, or a `max_live_deliveries` below 1
- **THEN** the port declarer refuses it, as construction does

#### Scenario: The declarer and construction agree

- **WHEN** a configuration with an unknown key, or with a `kv-watch` input port, is given to the port declarer and to
  construction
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

The processor SHALL register `semengine_rule_active_rules{pack_id}` (enabled rules, set at `Start`, removed at `Stop`)
and `semengine_rule_events_published_total{event_type}` (`action_publish` per publish action sent, `rule_event` per
rule-event notification sent) through `metric.RegisterOrGet` on the registry it is given, and none without one. It
SHALL hand that registry to the executor and register nothing under the executor's keys.

#### Scenario: Two packs, one registry

- **WHEN** two processors with different pack IDs are built and started on one registry
- **THEN** both start, the registry holds one active-rules series per pack, and the executor's two counters once each
- **AND** the test that verifies this is `TestMetricsTwoPacksOneRegistry`

### Requirement: Status reports the loaded rules

`DebugStatus` SHALL return the number of rules loaded and the number enabled, both fixed at construction, and SHALL
never wait on `Start` or `Stop`.

#### Scenario: Status across the lifecycle

- **WHEN** `DebugStatus` is called before `Start`, after `Start` and after `Stop` on a processor built with two
  disabled rules
- **THEN** each call reports two rules loaded and none enabled
- **AND** the test that verifies this is `TestDebugStatus`

### Requirement: Only what an input can feed is accepted

Construction SHALL accept input ports of kind `nats` and `jetstream` and refuse any other, naming port and kind. It
SHALL refuse, naming the rule, an enabled rule with an `entity.pattern`, and an enabled rule without one when no
message input exists; with a message input, a missing payload registry. The rule check SHALL run after every rule has
loaded.

#### Scenario: An enabled message rule with a message input

- **WHEN** the processor is built with an enabled rule that has no `entity.pattern` and a `nats` input port
- **THEN** construction succeeds
- **AND** the test that verifies this is `TestConstructionAdmitsMessageInputs`

#### Scenario: An enabled message rule with no message input

- **WHEN** the processor is built with an enabled rule that has no `entity.pattern` and no input port
- **THEN** construction fails naming the rule

#### Scenario: An enabled entity rule

- **WHEN** the processor is built with an enabled rule that has an `entity.pattern`
- **THEN** construction fails naming the rule and saying no entity input feeds it

#### Scenario: Only disabled rules

- **WHEN** the processor is built with two disabled rules and no input port
- **THEN** construction succeeds, and status reports two rules loaded and none enabled

### Requirement: A message is decoded and reaches every message rule

Each message SHALL be decoded through the payload registry and validated. Every enabled rule with no `entity.pattern`
SHALL be evaluated for it, in load order, whatever the input it came from. Evaluations of one key SHALL run one at a
time.

#### Scenario: Two inputs, one rule

- **WHEN** a rule's conditions match messages arriving on two different message inputs
- **THEN** the rule is evaluated for the messages of both
- **AND** the test that verifies this is `TestEveryRuleSeesEveryInput`

### Requirement: A message's entity ID decides its stored state

A `message.GenericJSONPayload` holding a string `entity_id` SHALL be evaluated under that key, its record read before
and saved after; an `entity_id` the shared entity-ID validator refuses SHALL fail each rule's evaluation, classified
invalid, before any action. Any other message SHALL be evaluated unkeyed, with no record read or saved, so no gate or
cap binds. Each rule SHALL log one Warn the first time it is evaluated unkeyed.

#### Scenario: A keyed message

- **WHEN** two messages carrying `entity_id` E match a rule with `cooldown` set
- **THEN** the first runs `on_enter` and saves the record under E, and the second is held by the cooldown
- **AND** the test that verifies this is `TestMessageKey`

#### Scenario: An unkeyed message

- **WHEN** a typed payload with no `entity_id` matches a rule twice
- **THEN** `on_enter` runs twice, the rule-state bucket holds no record for it, the messages counter counts two
  unkeyed messages, and one Warn names the rule
- **AND** the test that verifies this is `TestUnkeyedStoresNothing`

#### Scenario: An entity_id that is not an entity ID

- **WHEN** a `GenericJSON` message's `entity_id` has three parts
- **THEN** no action runs and the message is terminated with `reason="invalid"`
- **AND** the test that verifies this is `TestMessageKey`

### Requirement: A JetStream message is settled by its rules' outcomes

A JetStream message SHALL be acknowledged when every rule's evaluation returned, failed actions included, or its
payload is not rule-readable. It SHALL be redelivered after 5 s only when every evaluation error was a classified
transient failure before any action, no action was attempted in the delivery, and another delivery is allowed; a
terminal outcome SHALL win whatever the rule order. Otherwise it SHALL be terminated, logged once and counted.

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

- **WHEN** every rule is evaluated and one action fails, or the payload is not rule-readable
- **THEN** the message is acknowledged and no message failure is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/ack`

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
SHALL leave that delivery unsettled, log it at
Error, count `reason="interrupted"`, stop taking input on every input, and report Health degraded, naming the input,
until restarted. Work that has not started an action SHALL start none and leave its delivery unsettled; the processor
SHALL NOT retry or terminate a message because of the stop.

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

`Stop` SHALL stop every input taking messages, let each accepted message finish its evaluations, actions, saves and
settlement under a live run context, join every consumer's handlers, every delivery's heartbeat and the keyed pool, then
end the run context and return nil. When `Stop`'s context ends first it SHALL return that error, leave the run context
live and keep what it holds for a later `Stop`.

#### Scenario: A message held in an action

- **WHEN** an action is held mid-message and a first `Stop`, under a context the test then cancels, returns that error
- **THEN** the action is still held with its context live; once released, the record reads back as saved, for a
  JetStream input the server shows no acknowledgement pending and the ack floor at the message's sequence, and a
  second `Stop` returns nil
- **AND** the test that verifies this is `TestStopFinishesHeldMessage`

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
