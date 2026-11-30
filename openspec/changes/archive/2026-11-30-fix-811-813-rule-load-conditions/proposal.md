# Proposal: fix-811-813-rule-load-conditions

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:f6bbacc81f46

Track: `quick`. No spec Requirement is added and one capability changes: a scenario of `rule-definitions`'
"Load returns a ready rule or refuses it" names the two new refusals. Closes #811. Closes #813.

## Why

`Load` accepts two kinds of condition that can never be filled, and the rule then never matches, with no error:

- A rule **condition** on a `$state.` field (#811). The rule processor gives a rule's conditions only `$prev.` and
  `$entity.lifecycle.` fields; `$state.iteration` and `$state.max_iterations` are given to an action's `when` alone,
  which `Load` already checks.
- A condition or an action's `when` on `$entity.lifecycle.phase`, `.terminal` or `.workflow` when the handler set
  has lifecycle actions off, that is, when the rule processor has no lifecycle manager to read them from (#813).

## What changes

- `Load` refuses a rule condition whose field starts with `$state.`, naming the rule, the source and
  `conditions[<i>]`, enabled or not.
- An `$entity.lifecycle.` field in a condition or action `when` requires lifecycle actions to be on.
  In an otherwise valid entity rule, `Load` names the position and the missing lifecycle manager when they are off.
  With them on, entity rules may read `phase`, `terminal` and `workflow`. Unknown lifecycle fields are refused.
  Message rules continue to refuse all `$entity.` fields.
- `processor/rule/docs/configuration.md` and `conditions.md` say so, replacing the sentence that such a condition is
  not refused.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Refuse, not fill** (recommended). A condition on the rule's stored state is refused rather than designed in;
  rule-core PR 8's inventory § 15 counted 91 consumer rules and none has one. Filling it is a design change of its own.
- **Refuse an unknown `$entity.lifecycle.` field with a manager too** (recommended), such as `.phse`: it is the same
  silent miss with the manager present, and the check that refuses it is the one this change adds.

## Impact

`processor/rule/load.go`, its tests, `processor/rule/docs/{configuration,conditions}.md`, and the
`rule-definitions` spec. No exported surface changes. Condition *values* holding these tokens are substituted and
an unresolved token is reported at run time; they are out of scope.
