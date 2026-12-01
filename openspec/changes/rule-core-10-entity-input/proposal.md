# Proposal: rule-core-10-entity-input

Approved-by:

Track: `design`. Split plan PR 10. Changes `rule-processor` and `entity-state-follower`. Closes #789.

## Why

The rule processor reads messages, but a rule written for entities is still refused, so no rule fires when the
graph changes. SemStreams' entity path kept its own copy of the watch, startup wait and readiness heartbeat the graph
components share, and listed every watched pattern twice. It turned rule evaluation off for the whole process when
one stored entity could not be read, could re-run a restart's recovery twice, and dropped a lookup that failed once.

## What changes

- A rule pack with an entity input follows the graph's entity store and fires every enabled entity rule whose
  pattern matches a changed entity, on the same per-entity lanes, stop and drain as messages.
- After a restart each entity is recovered once; a rule whose lookup failed for a moment is retried a few times,
  alone. A deleted entity fires its rules' exit actions, then its stored rule state is removed.
- An entity that cannot be read is skipped and reported until written again; other entities keep firing.
- Each pack publishes its own startup-done status, reached once every replayed update has been dealt with. Health
  names a lost feed and damaged entities.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A judge reads the design before any code**, as your ruling of 2026-11-29 allows.
- **Use the graph's shared entity follower (recommended),** with one small addition: it marks which updates came
  from the startup replay. The other ways copy the watcher again, bend a view built for screens, or read the
  store's position once at start.
- **The rules' own patterns decide which entities are watched (recommended).** The old watch-pattern list is
  refused, and the entity settings are refused without an entity input. semteams deletes one key.
- **The extra entity message is not built (recommended).** Nothing reads it since you dropped graph events.
- **Watch keys only and read each entity when its rules run (recommended).** An optional delay folds quick updates;
  graph-index's folding helper moves to a shared place so both use it.
- **Starting fails when the entity store never appears (recommended),** after the graph components' wait.
- **No special skip for a rule's own writes (recommended).** The firing cap stops a rule feeding itself, unless the
  rule turns its cap off, which then loops on its own writes.
- **Every update is finished exactly once, failures counted but never holding readiness back (recommended).**
- **Recover once per entity after a restart; retry a failed lookup or read up to three times, a second or two
  apart, but not once stopping has begun (recommended).** A rule that already acted is not run again; a lasting
  failure is not retried. A retry can hold other work on its lane for about three seconds.
- **Clean up a deleted entity's rule state only when some could exist (recommended),** so a restart does not list
  the state store once for every entity ever deleted.
- **Each pack gets its own status key, and rule publishes no readiness gauges (recommended).** The other way
  changes the shared gauges for every graph component.
- **Run one copy of a pack that has entity rules (recommended).** Two copies would each run every action. Stated,
  not enforced.
- **The duplicate filter, the runtime watch change and its generations are not carried (recommended).** The lanes
  and saved state cover the filter's cases, and the watch is fixed at boot.
- **Entity updates share the message lanes, and get their own two counters (recommended).**

## Impact

`processor/rule`, `graph/follower` (one entry field), `graph/readiness` (the rule key), graph-index (its folding
helper moves), the rule docs, `docs/boot.md`, the ledger. About 1,050 production and 3,000 test lines written.
semteams deletes one config key and changes two contract tests; semboids changes nothing. Merges after #761 if
that lands first.
