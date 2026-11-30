# Proposal: rule-core-07-evaluator

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:d7812fb25954

Track: `design`. Split plan PR 7. Changes `rule-state`, `rule-definitions`; adds `rule-firing`. Closes #25, #28, #702.

## Why

A loaded rule cannot fire yet. At SemStreams a rule's cooldown is shared by all entities and lost on restart, and
inside it a matching rule runs its exit and then its entry again. Every-N counts per rule in memory and never gates an
entry. The firing cap stops an action with only a log line: semboids' steering stops for a boid after its third zone
entry, and semteams' runs stalled at the cap until their authors opted out.

## What changes

- One fire function applies cooldown, every-N, each action's guard and cap and runs a list; the message and entity
  paths reach it through one evaluation that reads and saves the rule's record; cron (PR 11) calls it directly.
- Cooldown, the every-N count and the firing counts live in that record, per rule and entity, and survive restarts.
- A capped action moves a metric and leaves a fact on the entity that another rule can watch.
- A deny stops the rest of the list; any other failure, a broken action guard included, is counted and the list goes on.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A judge reads the design before any code** (task 1.2), as your ruling of 2026-11-29 on #9 allows.
- **The fire function is told which list to run, not handed it as the approved sketch has (recommended),** since exits
  and the restart re-run are never held and cron has no cap. The other way leaves those gates to each caller.
- **The fence goes to the entity watch, the owner lane to its first user (recommended).** The other: carry both unused.
- **Cooldown holds back what a match fires, per entity (recommended).** Entities no longer share a window, and a restart
  does not reopen it. A held entry fires at the next update or restart after the window; nothing re-checks when it ends.
  Leaving a match and the restart re-run are never held. Other ways: the rule counts as not matching inside the window
  (it exits and re-enters, as today), or the re-run is held and lost.
- **Every-N counts per rule and entity, kept across restarts (recommended).** The count runs across entries and steady
  matches and never resets, so a list fires on whichever match reaches a multiple of N; a skipped entry waits for it. A
  message keyed by its own ID matches once. With N above 1 its list never fires. Cooldown and the firing cap never bind
  for that key. PR 9 settles message keys. Other ways: reset the count on leaving a match, so each entry takes N matches
  in a row; count a skipped entry as entered, so the entry almost never fires; or one count across all entities.
- **The firing cap never resets, as SemStreams intends (recommended).** At most 3 firings per rule, action and entity
  unless the author sets a number or 0 for none, counted in the saved record, failed attempts included; a crash or a
  failed save after the effect can repeat one. A new cap key starts a fresh count, as does deleting the entity's stored
  records (PR 10). semboids sets 0 on its steering or keeps the stop. The other way resets on leaving a match:
  enter-and-leave loops go unbounded.
- **A capped action leaves a fact on the entity (recommended).** Each skip moves a metric and logs a warning; the first
  adds one statement to the entity through graph-ingest, as any rule's add does, changing neither graph-ingest nor its
  bucket; a failed write is logged and counted. An edited action's old statement stays. Without graph writes only the
  metric and the warning remain. Other ways: a field only the capped rule can read, or a published message.
- **A failed action is counted and not retried; the list goes on (recommended).** A guard that cannot be evaluated is a
  failure too, not a silent skip, and a guard reading what its rule's path never has is refused at load (no product rule
  has one). A deny stops the list. The other way reruns the whole list after a transient error.
- **The record is saved after the actions (recommended).** If the save fails or the process dies first, the next
  evaluation can fire again: at least once, never silently lost. The other way saves first and can lose a firing.
- **The evaluator stays unexported (recommended):** semteams' two tests of it move to PR 8's processor. Or export it.
- **Previous values stay limited to fields a change condition names, and `$now` stays the wall clock (recommended).**
  The other way keeps every field's previous value and uses the firing's time.
- **The gates are proved by a generated run against a reference model (recommended).** Examples prove the store.

## Impact

`processor/rule` (partial until PR 12), the ledger, the rule docs. About 2,966 SemStreams lines in three review units.
From PR 8: per-entity cooldown and every-N, a cap metric and fact; semteams' evaluator tests move.
