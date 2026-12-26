# Proposal: refuse-deadline-publish-subjects

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:fece897239a9

Track: `quick`. It adds no spec Requirement and changes one, in `rule-actions`. Closes #1167. Milestone
`v0.1.0-alpha.24`. **Breaking.** No gate file changes.

## Why

A rule with a `deadline` keeps its pending timer as one message in the `RULE_DEADLINES` stream, on
`rule-deadline.<pack>.arm.<rule>.<entity>`. The stream holds one message for each subject. A `publish` action on that
subject therefore replaces the timer, and the deadline does not fire. The publish succeeded, so nothing is logged or
counted. The issue reproduces this on a live server.

Since #1154, `publish` refuses a subject that starts with `$`, is in `graph.mutation.>` or `user.response.>`, or has an
empty part. That change did not consider this family.

The owner decided on 2026-12-26 (#1167): "Refuse the deadline subjects, `rule-deadline.>`, in a publish action, when the
rule loads and again before sending, as #1154 does for the other families. The subjects of the engine's other streams
stay allowed: no failure was shown for them."

## What changes

`checkPublishSubject` (`processor/rule/builtin.go:182`), the one check that load and send both call, also refuses
`rule-deadline.>`:

- a subject written in a rule is refused when the rule loads, naming the rule, the action and the family;
- a subject a template fills, or one a product's own action handler sends, is refused before anything is sent.

`rule-deadline` alone and names next to it, such as `rule-deadlines.x`, stay allowed: the stream does not hold them. So
do `flows.>`, `health.>`, `metrics.>`, `logs.>` and `governance.verdict.>`. The processor's own timers do not pass
through this check.

## Who breaks

- A rule file or a stored rule with such a subject written in it fails to load, and the processor does not start until
  the rule is corrected or deleted.
- An action whose template fills such a subject fails, classified invalid, where it was sent before.

The fix is to publish on a subject of the product's own. A rule that wanted to cancel a deadline makes the deadline
rule's condition stop matching instead.

None is known. The default branches of semsource (`a6a68bbb`), semconnect (`d0d06e00`), semteams (`6d329c7f`), semboids
(`b152b66d`), semmachina (`4812ac1d`) and bbops (`c24bc2e3`) were searched for `rule-deadline` on 2026-12-26: no rule
and no code publishes to it. Subjects filled from data cannot be searched for.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Only actions are checked, not the `rule_events` output port** (recommended; the owner's words name the publish
  action). A port has one fixed subject, so an operator would have to write one entity's timer subject into the flow
  configuration. The other option is to refuse the family there too.

## Impact

Code: `processor/rule/builtin.go`. Tests: `processor/rule`. Docs: `processor/rule` (`MIGRATION.md`, `docs/actions.md`,
`docs/syntax.md`, `docs/deadlines.md`, `doc.go`, the `Outputs` comment) and the rule row of `docs/admission-ledger.yaml`.
No exported name changes. `rule-definitions` needs no edit: it already says load refuses "a declared subject every
publish refuses". The open pull requests #1176 (`service/`) and #1178 (`config/`) touch other packages.
