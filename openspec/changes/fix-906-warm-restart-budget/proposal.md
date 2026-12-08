# Proposal: fix-906-warm-restart-budget

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:2390b2bdc5b8

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the composed-stack
scenario "Restart over 132 MB of entity state" names the bytes, not the entity count, and still holds. Closes #906.
Milestone `v0.1.0-alpha.15`.

## Why

The red at `08a477cd` (run 48146939102) is `go test -timeout 10m` ending the smoke package while
`TestSmoke_WarmRestartOverALargeStore` waited on the restarted stack. The dump does not say when the restart began
(judge ruling, PR #907 comment 7531531386), so the cause was reproduced locally instead: the whole smoke package, as
CI runs it (`-race` binary, `-test.timeout 10m`, the failing run's shuffle seed 1796759646147192331), with
`GOMAXPROCS=2` and N busy loops beside it on a 12-core Mac. Each run logged the test's phases with wall times:

| load | today's shape (16,000 x 8 KiB) | proposed shape (4,000 x 32 KiB) |
| --- | --- | --- |
| 8 loops | pass, 511 s; `StartAll` 36 s | pass, 321 s; `StartAll` 28 s |
| 16 loops | **timed out at 10m0s**; test 8m56s, `StartAll` 51 s | pass, 371 s; `StartAll` 44 s |
| 20 loops | **timed out at 10m0s**; test 9m22s, `StartAll` 59 s | pass, 403 s; `StartAll` 54 s |

Times: the whole package; the warm-restart test alone where the package timed out; the restarted `StartAll`.

In every run the restarted `StartAll` returned within a minute; no hang was seen. The time goes to the first stack:
at 16-20 loops the wait for the indexes after graph-ingest acknowledged every input was 5m23s-5m34s of the seeding,
and in an earlier timed run graph-index was all of that wait but 12 s. graph-index's cost is per entity, while the
fault this test is for (the boot's replays passing the server's default `max_pending`) depends on bytes. In CI,
the packages beside smoke in the failing run took 2-5x their usual time (`natsfixture` 37 s against 17 s, before
smoke started; `scorecard` 169 s against 48 s).

## What changes

- The test seeds about the same bytes as a quarter of the entities: 4,000 entities of 32 KiB in place of 16,000 of
  8 KiB, in batches of 250 in place of 1,000, so each batch is still about 8 MiB. `ENTITY_STATES` stores about
  134 MB, twice the default `max_pending`. The comment above the constants explains why the count is low and the
  bytes are not.
- The test writes each phase (first stack started, seeding acknowledged, store indexed, first stack stopped,
  restart started, restarted `StartAll` returned, snapshots applied) to stderr with the wall time. `go test -timeout`
  drops a running test's `t.Logf` output, so a future timeout carries these lines instead.
- Still able to fail: with the server at the default `max_pending`, the new shape fails with "the server closed 2
  connection(s) as slow consumers during the restart"; today's shape fails the same way.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Cut the test's cost, not raise the deadline.** Recommended: a test-only change, no CI or Taskfile change; it fits
  a release milestone. Other option: raise `task test:integration`'s `-timeout 10m`, which the
  `integration-test-runner` spec and toolcheck pin, for every package. That is CI plumbing, a `backlog` item.
- **Keep the phase lines on stderr.** Recommended: they only print when the package fails, or under `-v`. Other
  option: drop them and rely on this reproduction.
- **No issue for graph-index's first-indexing rate.** Recommended: no contract states a rate, and this change no
  longer depends on it. Other option: file it for `backlog`.

## Impact

`internal/smoke/warm_restart_integration_test.go` only: three constants and their comment, plus a `progress` helper
that replaces three `t.Logf` calls. No production code, exported symbol, spec, doc or CI change. No other open pull
request touches the file.
