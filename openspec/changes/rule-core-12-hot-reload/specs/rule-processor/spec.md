# Delta: rule-processor

## MODIFIED Requirements

### Requirement: Metrics are on the injected registry, per pack

The processor SHALL register `semengine_rule_active_rules{pack_id}` (enabled rules, set at `Start` and at each applied
rule set, removed at `Stop`), `semengine_rule_reloads_total{pack_id,outcome}` (`applied` or `refused`, once per
attempted activation: each `ApplyRules` call and each config-manager candidate, one refused before the apply included)
and `semengine_rule_events_published_total{event_type}` (`action_publish` per publish action sent, `rule_event` per
rule-event notification sent) through `metric.RegisterOrGet` on the registry it is given, and none without one. It SHALL
hand that registry to the executor and register nothing under the executor's keys.

#### Scenario: Two packs, one registry

- **WHEN** two processors with different pack IDs are built and started on one registry
- **THEN** both start, the registry holds one active-rules series per pack, and the executor's two counters once each
- **AND** the test that verifies this is `TestMetricsTwoPacksOneRegistry`

#### Scenario: Reloads are counted

- **WHEN** a running processor is given one set it accepts and one it refuses
- **THEN** its reloads counter reads one `applied` and one `refused`, and active rules match the accepted set
- **AND** the test that verifies this is `TestReloadMetrics`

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

## ADDED Requirements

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

An apply SHALL read, write and delete no `RULE_STATE` record, fire no exits and replay no entities. A rule's records, a
cron rule's schedule record included, SHALL be used again under its ID after an edit, a removal or a re-add; an action
whose cap key changed SHALL start a new count.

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
