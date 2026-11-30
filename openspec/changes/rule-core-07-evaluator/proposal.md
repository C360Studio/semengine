# Proposal: rule-core-07-evaluator

Approved-by:

Track: `design`. Rule-core split plan PR 7. Changes `rule-state`; adds `rule-firing`. Closes #25, #28, #702.

## Why

A loaded rule cannot fire yet. At SemStreams a rule's cooldown is shared by all entities and lost on restart, and
inside it a matching rule runs its exit and then its entry again. Every-N counts per rule in memory. The firing cap
stops an action with only a log line: semboids' steering stops for a boid after its third zone entry, and semteams'
runs stalled at the cap until their authors opted out.

## What changes

- One evaluation per rule and entity: it reads the rule's stored record, decides entry, exit, steady match or
  recovery, applies cooldown, every-N, each action's guard and cap, runs the list, then saves the record.
- Cooldown, the every-N count and the firing counts live in that record, per rule and entity, and survive restarts.
- A capped action moves a metric and leaves a fact on the entity that another rule can watch.
- A deny result stops the rest of the list; any other failure is reported and the list goes on.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A judge reads the design before any code** (task 1.2), as your ruling of 2026-11-29 on #9 allows.
- **The entity fence and the owner lane move to the PRs that first use them (recommended).** Neither has a caller
  here: the fence goes to the entity watch (PR 10), the lane to cron or hot reload. The other way carries both unused.
- **Cooldown holds back what a match fires, per entity (recommended).** Two entities no longer share a window; a
  restart does not reopen it; an entry held back fires at the first match after the window; leaving is never held.
  The other ways: the rule counts as not matching inside the window, so it exits and re-enters as at SemStreams; or
  everything, exits included, waits for the window.
- **Every-N counts per rule and entity and is kept (recommended).** One entity's matches no longer move another's
  rhythm, and a restart or rule reload does not restart the count. No product uses it. The other way counts across
  all entities, in memory or in one record every evaluation must update.
- **The firing cap never resets, as SemStreams intends (recommended).** An action fires at most 3 times per rule and
  entity, failed attempts included, unless its author sets a number or 0 for no cap; only editing the action starts
  over. semboids then sets 0 on its steering actions or keeps the stop. The other way resets the count when the rule
  stops matching, which no longer bounds loops that enter and leave.
- **A capped action leaves a fact on the entity (recommended).** Each skip moves a metric and logs a warning; the
  first adds one statement to the entity, once, which another rule can match. Without graph writes only the metric
  and the warning remain. The other ways: a field only the capped rule can read, or a published message.
- **A failed action does not stop the list and is not retried (recommended).** It is logged and counted by type and
  error class, and its rule moves on, as today. A deny stops the list. The other way leaves the record unsaved on a
  transient error so a redelivery reruns the whole list, completed actions included.
- **The record is saved after the actions (recommended).** If the save fails or the process dies first, the next
  evaluation can fire again: at least once, never silently lost. The other way saves first and can lose a firing.
- **The evaluator stays inside the rule package (recommended).** semteams' two contract tests that build it move to
  the rule processor from PR 8. The other way exports one evaluator type.
- **Previous values stay limited to fields a change condition names, and `$now` stays the wall clock
  (recommended).** The other way keeps every field's previous value and uses the firing's time.
- **The gates are proved by a generated run against a reference model (recommended).** Examples prove the store.

## Impact

`processor/rule` (partial until PR 12), the ledger, the rule docs (`state-tracking.md` new). About 2,966 SemStreams
lines carried in three review units. From PR 8: semboids and semteams see per-entity cooldown and every-N, a cap
metric and fact, and semteams' evaluator tests move.
