# Proposal: fix-832-exhausted-entity-retry

Approved-by:

Track: `design`. Changes `rule-processor` only: three Requirements modified, one added. Closes #832.

## Why

On the entity input, a rule evaluation that fails transiently (the `RULE_STATE` read, the lifecycle lookup, the
deadline arm) is tried three times, about one then two seconds apart, and then counted `exhausted`, and its entity
revision is completed anyway. A failed read of the entity is completed the same way. During a NATS restart every
queued update can run out of tries this way. Nothing evaluates those updates again until the entity's next write or a
process restart, while Health and the readiness envelope report healthy. For a workflow driven by rules, the next write
is usually the one the lost action would have produced, so the run stalls with no signal an operator would look at.

A stop that cuts a retry short already does the right thing: the revision stays incomplete and the next start
replays it. This change gives a running processor the same outcome without a restart.

## What changes

An update whose quick retries ran out is no longer completed. It waits, and is evaluated again every five seconds until
it succeeds, a later write or a delete of the same entity completes it (a waiting delete instead holds the entity's
later writes until it is done), or the processor stops (the next start's
replay then redoes it, as today). While any update waits, the pack reports it as an unresolved failure, so Health is
degraded and the readiness envelope is degraded with its count. The new state is one map of waiting updates in memory.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A judge rules on the design before any code, as allowed by the owner's 2026-11-29 ruling.
- An update whose quick retries ran out waits instead of being marked done, and is tried again every five seconds with
  no limit on the number of tries. It ends when it succeeds, when a later write or a delete of the same entity is
  handled, or at a stop. A failure that never clears keeps the pack degraded until an operator acts (D1, D2, D6).
- When some rules of an update ran and one failed, only the failed rules are evaluated again, so no action runs twice.
  When the entity itself could not be read, every rule is evaluated again (D3).
- A delete waits like any update, and so does a delete whose record cleanup in `RULE_STATE` fails, instead of leaving
  the records behind. While a delete of an entity waits, a later write of that entity waits behind it, so a recreated
  entity never reads the deleted one's records (D4).
- While any update waits, Health is degraded and names how many wait, and the readiness envelope is degraded with the
  same count; a pack still replaying at start does not report `bootstrap_complete` until its waiting updates are done.
  The failure is logged at Error and counted `exhausted` once, when the update starts waiting, not on every later
  try (D5).

## Impact

`processor/rule/entity_input.go` and its integration tests; `processor/rule/docs/entity-watching.md` and
`operations.md`; the `rule-processor` spec. No new configuration key, export, bucket or dependency. Estimate: about 120
production lines and 300 test lines. Overlapping open pull requests: #850 (`SaveRule`, the `rule-config` spec) and #849
(`service`) touch none of these files today; either merge order works.
