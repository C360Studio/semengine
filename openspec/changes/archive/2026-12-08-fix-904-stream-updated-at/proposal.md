# Proposal: fix-904-stream-updated-at

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:22c9d695753c

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the contract is
`graph.EntityState.UpdatedAt`'s doc comment, "when this entity state was last modified" (`graph/types.go:41`), which
the stream lane's create breaks. Closes #904. Milestone `v0.1.0-alpha.15`, ahead of #870.

## Why

An entity graph-ingest creates from the entity stream is stored with `updated_at` zero, and keeps it until a later
write merges into it. The stream lane builds the state with `ID`, `Triples` and `MessageType` only
(`processor/graph-ingest/ingest.go:207-211`), and the create branch stores it as given
(`processor/graph-ingest/entity_writes.go:185-212`). Every other write stamps it: the merge branch
(`entity_writes.go:269`), reconcile, append, and the mutation create when zero. The temporal index (#870, PR #902)
indexes an entity with no observation at its write time, so every stream-created, never-edited entity has no time to
index: 11 of 12 in the smoke stack.

## What changes

- The stream lane sets `UpdatedAt: time.Now()` where it builds the state, so a create stores its write time. A merge
  keeps stamping its own, as today. Both lanes that decode a stream message (entity and import) share this code.
- A stream-lane regression test drives the persisted create (decode, then `processIngest` on an absent key, read back
  from `ENTITY_STATES`) and checks the stored time lies between bounds taken before and after the write; the
  statement's own timestamp is years earlier, so neither zero nor the statement's time passes. It fails on today's
  code.

What an operator sees change: a newly created entity's `updated_at` is its write time instead of
`0001-01-01T00:00:00Z`. No subject, reply shape, stored field or configuration changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Stamp at the stream lane, nowhere else.** Recommended: the one line the hold-my-beer judge ruled on PR #902
  (comment 7520107284). No guessed time on the temporal side, no repair worker, no clock interface, no migration.
  Other option: none offered by that ruling.
- **Entities already stored with zero stay zero until their next write.** Recommended: deployments wipe rather than
  migrate, and any later write stamps the time. Other option: a one-off repair pass, which the ruling excludes.
- **No spec delta.** Recommended: the field's doc comment already promises the behaviour, and `graph-entity-writes`
  states no requirement on `updated_at` for any lane. Other option: add a scenario to that spec saying every lane's
  write stamps `updated_at`.

## Impact

`processor/graph-ingest/ingest.go` (one field) and `merge_entity_integration_test.go` (one test). No exported symbol,
`go.mod` or doc change; no doc states the zero. Merge order: before PR #902 (#870), which waits on it; no other open
pull request touches these files.
