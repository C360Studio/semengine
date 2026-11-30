# rule-processor Specification

## MODIFIED Requirements

### Requirement: The port declarer refuses what the raw configuration shows

The port declarer SHALL refuse what construction refuses from the raw configuration alone (an unknown key, a missing
or invalid `pack_id`, a null `projection_contracts`, data after the object, an input port of a kind other than `nats`
or `jetstream`, an input port whose name cannot be part of a consumer name), doing no I/O; reading rules files is
construction's alone.

#### Scenario: The declarer and construction agree

- **WHEN** a configuration with an unknown key, or with a `kv-watch` input port, is given to the port declarer and to
  construction
- **THEN** both refuse it, naming the same key or port, and the declarer reads no rules file
- **AND** the test that verifies this is `TestDeclarePortsMatchesConstruction`

### Requirement: Metrics are on the injected registry, per pack

The processor SHALL register `semengine_rule_active_rules{pack_id}` (enabled rules, set at `Start`, removed at `Stop`)
and `semengine_rule_events_published_total{event_type}` (`action_publish` per publish action sent, `rule_event` per
rule-event notification sent) through `metric.RegisterOrGet` on the registry it is given, and none without one. It
SHALL hand that registry to the executor and register nothing under the executor's keys.

#### Scenario: Two packs, one registry

- **WHEN** two processors with different pack IDs are built and started on one registry
- **THEN** both start, the registry holds one active-rules series per pack, and the executor's two counters once each
- **AND** the test that verifies this is `TestMetricsTwoPacksOneRegistry`

## REMOVED Requirements

### Requirement: Nothing is accepted that cannot run

**Reason**: Its scenario "An enabled message rule" refuses what this change admits. The requirement is replaced, with
the refusals that remain, by the ADDED requirement "Only what an input can feed is accepted"; OpenSpec's archive
refuses a MODIFIED block that drops a scenario.

### Requirement: A started processor holds nothing running until an input exists

**Reason**: The processor now reads message inputs, so a started processor holds subscriptions, consumers, a keyed
pool and a run context. The requirement "Stop finishes every accepted message before the run context ends" replaces
it.

## ADDED Requirements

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

A JetStream message SHALL be acknowledged when every rule's evaluation returned, failed actions included, or when its
payload is not rule-readable; redelivered after 5 s only when a rule failed transiently before any action and no rule
attempted one, except on its last delivery; otherwise terminated, logged once at Error and counted under its reason.
The processor's own decision SHALL never redeliver a message after an action was attempted.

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

#### Scenario: Acknowledged

- **WHEN** every rule is evaluated and one action fails, or the payload is not rule-readable
- **THEN** the message is acknowledged and no message failure is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/ack`

### Requirement: A delivery left unsettled is declared

When the in-progress signal fails, the delivery's metadata is unavailable, a panic occurs outside a rule's evaluation,
or an acknowledgement call fails, the message SHALL be left for the server to redeliver, actions included, and the processor
SHALL log it at Error and count `reason="interrupted"` or `reason="settle"`; its lanes SHALL keep taking input.

#### Scenario: The connection drops while an action is held

- **WHEN** the port's `heartbeat_interval` is short, and the connection closes while an action is held mid-message
- **THEN** `reason="interrupted"` is counted, which the test waits for as its ordering event, and the held action's
  context has ended
- **AND** the test that verifies this is `TestInterruptedDeliveryDeclared`

#### Scenario: The acknowledgement fails

- **WHEN** the port's `heartbeat_interval` and its `ack_wait` above it are longer than the test can run, so no
  in-progress signal is sent, and the connection closes and the held action is then released
- **THEN** `reason="settle"` is counted, which the test waits for, and `reason="interrupted"` is not
- **AND** the test that verifies this is `TestSettleFailureDeclared`

### Requirement: A message in progress is not cut off while the connection holds

While a message's evaluations run and the connection holds, the server SHALL be told the message is in progress, and
the evaluations SHALL run under the processor's run context, not a per-message timeout. A dropped connection is the
case of "A delivery left unsettled is declared". A panic in a rule's evaluation SHALL be recovered by the
processor and settle the message as `panic`. A core NATS message SHALL get the same evaluation and signals and no
settlement.

#### Scenario: A panicking action

- **WHEN** a product action panics while a message is evaluated
- **THEN** the message is terminated and not redelivered, and `reason="panic"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/panic`

### Requirement: Each pack reads a stream through its own consumer

A `jetstream` input SHALL be consumed through a durable consumer named `rule-<pack ID>-<port name>`, created through
natsclient's policy entry point, with the stream required to exist. Two packs on one stream subject SHALL each receive
every message; processors of one pack SHALL share the consumer.

#### Scenario: Two packs on one subject

- **WHEN** packs `a` and `b` each read one `jetstream` input on the same subject and one message is published
- **THEN** each pack evaluates the message once
- **AND** the test that verifies this is `TestTwoPacksOneSubject`

### Requirement: Stop finishes every accepted message before the run context ends

`Stop` SHALL stop every input taking messages, let each accepted message finish its evaluations, actions, saves and
settlement under a live run context, join every consumer's handlers and the keyed pool, then end the run context and
return nil. When `Stop`'s context ends first it SHALL return that error, leave the run context live and keep what it
holds for a later `Stop`.

#### Scenario: A message held in an action

- **WHEN** an action is held mid-message and a first `Stop`, under a context the test then cancels, returns that error
- **THEN** the action is still held with its context live; once released, the record is saved, the message is
  acknowledged, and a second `Stop` returns nil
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
`>` one or more) SHALL be sent to the stream and wait for its acknowledgement; when the stream cannot take it, the
action SHALL fail, classified transient. That failure is an action failure after the effect: the message SHALL still
be acknowledged and the publish SHALL NOT be retried. Any other subject SHALL go out as a core NATS message.

#### Scenario: A wildcard stream port and no stream

- **WHEN** a `jetstream` output port declares `agent.task.*`, its stream is absent, and a rule publishes to
  `agent.task.coordinator`
- **THEN** the action fails, classified transient, and is not sent as a core NATS message
- **AND** the test that verifies this is `TestPublisherRoutesByPort`

### Requirement: A firing notifies the rule-events port

When an output port is named `rule_events`, each evaluation whose list attempted an action SHALL send through the
publisher one JSON object with exactly the keys `rule_id`, `pack_id`, `entity_id` (the key, empty when unkeyed),
`event_type` (`triggered`) and `timestamp`. A failed send SHALL be logged and counted and SHALL NOT change the
message's settlement.

#### Scenario: A firing with a rule-events port

- **WHEN** a rule fires and the configuration has a `rule_events` output
- **THEN** one notification with those keys is sent and `event_type="rule_event"` is counted
- **AND** the test that verifies this is `TestRuleEventNotification`
