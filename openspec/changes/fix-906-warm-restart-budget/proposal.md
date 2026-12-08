# Proposal: fix-906-warm-restart-budget

Approved-by:

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the composed-stack
scenario "Restart over 132 MB of entity state" names the bytes, not the entity count, and still holds. Closes #906.
Milestone `v0.1.0-alpha.15`.

## Why

The red on `main` at `08a477cd` (run 48146939102) is not a `StartAll` that hung. The timeout dump shows the
restart began less than a minute before the deadline: the test connection's request-reply subscription (used last by
`statusRevision` just before the child starts) had waited under a minute, while its publish-acknowledgement
subscription had waited four. The test ran out of the package's shared 10-minute `go test -timeout` on a slow
runner: in that run the packages beside it took 2-5x their usual time (`natsfixture` 37 s against 17 s, before smoke
even started; `scorecard` 169 s against 48 s; `tlsutil` 30 s against 6 s). Locally, under `-race`, `GOMAXPROCS=2`
and eight busy loops, four runs passed (357-408 s); where timed, the restarted `StartAll` returned in about 30 s.

Most of the test's time is graph-index indexing 16,000 new entities in the first stack: about 4 minutes of the 5m22s
seeding under that load; every other index and the websocket view had caught up 12 s later. graph-index's cost is
per entity; the fault the test is for (the boot's replays passing the server's default `max_pending`) depends on
bytes. #902 did not change this: the smoke package took 293-324 s on its branch, inside the 292-402 s of the runs
before it.

## What changes

- The test seeds the same bytes in a quarter of the entities: 4,000 entities of 32 KiB instead of 16,000 of 8 KiB,
  in batches of 250 instead of 1,000, so each batch is still about 8 MiB. `ENTITY_STATES` stores about 134 MB,
  twice the default `max_pending`. The comment above the constants says why the count is low and the bytes are not.
- Measured under the same load: 200 s for the whole test against 357-408 s. Unloaded: 80 s against 159 s.
- Still able to fail: with the shape changed and the server at the default `max_pending`, the test fails with
  "the server closed 1 connection(s) as slow consumers during the restart"; today's shape fails the same way (2).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Cut the test's cost, not raise the deadline.** Recommended: a test-only change of three constants, no CI or
  Taskfile change, fits a release milestone. Other option: raise `task test:integration`'s `-timeout 10m`, which
  the `integration-test-runner` spec and toolcheck pin, for every package; that is CI plumbing for `backlog`.
- **No issue for graph-index's first-indexing rate** (about 235 entities/s unloaded, 60/s under load). Recommended:
  no contract states a rate, and this change no longer depends on it. Other option: file it for `backlog`.

## Impact

`internal/smoke/warm_restart_integration_test.go` only: three constants and their comment. No production code,
exported symbol, spec, doc or CI change. No other open pull request touches the file.
