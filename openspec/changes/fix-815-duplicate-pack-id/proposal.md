# Proposal: fix-815-duplicate-pack-id

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:05423fce2163

Track: `quick`. No spec Requirement is added and one capability changes: two existing Requirements of
`service-lifecycle` are modified. Closes #815.

## Why

Two enabled rule processors with the same `pack_id` are refused only inside `ConfigureRulePackMutations`, which a
composition root calls only when a pack declares projection contracts. A composition whose packs declare none boots
two processors with one `pack_id` without complaint. They then share rule-state records (keyed
`<pack ID>.<rule ID>.<entity key>`: cooldowns, firing counts and caps) and the `semengine_rule_active_rules{pack_id}`
series, which the first `Stop` deletes. The alpha.9 scope ruling (#9 comment 7280983629) and the PR 9 design ruling
(#816 comment 7282054611) put boot-time uniqueness in this milestone.

## What changes

- `NewComponentManager` refuses construction when two enabled components that implement `service.ProjectionBinder`
  (the rule processor) report the same pack ID, whether or not they declare projection contracts and whether or not
  the root ever calls `ConfigureRulePackMutations`. The error names the pack ID and both instances.
- `ConfigureRulePackMutations` drops its own duplicate check: every manager it reads has passed construction, so the
  check could never fire. The construction check is the one owner.
- `service-lifecycle`'s two Requirements say so; the duplicate scenario moves to construction.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Refuse at construction** (recommended), in the component manager's composition pass beside the other boot
  refusals, rather than in `StartAll` or by making `ConfigureRulePackMutations` mandatory. Construction is where every
  other "this composition cannot run" refusal lives, and it needs no new call from the root.
- **One owner for the check** (recommended): remove the now-unreachable duplicate check from
  `ConfigureRulePackMutations` rather than keep a second spelling of it.

## Impact

`service/component_manager.go`, `service/rule_pack_bind.go` and their tests; the `service-lifecycle` spec. No exported
surface changes. `processor/rule` is not touched.
