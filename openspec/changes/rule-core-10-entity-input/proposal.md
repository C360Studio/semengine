# Proposal: rule-core-10-entity-input

Approved-by:

Track: `design`. Split plan PR 10. Changes `rule-processor` and `entity-state-follower`. Closes #789.

## Why

The rule processor reads messages, but a rule written for entities is still refused, so no rule fires when the
graph changes. SemStreams' entity path kept its own copy of the watch, the startup wait and the readiness heartbeat
that the graph components share, and it listed every watched pattern a second time. It also turned rule evaluation
off for the whole process when one stored entity could not be read. It could re-run a restart's recovery twice for
one entity, and it dropped a lookup that failed for a moment.

## What changes

- A rule pack with an entity input follows the graph's entity store and fires every enabled entity rule whose
  pattern matches a changed entity, on the same per-entity lanes, stop and drain as messages.
- After a restart, each entity is recovered once. A rule whose lookup failed for a moment is tried again a few
  times, alone.
- A deleted entity fires its rules' exit actions, then its stored rule state is removed.
- An entity that cannot be read is skipped and reported until it is written again; other entities keep firing.
- Each pack publishes its own startup-done status. Health names a lost feed and damaged entities.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A judge reads the design before any code**, as your ruling of 2026-11-29 allows.
- **Use the graph's shared entity follower (recommended),** with one small addition: it says which updates came
  from the startup replay. The other ways keep a second copy of the same watcher, or bend a view built for
  screens.
- **The rules' own patterns decide which entities are watched (recommended).** The old list of watch patterns is
  refused as an unknown key, and the entity input must watch every entity. semteams deletes one key.
- **The extra entity message is not built (recommended).** Nothing reads it since you dropped graph events, so the
  plan's line for it is changed.
- **Watch keys only and read each entity when its rules run (recommended).** An optional delay can still fold quick
  updates into one.
- **Starting fails when the entity store never appears (recommended),** after the same wait the graph components
  use.
- **No special skip for a rule's own writes (recommended).** The firing cap already stops a rule feeding itself.
- **Recover once per entity after a restart, and retry a failed lookup up to three times, a second or two apart
  (recommended).** A rule that already acted is not run again, and a lasting failure is not retried.
- **Each pack gets its own status key, and rule publishes no readiness gauges (recommended).** The other way
  changes the shared gauges for every graph component.
- **Run one copy of a pack that has entity rules (recommended).** Two copies would each run every action. This is
  stated, not enforced.
- **The duplicate filter, the runtime watch change and its generations are not carried (recommended).** The lanes
  and saved state already cover the filter's cases, and the watch is fixed at boot.
- **Entity updates share the message lanes (recommended),** so one entity is handled in order across both inputs.
- **Two counters, for entity updates and entity failures (recommended),** instead of SemStreams' five.

## Impact

`processor/rule`, `graph/follower` (one field on its entry), the rule docs, `docs/boot.md`, the ledger. About 1,000
production and 2,900 test lines written, from about 7,600 SemStreams lines read. semteams deletes one config key
and changes two contract tests. semboids changes nothing. Merges after any nats.go update that lands first (#761).
