# Delta: rule-processor

## MODIFIED Requirements

### Requirement: Construction loads every rule or refuses

Construction SHALL read each rules file once, an array or one object, decode each rule with `DecodeDefinition`
naming as source its file, `<path>[<i>]` for an array element, or `inline_rules[<i>]`, derive the pack's projection
contracts once, and `Load` every rule, disabled ones included. The first refusal SHALL fail construction naming rule,
source, position and cause. It SHALL refuse a rule ID used twice, naming both sources. No rule SHALL be skipped.
Disabled rules SHALL be held and never given to an input.

#### Scenario: A broken rule in a file

- **WHEN** a rules file holds two disabled rules and the second has an unknown action type
- **THEN** construction fails naming the rule, `<path>[1]` and `on_enter[0]`
- **AND** the test that verifies this is `TestConstructionLoadsOrRefuses`

#### Scenario: One ID twice

- **WHEN** a rules file and an inline rule both define the rule ID `alert`
- **THEN** construction fails naming `alert` and both sources
- **AND** the test that verifies this is `TestConstructionRefusesRepeatedID`

### Requirement: Metrics are on the injected registry, per pack

The processor SHALL register `semengine_rule_active_rules{pack_id}` (enabled rules, set at `Start` and at each applied
rule set, removed at `Stop`), `semengine_rule_reloads_total{pack_id,outcome}` (`applied` or `refused`, one per
`ApplyRules` call or config-manager apply) and `semengine_rule_events_published_total{event_type}` (`action_publish`
per publish action sent, `rule_event` per rule-event notification sent) through `metric.RegisterOrGet` on the registry
it is given, and none without one. It SHALL hand that registry to the executor and register nothing under the
executor's keys.

#### Scenario: Two packs, one registry

- **WHEN** two processors with different pack IDs are built and started on one registry
- **THEN** both start, the registry holds one active-rules series per pack, and the executor's two counters once each
- **AND** the test that verifies this is `TestMetricsTwoPacksOneRegistry`

#### Scenario: Reloads are counted

- **WHEN** a running processor is given one set it accepts and one it refuses
- **THEN** its reloads counter reads one `applied` and one `refused`, and active rules match the accepted set
- **AND** the test that verifies this is `TestReloadMetrics`

### Requirement: Status reports the loaded rules

`DebugStatus` SHALL return the number of rules in the live set and the number enabled, and SHALL never wait on
`Start`, `Stop` or an apply.

#### Scenario: Status across the lifecycle

- **WHEN** `DebugStatus` is called before `Start`, after `Start` and after `Stop` on a processor built with two
  disabled rules
- **THEN** each call reports two rules loaded and none enabled
- **AND** the test that verifies this is `TestDebugStatus`

#### Scenario: Status after an apply

- **WHEN** a set with three rules, one enabled, is applied
- **THEN** `DebugStatus` reports three loaded and one enabled
- **AND** the test that verifies this is `TestReloadMetrics`

## ADDED Requirements

### Requirement: A rule set is applied whole or not at all

`ApplyRules` SHALL check the whole set with the handler set built at construction and SHALL refuse, naming the rule
and its source and changing nothing: a rule `Load` refuses, an ID used twice, an enabled entity rule with no entity
input, an enabled message rule with no message input, and a set whose projection contracts differ from the
processor's. Otherwise it SHALL switch to the new set in one step.

#### Scenario: A refused set changes nothing

- **WHEN** a running processor is given a set whose second rule has an unknown action type
- **THEN** `ApplyRules` fails naming the rule, and `Rules` and the rules evaluated are the previous set
- **AND** the test that verifies this is `TestApplyRules`

#### Scenario: An entity rule with no entity input

- **WHEN** a processor with no entity input is given a set holding an enabled rule with an `entity.pattern`
- **THEN** `ApplyRules` fails naming the rule and saying no entity input feeds it
- **AND** the test that verifies this is `TestApplyRules`

### Requirement: Rules and ApplyRules work in every lifecycle state

`Rules` SHALL return the live set in order, as decoded. `ApplyRules` SHALL do no I/O and SHALL be accepted before
`Start`, while running and after `Stop`; one applied before `Start` is the set `Start` starts with.

#### Scenario: An apply before Start

- **WHEN** a set adding an enabled message rule is applied before `Start`, and a matching message arrives after it
- **THEN** `Rules` returns the new set and the message runs the added rule's actions
- **AND** the test that verifies this is `TestApplyDuringStart`

### Requirement: Work in flight keeps its rule set

Each message, entity update and cron tick SHALL take the live rule set once, when it is accepted, and use it to the
end: a message when its evaluation begins, an entity update when its job is queued, a tick when its entry fires. A
rule disabled or removed SHALL be given to no later delivery. A rule added or enabled SHALL be evaluated from the next
delivery on, with no replay of entities that did not change.

#### Scenario: An apply during an evaluation

- **WHEN** a set changing rule `a`'s condition is applied while a message held inside `a`'s action is being evaluated
- **THEN** the held message finishes under the old `a`, and the next message is evaluated under the new `a`
- **AND** the test that verifies this is `TestApplyDuringEvaluation`

### Requirement: Saved records outlive a reload

An apply SHALL read, write and delete no `RULE_STATE` record. A rule's records SHALL be used again under its ID after
an edit, a removal or a re-add; an action whose cap key changed SHALL start a new count.

#### Scenario: Remove and re-add

- **WHEN** an entity rule that has fired for an entity is removed, then added again
- **THEN** its cooldown from the earlier firing still holds for that entity
- **AND** the test that verifies this is `TestReloadKeepsRecords`

### Requirement: Cron entries follow the rule set

While the timer runs, an apply SHALL remove the entry of each cron rule removed, disabled or changed, add an entry for
each one added, enabled or changed, and keep the entry of each unchanged one; next-tick series SHALL follow the
entries. A running tick of a removed entry SHALL finish, and `Stop` SHALL wait for it. An apply before `Start` SHALL
change the set the timer is built from.

#### Scenario: Add, change and remove a cron rule

- **WHEN** a running processor is given a set adding cron rule `a`, then one changing `a`'s schedule, then one
  removing it
- **THEN** `a` ticks on its first schedule, then its second, then not at all, and its next-tick series is removed
- **AND** the test that verifies this is `TestApplyCronRules`
