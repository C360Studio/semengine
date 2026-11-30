# rule-processor Specification

## ADDED Requirements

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
invalid `pack_id`, a `projection_contracts` of null, and data after the configuration object. The port declarer
SHALL refuse what construction refuses.

#### Scenario: A dead key

- **WHEN** the configuration holds `buffer_window_size`
- **THEN** construction and the port declarer both fail naming `buffer_window_size`
- **AND** the test that verifies this is `TestConfigRefusesUnknownKeys`

### Requirement: Construction loads every rule or refuses

Construction SHALL read each rules file once, an array or one object, decode each rule with `DecodeDefinition`
naming its file or `inline_rules[<i>]` as source, derive the pack's projection contracts once, and `Load` every rule,
disabled ones included. The first refusal SHALL fail construction naming rule, source, position and cause. No rule
SHALL be skipped. Disabled rules SHALL be held and never given to an input.

#### Scenario: A broken rule in a file

- **WHEN** the second rule of a rules file has an unknown action type
- **THEN** construction fails naming the rule, the file and `on_enter[0]`
- **AND** the test that verifies this is `TestConstructionLoadsOrRefuses`

### Requirement: Nothing is accepted that cannot run

While the processor reads no input, construction SHALL refuse an input port, naming the port and its kind, and an
enabled expression rule, naming the rule and its source and saying no input feeds it.

#### Scenario: An enabled message rule

- **WHEN** the processor is built with an enabled rule that has no `entity.pattern`
- **THEN** construction fails naming the rule
- **AND** the test that verifies this is `TestConstructionRefusesWhatCannotRun`

#### Scenario: Only disabled rules

- **WHEN** the processor is built with two disabled rules and no input port
- **THEN** construction succeeds, and status reports two rules loaded and none enabled

### Requirement: Start acquires the rule-state bucket, builds the executor once

`Start` SHALL refuse, before any I/O, a pack whose projection contracts were never given a predicate reconciler, naming
the pack. It SHALL then acquire `RULE_STATE` through the catalog and build the publisher, the KV writer, the triple
writer when graph integration is on, and the executor, once. An error acquiring the bucket SHALL fail `Start`, which
holds nothing.

#### Scenario: Contracts with no reconciler

- **WHEN** a pack with projection contracts is started and `SetPredicateReconciler` was never called
- **THEN** `Start` fails naming the pack, and no bucket is created
- **AND** the test that verifies this is `TestStartRefusesContractsWithoutReconciler`

### Requirement: A started processor holds nothing running until an input exists

A started processor SHALL hold no subscription, no goroutine and no run context; ending the Start context SHALL stop
nothing; `Stop` SHALL return nil and a second `Start` SHALL be refused.

#### Scenario: The lifecycle suite

- **WHEN** the lifecycle suite runs against the processor on the shared NATS server
- **THEN** every check passes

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
and `semengine_rule_events_published_total{event_type}` (`action_publish` per publish action sent) through
`metric.RegisterOrGet` on the registry it is given, and none without one. It SHALL hand that registry to the
executor and register nothing under the executor's keys.

#### Scenario: Two packs, one registry

- **WHEN** two processors with different pack IDs are built and started on one registry
- **THEN** both start, the registry holds one active-rules series per pack, and the executor's two counters once each
- **AND** the test that verifies this is `TestMetricsTwoPacksOneRegistry`

### Requirement: Status reports the loaded rules

`DebugStatus` SHALL return the number of rules loaded and the number enabled, and SHALL never wait on `Start` or
`Stop`.

#### Scenario: Status during Start

- **WHEN** `DebugStatus` is called while `Start` waits on the bucket
- **THEN** it returns at once
- **AND** the test that verifies this is `TestDebugStatus`
