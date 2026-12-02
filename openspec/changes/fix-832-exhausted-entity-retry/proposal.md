# Proposal: fix-832-exhausted-entity-retry

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:b41d0837fcf2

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

An update whose quick retries ran out is no longer completed. It waits, and every five seconds it is given another
chance to run, queued on its entity's lane like any update, until it succeeds, a later write or a delete of the same
entity takes it over (a waiting delete instead holds the entity's later writes until it is done), or the processor
stops (the next start's replay then redoes it, as today). While any update waits, the pack reports it as an unresolved
failure, so Health is degraded and the readiness envelope is degraded with its count. The new state is in memory: the
waiting updates, and which rules still owe a restart's recovery.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A judge rules on the design before any code, as allowed by the owner's 2026-11-29 ruling.
- An update whose quick retries ran out waits instead of being marked done. Every five seconds it gets another chance,
  but it queues behind its entity's other work, so a busy processor retries later; a retry that was overtaken by a
  newer write does nothing. There is no limit on the number of tries: a failure that never clears keeps the pack
  degraded until an operator repairs it or restarts the pack (D1, D2, D6).
- Only what is still owed runs again, so no action runs twice: the rules that failed, or every rule when the entity
  itself could not be read. After a restart, a rule whose recovery failed keeps owing it, and runs it on the entity's
  next value, even when a newer write arrives first; the other rules' recoveries do not run again, and the pack does
  not report its startup complete until every owed recovery ran or the entity was deleted (D3).
- A delete waits like any update. When its exits ran but removing the entity's records failed, only the removal is
  tried again, never the exits. While a delete of an entity waits, a later write of that entity waits behind it, so a
  recreated entity never reads the deleted one's records; an unrepaired failure holds that one entity (D4).
- While any update waits, Health is degraded and names how many wait, and the readiness envelope is degraded with the
  same count; a pack still replaying at start does not report `bootstrap_complete` until its waiting updates are done.
  The failure is logged at Error and counted `exhausted` once, when the update starts waiting, not on every later
  try (D5).

## Impact

`processor/rule/entity_input.go` and its integration tests; `processor/rule/docs/entity-watching.md` and
`operations.md`; the `rule-processor` spec. No new configuration key, export, bucket or dependency. Estimate: about 200
production lines and 550 test lines. Overlapping open pull requests: #850 (`SaveRule`, the `rule-config` spec) and #849
(`service`) touch none of these files today; either merge order works.
