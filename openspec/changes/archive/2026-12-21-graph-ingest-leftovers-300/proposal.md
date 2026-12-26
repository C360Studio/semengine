# Proposal: graph-ingest-leftovers-300

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:87ee50c75609

Track: `design`. One exported method of `processor/graph-ingest` goes (`design.md`, D1); every other change is
unexported code and tests in the same package. No spec Requirement changes. Closes #300. Milestone
`v0.1.0-alpha.19`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **graph-ingest's exported in-process create goes** (D1). Code that holds the graph-ingest component could
  create an entity by calling it directly, past the mutation protocol every other writer uses. Nothing here or
  in any consumer calls it; hierarchy inference, its one caller, keeps creating containers the same way, and the
  in-process create still reports the revision its one write produced, so its tests prove there was one write.
  The other choice keeps it as framework API with a contract line.
- **Five small leftovers land here; the rest are left, each with its reason** (D2). Landing: the stream lane
  checks an entity once instead of twice, and the test of its predicate check is made able to fail; the wait for
  a stream uses the shared retry helper and stops waiting after its last failed attempt; the delete request calls
  the delete directly; three identical clean-up functions become one; a doubled wrapper goes. Left: the reshapes of the
  append and replace results, moving the replace rule into `graph`, the repeated error shapes, the query
  handlers' own time limits and the prefix page's double encoding. The other choice lands only D1.
- **The entity cache question moves to its own issue in `backlog`, and #300 closes with this pull request**
  (D3). Whether the query cache pays for itself still needs a measurement against a real workload, and its
  bookkeeping keeps growing with failed writes until then. The other choice keeps #300 open for it.

## Why

Issue #300 collects the optional graph-ingest findings of #139 that the simplification wave did not take. The milestone
settles the surface beta.1 keeps and lands the last port-refactor leftovers. Measured on `main` at `de04db2b`
(`design.md`, Context), most items are already done; one exported method and a few small shapes remain.

## What Changes

- `Component.CreateEntity` goes; `createEntityWithReceipt` becomes `birthEntity(ctx, entity) (uint64, error)`,
  returning the atomic create's revision without a clone; the hierarchy store refuses a nil context and calls it.
- `applyIngest` prepares an entity once and calls `mergeEntityOnLane` directly; `ingestEntity` goes;
  `TestIngestEntity_InvalidPredicate_NothingPersisted` drives `applyIngest` so it fails without the lane's check.
- `waitForStream` calls `retry.DoWithResult` with the same 30 attempts and backoff, returning after the last.
- `handleCanonicalDelete` calls `deleteEntity` directly; `deleteEntityAtRevision` goes.
- The three `clearEntityPoisonOn*` functions become one; the inner `retry.NonRetryable` in the append callback
  goes.
- The graph-ingest admission-ledger row lists `CreateEntity` as removed; the PR body lists it for the upgrade page.
- A `backlog` issue carries #300 section C (the cache) with the growth note at `component.go:125-140`.

## Capabilities

None changed. `graph-ingest-recovery`'s "The entity cache stays usable through Stop" names a `CreateEntity` call;
the hierarchy store's `CreateEntity` is still that call.

## Impact

`processor/graph-ingest` (code and tests) and the graph-ingest row of `docs/admission-ledger.yaml`, which #930
(PR #1069), #635 (PR #1071), #155 (PR #1072) and #134 (PR #1073) also edit, each in another row. No other open
pull request touches `processor/graph-ingest`. Consumers (semsource, semteams, semboids, semmachina, semconnect)
call only `Register` and `DefaultConfig`.
