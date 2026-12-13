# Design: verify-974-scoped-integration

Issue #974. Base `b1b70571`. Every `file:line` below is at that commit.

## Context

- **Verify** walks one step list (`scripts/verify.sh:34`); the `integration` group runs `ateam:doctor`,
  `test:integration` and `cover:check` (`:23`). CI runs that group in the `Integration` job
  (`.github/workflows/ci.yml:112`), which already checks out full history (`:80`); a push to `main` runs CI too (`:5`).
- **`test:integration`** (`Taskfile.yml:137-147`) runs `go test -race -failfast -tags=integration ... -coverprofile`
  over `{{.CLI_ARGS | default .PKGS}}`, `PKGS` from `scripts/test-pkgs.sh integration`, then writes the tree's
  fingerprint to `coverage/integration.tree` only after `go test` passed. `toolcheck`'s `TestUnitInvocationsPinned`
  holds those lines (`internal/harness/toolcheck/mergegate_test.go:41-56`).
- **`cover:check`** (`scripts/cover-check.sh`) checks 31 floors; 13 of them read the integration profile (`integration`
  or `merged`) and belong to integration packages. It refuses a profile whose fingerprint is not the tree's (`:107`).
- **The tool-test step already selects by change**: `scripts/tools-changed.sh` finds the changed files (merge base
  with `origin/main` plus untracked files outside CI; the PR's base in a `pull_request` run; everything on a `push`,
  another event or a git failure, `:29-50`) and matches them against trigger paths (`:20`).
- **What the imports cannot see** (every integration package's files searched for reads, embeds and subprocesses):
  the two embeds sit beside their package (`internal/harness/natsfixture/fixture.go:50` embeds the NATS image pin,
  `gateway/graph-gateway/execute.go:17`); `testdata/` reads are inside the reading package. Reads outside the package:
  `graph/clustering/keywords_scorecard_test.go:53`, `processor/graph-query/scorecard_integration_test.go:46` and
  `internal/harness/scorecard/measure.go:42` read `graph/lexical/testdata/scorecard/`;
  `service/storage_observability_http_test.go:463` reads `configs/prometheus/`; `service/startup_observability_amendment_test.go:138`
  reads `metric/*.go`, which `service` imports. `internal/harness/scorecard/task_test.go:21` runs `task`.
- **Measured** (`notes/measure.md` holds the script and output): 29 integration packages, 1,513 package-seconds in run
  48842841267; `processor/rule` 279 s, `processor/graph-query` 255 s, `internal/smoke` 221 s. Wall time for a subset
  is estimated as the larger of its slowest package and its sum times 817/1,513 (the run's ratio at `-p 2`).
  `internal/smoke` imports nearly everything, so most selections carry its 221 s.

## Goals / Non-Goals

Goals: the issue's "Done when" list. Non-goals: making the slow packages faster; splitting the CI job (#798);
selecting unit tests (D6); any change to `go test`'s flags.

## Decisions

**D1. What a change reaches: Go's import graph, test imports included (recommended).** A changed file belongs to the
nearest folder at or above it that holds a `.go` file (so `processor/rule/testdata/x.json` is `processor/rule`, and
`docs/` or `openspec/` belong to no package; the module root has no Go files). An integration package runs when a
changed package is the package itself or in the `Deps` of any of its test variants:
`go list -tags integration -test -f '{{.ImportPath}} {{join .Deps " "}}' <integration packages>`, one call, under a
second. Other options: folder prefixes alone (misses every importer), or a hand-kept map (drifts). A change to test
files only still selects every importer, which over-selects a little. If `go list` fails, everything runs and the
output says why. Adopter seam: none; a new integration package or a new import is picked up with no edit.

**D2. What runs everything: one list in `scripts/integration-changed.sh` (recommended).** `go.mod`, `go.sum`,
`.task-version`, `Taskfile.yml`, `.github/workflows/ci.yml`, `internal/harness/natsfixture/nats-image`, the scripts on
the integration path (`verify.sh`, `test-pkgs.sh`, `tree-state.sh`, `cover-check.sh`, `changed-files.sh`,
`integration-changed.sh`), `graph/lexical/testdata/` and `configs/`. Other option: map each of the last two to its
readers only; it saves time on rare changes and adds a second list to keep true. Adopter seam: a test that starts
reading a file outside its own package must add that path here; review checks it (Risks).

**D3. Where it runs (recommended: a new step, the full task unchanged).** A new `task test:integration:changed` runs
the script, which prints the packages it runs and skips, then calls `task test:integration -- <packages>`, or
`task test:integration` for everything, or runs nothing. It replaces `test:integration` in `verify.sh`'s list and in
the `integration` group. `task test:integration` keeps its default of every package. In CI a `push` runs everything
(as for tool tests); tags add no trigger, since a tag is cut on a `main` commit that ran everything on its push. Other
option: add `tags: ['v*']` to `ci.yml`, which reruns the same tests on the same commit.

**D4. Coverage (recommended: check what ran).** `test:integration` also writes the packages it ran to
`coverage/integration.pkgs`, beside the fingerprint and under the same rule (removed first, written only after a
pass). When nothing is selected, the script writes an empty list and the fingerprint itself. `cover:check` skips, and
names, each `integration` or `merged` floor whose package is an integration package not in that list; every other
floor is checked as today. A missing list fails as a missing fingerprint does now. Why that is safe: an unselected
package has the same code, tests and imports as on the base. Other option: always run the 13 packages with a floor
(584 package-seconds, about 315 s) on every change.

**D5. One changed-files rule (recommended).** `scripts/changed-files.sh` prints the changed files, or exits 3 with a
reason when everything must run (push, other event, no merge base, git failure). `tools-changed.sh` and
`integration-changed.sh` both call it; the merge-gate requirement "How the changed files are found" then covers both.
Other option: copy the 25 lines into the new script, with two rules to keep equal.

**D6. Unit tests stay as they are (recommended; the issue leaves it to you).** They are 189 s and run in the `Checks`
job, in parallel with `Integration`, so CI's wall time is set by the longer job; selecting them saves about three
minutes locally and almost nothing in CI, and `test:repeat` is how this repository finds flakes.

**D7. A break the rule misses.** It shows on the `main` push run, which runs everything. A red `main` already stops
the coordinator; the fix is filed and the path the rule missed is added to D2's list in the same pull request.

## Risks / Trade-offs

- **A read the list does not name.** A test that starts reading a file in another folder, or runs a program built
  from one, is unseen until `main`. Review only; the list and the reads above go in the script's comment.
- **`main` finds it later.** The cost of D1 is the issue's first owner decision: a break by an unseen route is found
  after the merge.
- **Estimates, not runs.** The times use one run's package times and today's imports for older pull requests.

## Migration Plan

One pull request. Tests first (`toolcheck`, planted modules as `TestTestPkgsLists` does), then the scripts and pins,
then docs and specs. Revert is the pull request's revert.

## Open Questions

1. **Owner:** accept that a local pass covers less (D1, D7)? Recommended: yes.
2. **Owner:** full run on the fixed list (D2)? Recommended: yes. No tag trigger (D3)? Recommended: none.
3. **Owner:** skip floors whose package did not run (D4)? Recommended: yes.
4. **Owner:** unit tests stay as they are (D6)? Recommended: yes. One changed-files script (D5): recommended.
