# Proposal: test-file-selection-1003

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:42fa5f48b886

Track: `quick`: changes one existing requirement of one capability (`integration-test-runner`) and adds none.
Closes #1003.

## Why

`task verify` runs the integration tests of every package a change can reach through Go's imports
(`scripts/integration-changed.sh`). It treats a changed `_test.go` file like changed code. But Go compiles a package's
`_test.go` files only into that package's own tests; no other package can import them. So a test-only change to a
widely imported package reruns tests it cannot affect.

Of the 15 pull requests #1003 names, 12 changed no run-everything file. Integration packages each selects, replayed
over the import graph of `main` at `1ac93950` (task 1.3 repeats the command):

| Pull request | Today | With this change |
| --- | --- | --- |
| #907 | 1 | 1 |
| #924 | 7 | 2 |
| #954 | 9 | 1 |
| #975 | 5 | 1 |
| #980 | 0 | 0 |
| #981 | 3 | 1 |
| #984 | 18 | 10 |
| #985 | 16 | 3 |
| #986 | 15 | 3 |
| #987 | 27 | 2 |
| #989 | 7 | 2 |
| #993 | 28 | 15 |

Package counts, not times: the time saved depends on which packages remain, and was not measured.

## What changes

- A changed file whose name ends in `_test.go` selects only the package it belongs to, when that package has
  integration tests. Packages that import it are reported as skipped.
- Unchanged: a non-test `.go` file, a test helper included, still reaches every package that depends on its package;
  a non-Go file such as `testdata` still counts as a change to its package and reaches the same packages; the
  run-everything list, a push to `main` and an unreadable import graph still run every package.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A test-only change no longer reruns the packages that import the changed one.** Recommended: their code, tests
  and imports are the same as on `main`, so their results and coverage cannot change because of it. The one route left
  is a test that reads another package's `_test.go` file as data; a search at `1ac93950` found no integration test
  that does, and a future one adds that path to the run-everything list, as the script already asks. A push to
  `main` still runs every package. Other option: leave the selection as it is.

## Impact

`scripts/integration-changed.sh`, its test in `internal/harness/toolcheck/integrationchanged_test.go`, the
`integration-test-runner` spec and one paragraph of `docs/testing.md`. No Go production code, CI workflow, `AGENTS.md`
or agent contract changes, so no file PR #1008 edits. The script is on its own run-everything list, so this pull
request runs every integration package. How CI runs those packages is #798, not this change.
