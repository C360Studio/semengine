# Proposal: test-955-recreate-deleted-data

Approved-by:

Track: `quick`. Two integration test files and one developer doc change; no spec Requirement is added and no
capability under `openspec/specs/` changes. Closes #955. Milestone `test-discipline`.

## Why

An integration test that deletes a stream or bucket on its package's shared NATS server, and then has one of the same
name created again, can read the deleted data back. The reset deleted the same name moments before; while that
deletion's files are still being removed, the server ignores the failed move of the test's own delete and keeps the
files, and the next stream of that name serves them (#953, `nats-server` `fileStore.Delete`, "Ignore errors.").

The survey (`notes/survey.md`) read every call that deletes a stream, bucket or object store in an integration test on
`origin/main` at `9525bf3d`: 40 sites, and the four callers of graph-index's delete helper. For each one that deletes a
name holding data and then recreates it, a `go test -overlay` copy put the server in the failed-move state at once by
planting a non-empty dot-prefixed directory in the container before the delete. Three tests fail with the plant:
`TestWatchLossClosesAndRecovers` (output/websocket: the snapshot after recovery holds the deleted entity too), and
`TestDeletingRecordsRebuildsEveryEntity` and `TestRestartWithoutRecordsListsOnce` (graph-index: the restarted component
finds the deleted records and rebuilds nothing). Eleven other recreating tests pass with the plant, two of them callers
of the same graph-index helper: they read nothing the old data changes. The rest never create the name again, or delete
it while it is empty.

## What changes

- graph-index's `deleteBucket` test helper purges the bucket's stream before deleting it. All four callers have
  graph-index create the bucket again; two fail without the purge, and the helper covers all four.
- `TestWatchLossClosesAndRecovers` purges `ENTITY_STATES` before deleting it.
- `docs/test-infrastructure.md` says a test that deletes and recreates a name purges it first, and gets its own
  server when the new stream's sequences must start again at 1.

With the change, the plant leaves an empty stream behind and all three tests pass (`notes/survey.md`).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Purge before the delete in the three exposed tests.** Recommended: it removes the data, as the reset does, and
  none of the three needs sequences or revisions to start again at 1. Other options: an own server for each (one
  container start each, about 0.4 s); have the reset wait until the server has finished removing deleted streams
  (a `docker exec` per reset in every package, and a change to `internal/harness/natsfixture`, which PR #979 also
  changes).
- **Leave the other sites as they are.** Recommended: each was read, and each that recreates a name holding data
  passed with the plant. Other option: purge before every delete in integration tests, which changes 30 sites with
  nothing to show.
- **Write the rule in `docs/test-infrastructure.md` only.** Recommended: the shared-server section already explains
  why the reset purges; one paragraph tells the next author. No check enforces it, and no `AGENTS.md` row is added.
  Other option: a structural check, which cannot tell a delete that is recreated from one that is not.

## Impact

`processor/graph-index/record_rules_integration_test.go`, `output/websocket/state_integration_test.go`,
`docs/test-infrastructure.md`. No production code, exported symbol, spec, harness or CI change; nothing under
`internal/harness/natsfixture` changes.
