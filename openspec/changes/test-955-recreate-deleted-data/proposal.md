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

The survey (`notes/survey.md`) read the 41 delete sites in integration tests on `origin/main` at `9525bf3d` (43 direct
calls, less #953's own-server test and the fixture's empty `LEFTOVER` cleanup) and measured what each stream held. With
a planted leftover directory, which puts the server in the failed-move state at once, three tests fail in the same test
(`TestWatchLossClosesAndRecovers`, `TestDeletingRecordsRebuildsEveryEntity`, `TestRestartWithoutRecordsListsOnce`), and
one across tests: after `TestWatchLossStopsSnapshotDelivery` deletes 80 entities, `TestNotReadyRefusesUpgrade`
receives them. In `pkg/graphview` a later test's new bucket holds the deleted entry. Under `go test -count=2`,
`TestStoreHistoryMatchesModel` creates `HISTORY_1` again, because its bucket counter is local to the test.

## What changes

- Each delete of a populated name another test can open purges the stream first, as the reset does: 13 sites in 8
  packages (`notes/survey.md`, "purge"), through a local `deleteBucket` helper where a package has several, graph-index's
  existing helper, or inline.
- `TestStoreHistoryMatchesModel` numbers its buckets with a package-level counter, as `graph/embedding` already does, so
  repeated runs get disjoint names; the completed-history count stays local.
- `docs/test-infrastructure.md`, shared-server section, states the rule below and when to use an own server instead.

With the change, every planted probe passes, the cross-test ones included (`notes/survey.md`).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Purge before the delete, locally at each site.** Recommended: it removes the data as the reset does, and no
  purged test needs numbering to restart at 1. Other options: one `natsfixture` helper (adds a nats-fixture spec
  Requirement, so the design track); an own server per test (one container start each); a reset that waits until the
  server has removed deleted streams (a `docker exec` per reset).
- **The reuse criterion.** Recommended: count reuse over the lifetime of the package server, including repeated
  invocations of the same test. Before deleting a populated name another test can open, purge it unless the survey
  establishes that recovery cannot affect the result. Keep generated names unique for that server's lifetime. Sites
  that are empty at the delete, uniquely named, or recreated and unaffected in the same test are left alone. Other
  options: purge before every delete (27 more sites, most of them empty); purge only the four demonstrated failures.
- **Write the rule in `docs/test-infrastructure.md` only.** Recommended: one paragraph in the shared-server section.
  No check enforces it and no `AGENTS.md` row is added. Other option: a structural check, which cannot tell whether
  a name holds data.

## Impact

Integration test files in `graph/embedding`, `graph/follower`, `output/websocket`, `pkg/graphview`,
`processor/graph-clustering`, `processor/graph-index`, `processor/graph-query`, `processor/rule` and
`storage/objectstore`, and `docs/test-infrastructure.md`. No production code, exported symbol, spec, harness or CI
change. Nothing under `internal/harness/natsfixture` changes.
