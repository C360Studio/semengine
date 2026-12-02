# Proposal: fix-831-save-rule-set-check

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:d48159dbdaa5

Track: `quick`. No spec Requirement is added and one capability changes: one existing Requirement of `rule-config` is
modified. Closes #831.

## Why

`ConfigManager.SaveRule` checks a rule only with `Load`, which knows nothing about the processor's input ports or its
projection bindings. A rule `Load` accepts but the processor's set check refuses is written to the configuration
bucket. Example: a pack whose only input is `jetstream`, and an operator saves an enabled rule with an
`entity.pattern`. `SaveRule` returns nil; the live switch is refused and logged; at the next restart
`ConfigManager.Start` builds the set from the stored rules, the processor refuses it, and the deployment does not boot.
`DeleteRule` works only after a successful `Start`, so the only way out is deleting the key with the `nats` command line
tool.

## What changes

- `SaveRule` checks the rule with the processor's set check (`checkSet`: `Load`, an enabled rule no input feeds, and a
  projection obligation the bindings fixed at construction do not cover) instead of `Load` alone, and refuses before
  writing, naming the rule.
- The `rule-config` Requirement *Writes validate the submitted rule* says so, with a scenario for the issue's case.
- The `SaveRule` doc comment and the two rule docs that describe its check (`docs/examples.md`,
  `docs/configuration.md`) say the same.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Check the saved rule alone** (recommended), not the whole set the store would produce. Today every condition of
  the set check is a condition on one rule: each rule's `Load`, whether an input feeds it, and whether the bindings
  fixed at construction cover its projection actions. The only cross-rule condition is an ID given twice, which the
  store cannot produce (one key per ID). So the rule alone passes exactly when the stored set with it passes, as far
  as this rule is concerned. Checking it alone reads none of the other stored rules, so a save is never refused
  because a different stored rule is broken, and it does not depend on how far the watch has caught up. The cost: a
  future cross-rule condition in the set check would have to be added to `SaveRule` too; the `checkSet` doc comment
  will say so. The other option, the issue's suggestion, overlays the candidate on the stored and file rules and
  checks the whole set; it would refuse every save, naming the other rule, while any stored rule is already broken,
  and it still checks a set the watch may not have caught up to.
- **`DeleteRule` stays unchecked** (recommended). Removing a stored rule cannot make a set fail that passed: it either
  drops a rule or exposes the file rule with that ID, which passed construction. It stays the way to remove a broken
  stored rule after a successful `Start`.

## Impact

`processor/rule/config_manager.go`, `processor/rule/apply.go` (doc comment only), their tests, and
`processor/rule/docs/examples.md` and `processor/rule/docs/configuration.md`; the `rule-config` spec. No exported
surface changes; `SaveRule` refuses more rules than before.
