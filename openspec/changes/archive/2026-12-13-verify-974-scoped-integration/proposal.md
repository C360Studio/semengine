# Proposal: verify-974-scoped-integration

Approved-by: Coby Leuschke (2026-12-13) sha256:3a7ff83e9327

Track: `design` (changes the `integration-test-runner` and `merge-gate` capabilities). Closes #974. Milestone
`test-discipline`; merges after #975 and #976. Gate files change: `Taskfile.yml`, `scripts/`, `ci.yml`, `AGENTS.md`.

## Why

`task verify` runs all 29 integration packages on every change. In the last green `main` run (48842841267,
`ab14cda4`) that step took 817 s, about 80% of a full verify, and a pull request pays it for the developer's run,
the reviewer's run and every CI push. A documents-only change pays it in full.

## What changes

- A new verify step runs the integration tests only of the packages the change can reach through Go's imports,
  test imports included, and prints which it ran and which it skipped. A change that reaches none runs none.
- A short list in one script names the changes the imports cannot see; any of them runs the whole suite.
- `task test:integration` with no arguments still runs everything; a push to `main` in CI runs everything.
- `task cover:check` checks each coverage floor whose package ran, and names the floors it skipped.

Time, estimated from each package's time in run 48842841267 and the imports at `b1b70571` (design, "Measured"):

| Pull request | Integration packages | Integration step |
| --- | --- | --- |
| #944, documents only | 0 of 29 | 817 s -> 0 s |
| #923, one leaf package (`graph-index-spatial`) | 2 of 29 | 817 s -> about 220 s |
| #954, a core package (`graph-ingest`) | 9 of 29 | 817 s -> about 510 s |

A change to `natsfixture` (#952) still runs 28 of 29, and `go.mod` (#948) runs all 29.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A local pass covers less on a small change** (recommended, the trade you asked to weigh): a step still ends at a
  local `task verify` pass, but that pass runs only what the change can reach. A break that reaches a package by a
  route the rule cannot see shows on `main` after the merge, where every test still runs, not before it (D1, D7).
- **What runs everything is a short fixed list** (recommended): module files, the NATS image pin, the scripts and
  workflow that run the tests, and the two folders whose files tests in other packages read. A change to one of
  them runs all 29 packages, rather than a smaller set worked out per file (D2).
- **No extra run at a tag** (recommended): every tag sits on a `main` commit whose push run already ran every test.
  The other option adds tags to CI's triggers, which runs the same tests again on the same commit (D3).
- **Coverage floors are checked only where the tests ran** (recommended): a package whose tests did not run has the
  same code, tests and imports as on `main`, so its floor cannot have moved. The other option always runs the 13 integration
  packages that have a floor, about 300 s on every change, a documents-only one included (D4).
- **Unit tests stay as they are** (recommended): they run in the other CI job, alongside the integration tests, so
  selecting them would shorten a local run by about three minutes and CI's time hardly at all (D6).
- **Both "changed files" rules become one** (recommended): the tool-test step and the new step read the same list
  of changed files from one script (D5).

## Impact

Code: one new script (`scripts/integration-changed.sh`), one shared script (`scripts/changed-files.sh`),
`scripts/tools-changed.sh`, `scripts/verify.sh`, `scripts/cover-check.sh`, `Taskfile.yml`, and their `toolcheck`
tests. Docs: `docs/testing.md`, `docs/test-infrastructure.md`, the preflight skill, the two specs, and the
`AGENTS.md` and `.agents/rules-index.md` rows. `ci.yml` keeps its jobs; only comments change. Not in scope: why three
packages take half the suite, and splitting the CI job (#798).
