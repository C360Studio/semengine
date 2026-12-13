# Review round 1: fixes, and why the tests are examples

Record: <https://github.com/C360Studio/semengine/pull/977#issuecomment-7676606873>, `REQUEST CHANGES` at `a5bb25e7`.

## Generated checks or examples

The two scripts take interacting inputs: changed file names (spelling, folder, untracked or committed, the base
used), a package graph (direct and indirect imports, test-only packages, folders whose name ends in `_test`), and,
for coverage, package arguments in several spellings. The tests stay hand-written examples, for three reasons.

- **The oracle is the case itself.** Each case names the packages that must run, written by hand from the planted
  module (`b` reaches `a` through `c`; `d` reaches nothing; `e_test` holds package `e`). A generated check would
  need a second implementation of Go's import resolution to say what should run, which is the thing under test.
- **The failures found so far are about spelling, not combinations.** The round-1 defects were one input each: a
  quoted path, an import-path argument, a `_test` folder name. Each is a named case now, so a regression names the
  spelling that broke.
- **Each script call runs real `git` and `go list` in a planted repository**, at about half a second per case. A
  generated run of hundreds of cases would take minutes in a tool test that runs on every change to `scripts/`.

Witnesses, each shown failing before its fix (round-1 output in the pull request comment):

| Input | Case | Test |
| --- | --- | --- |
| Committed, untracked and pull-request paths outside ASCII | `paths outside ASCII`, `a CI pull request` | `TestChangedFiles` |
| A name git quotes even with `core.quotePath` off (a tab) | `a path git quotes` | `TestChangedFiles` |
| A tracked and an untracked file outside ASCII, two imports away | `a tracked file outside ASCII`, `an untracked test data file outside ASCII` | `TestIntegrationChanged` |
| A run-everything path outside ASCII | `run-all path configs/prometheus/alert-α.yml` | `TestIntegrationChanged` |
| A package in a folder named `e_test` | `a package in a folder named like an external test package` | `TestIntegrationChanged` |
| `./natsclient/...`, an import path, `./natsclient/` | `a focused run recorded as ...` | `TestCoverCheckSkipsFloorsWhoseTestsDidNotRun` |
| A recorded argument that names no package | `a recorded argument that names no package is refused` | `TestCoverCheckSkipsFloorsWhoseTestsDidNotRun` |

Not covered: a changed path holding a newline (git quotes it, so the run-everything path handles it, but no case
plants one), and `natsclient/...` without `./`, which `go test` also resolves to no package, so skipping its floor is
right.
