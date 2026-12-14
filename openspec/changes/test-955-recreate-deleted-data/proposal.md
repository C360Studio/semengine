# Proposal: test-955-recreate-deleted-data

Approved-by:

Track: `quick`. Integration test files and one developer doc change; no spec Requirement is added and no capability
under `openspec/specs/` changes. Closes #955. Milestone `test-discipline`.

## Why

A test's own delete of a stream or bucket on its package's shared NATS server can leave the deleted data on disk:
while an earlier deletion of the same name is still being removed, the server ignores the failed move of the files
(#953, `nats-server` `fileStore.Delete`, "Ignore errors."). The next stream of that name serves them, whether the same
test creates it again or a later test does. The reset cannot clean up: it purges only the streams it lists, and a
deleted stream is not listed.

The survey (`notes/survey.md`) read every delete in an integration test on `origin/main` at `9525bf3d` (40 sites, and
four callers of graph-index's delete helper) and measured what each stream held at the delete. With a planted leftover
directory, which puts the server in the failed-move state at once, three tests fail in the same test:
`TestWatchLossClosesAndRecovers` (websocket) and `TestDeletingRecordsRebuildsEveryEntity` and
`TestRestartWithoutRecordsListsOnce` (graph-index). One fails across tests: after `TestWatchLossStopsSnapshotDelivery`
deletes its 80 entities, `TestNotReadyRefusesUpgrade` receives them in its snapshot. Nine other sites delete a name that
holds data, which another test in the package creates again.

## What changes

- Each delete of a name that holds data, which this test or a later test may create again, purges the stream first, as
  the reset does: 12 sites in 7 packages (`notes/survey.md`, "purge"). A package with several sites gets a local
  `deleteBucket` helper; graph-index's existing helper purges for all its callers.
- `docs/test-infrastructure.md`, shared-server section: the reset cannot clean up after a test's own delete. Before
  deleting a name that holds data and may be reused, purge it. A test that needs sequences to start again at 1 gets its
  own server.

With the change, the planted probes pass, the cross-test one included (`notes/survey.md`).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Purge before the delete, locally at each site.** Recommended: it removes the data as the reset does, and no
  purged test needs numbering to restart at 1. Other options: one `natsfixture` helper (adds a nats-fixture spec
  Requirement, so the design track, in the package PR #979 changes); an own server per test (one container start
  each); a reset that waits until the server has removed deleted streams (a `docker exec` per reset).
- **Purge where a name holds data and may be reused; leave the rest.** Recommended: a site is left alone when the name
  is empty at the delete, unique to one run, or created again in the same test and unaffected there (the reset then
  purges it). Other option: purge before every delete, which changes about 30 sites that hold no data.
- **Purge the sites with no demonstrated failure.** Recommended: each holds data that any later test creating the name
  would read, and proving every later test unaffected costs more than the purge. Other option: purge only the four
  demonstrated failures.
- **Write the rule in `docs/test-infrastructure.md` only.** Recommended: one paragraph in the shared-server section.
  No check enforces it and no `AGENTS.md` row is added. Other option: a structural check, which cannot tell whether
  a name holds data.

## Impact

Integration test files in `graph/embedding`, `graph/follower`, `output/websocket`, `processor/graph-clustering`,
`processor/graph-index`, `processor/graph-query` and `processor/rule`, and `docs/test-infrastructure.md`. No production
code, exported symbol, spec, harness or CI change. Nothing under `internal/harness/natsfixture` changes.
