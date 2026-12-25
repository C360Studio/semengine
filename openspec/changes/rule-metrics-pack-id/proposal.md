# Proposal: rule-metrics-pack-id

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:ab7ff3083930

Track: `quick`. It adds no spec Requirement and touches one capability: one Requirement of `rule-processor` changes the
labels it states. Closes #1121. **Breaking.** No gate file changes.

## Why

A rule ID is unique inside one rule pack only. Two packs in one program can each hold a rule `x`, and three of the
sixteen rule metrics cannot tell them apart, because they lack the `pack_id` label the other thirteen carry:

- `semengine_rule_action_capped_total` adds the skips of both rules `x` together.
- `semengine_rule_action_failures_total` cannot say which pack's action failed. `docs/contract.md` tells a product to
  watch this counter, because a failed action is not retried.
- `semengine_rule_events_published_total` adds the messages of every pack together.

The owner decided on 2026-12-25 to add the label ([comment](https://github.com/C360Studio/semengine/issues/1121#issuecomment-8067612850)).
After beta, adding it would break consumers.

## What changes

| Metric | Labels today | Labels after |
| --- | --- | --- |
| `semengine_rule_action_capped_total` | `rule_id`, `action_type` | `pack_id`, `rule_id`, `action_type` |
| `semengine_rule_action_failures_total` | `action_type`, `class` | `pack_id`, `action_type`, `class` |
| `semengine_rule_events_published_total` | `event_type` | `pack_id`, `event_type` |

Names, types and what is counted stay. Each pack's two `events_published_total` series still exist at 0 from the moment
its processor is built. The paragraph in `processor/rule/docs/operations.md` that explains the three exceptions goes.

## Who breaks

Queries and joins that depend on the exact label set can break. Filters on the old labels still match, but can return
one series per pack where they used to return one combined series. Summing across packs preserves the old total.
A program with one pack sees the same counts with one more label.

Every file on the `main` of the six consumers was searched for the three names; commits are in `notes/consumers.md`.

- **semboids** reads one: `scripts/qualification/aggregate.py:134` sums `rule_action_capped_total` over all its series,
  so its number does not change.
- **semteams** names one, in a document. The other four name none. Dashboards kept elsewhere were not seen.

`processor/rule/MIGRATION.md` gains a section for v0.1.0-alpha.22 with the table above and how to keep an old total,
for example `sum by (rule_id, action_type) (semengine_rule_action_capped_total)`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The label is added at once, with no overlap period** (recommended). One metric name cannot carry two label sets on
  one registry, so an overlap would need three temporary metric names, and removing them later is a second break.
- **The failure counter gains the pack and not the rule** (recommended). It will say which pack failed; the Error log
  line already names the rule. The other option adds the rule ID too, so an alert can name the rule. It costs one series
  for each rule, action type and error class that fails, and like the pack it is a break if it is added after beta.

## Impact

`processor/rule` (code, tests, documents), the `processor/rule` row of `docs/admission-ledger.yaml`, and the
`rule-processor` spec. No name is added or removed, so `internal/smoke/testdata/metric_names.txt` stays. #1122 will
decide whether labels are part of the published contract and pin them; it should merge after this change.
