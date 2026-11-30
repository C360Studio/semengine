# Proposal: rule-core-07-evaluator

Approved-by:

Track: `design`. Split plan PR 7. Changes `rule-state`, `rule-definitions`; adds `rule-firing`. Closes #25, #28, #702.

## Why

A loaded rule cannot fire yet. At SemStreams a rule's cooldown is shared by all entities and lost on restart, and
inside it a matching rule runs its exit and then its entry again. Every-N counts per rule in memory and never gates an
entry. The firing cap stops an action with only a log line: semboids' steering stops for a boid after its third zone
entry, and semteams' runs stalled at the cap until their authors opted out.

## What changes

- One fire function applies cooldown, every-N, each action's guard and cap and runs a list; the message and entity
  paths call it through one evaluation that reads and saves the rule's record, and cron (PR 11) calls it directly.
- Cooldown, the every-N count and the firing counts live in that record, per rule and entity, and survive restarts.
- A capped action moves a metric and leaves a fact on the entity that another rule can watch.
- A deny stops the rest of the list; any other failure, a broken action guard included, is counted and the list goes on.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A judge reads the design before any code** (task 1.2), as your ruling of 2026-11-29 on #9 allows.
- **The entity fence goes to the entity watch, the owner lane to its first user (recommended).** Neither has a caller
  here. The other way carries both unused.
- **Cooldown holds back what a match fires, per entity (recommended).** Entities no longer share a window, and a
  restart does not reopen it. An entry held back fires at the next update after the window; nothing re-checks when
  the window ends. Leaving a match and the restart re-run are never held. Other ways: the rule counts as not matching
  inside the window (it exits and re-enters, as today), or the re-run is held and lost.
- **Every-N counts per rule and entity, kept across restarts (recommended).** A skipped entry waits, so the Nth match in
  a row fires the entry. A message keyed by its own ID never reaches a second match, so every-N above 1, cooldown and
  the cap never hold for it; PR 9 settles message keys. Other ways: a skipped entry counts as entered, so the entry
  almost never fires; or one count across all entities.
- **The firing cap never resets, as SemStreams intends (recommended).** At most 3 firings per rule, action and entity,
  failed attempts included, unless the author sets a number or 0 for no cap; only editing the action starts over.
  semboids sets 0 on its steering or keeps the stop. The other way resets on leaving a match, which no longer bounds
  loops that enter and leave.
- **A capped action leaves a fact on the entity (recommended).** Each skip moves a metric and logs a warning; the first
  adds one statement to the entity through graph-ingest, as any rule's add does, changing neither graph-ingest nor its
  bucket. An edited action's old statement stays. Without graph writes only the metric and the warning remain. Other
  ways: a field only the capped rule can read, or a published message.
- **A failed action is counted and not retried; the list goes on (recommended).** A guard that cannot be evaluated is
  a failure too, not a silent skip, and a guard reading what its rule's path never has is refused at load (no product
  rule has one). A deny stops the list. The other way reruns the whole list after a transient error.
- **The record is saved after the actions (recommended).** If the save fails or the process dies first, the next
  evaluation can fire again: at least once, never silently lost. The other way saves first and can lose a firing.
- **The evaluator stays inside the rule package (recommended).** semteams' two tests that build it move to the rule
  processor from PR 8. The other way exports one evaluator type.
- **Previous values stay limited to fields a change condition names, and `$now` stays the wall clock (recommended).**
  The other way keeps every field's previous value and uses the firing's time.
- **The gates are proved by a generated run against a reference model (recommended).** Examples prove the store.

## Impact

`processor/rule` (partial until PR 12), the ledger, the rule docs (`state-tracking.md` new). About 2,966 SemStreams
lines carried in three review units. From PR 8: per-entity cooldown and every-N, a cap metric and fact; semteams'
evaluator tests move.
