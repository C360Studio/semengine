# Delta: rule-processor

## MODIFIED Requirements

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
