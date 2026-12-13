# Tasks: verify-974-scoped-integration

One pull request. Each new test is seen to fail before the code it covers, with the failure recorded in
`notes/<task>.md`, and is committed with that code, so every commit passes `task verify` on a clean tree. Premises
are at base `b1b70571`. Gate files this change edits: `Taskfile.yml`, `scripts/verify.sh`, `scripts/cover-check.sh`,
`scripts/tools-changed.sh`, two new scripts under `scripts/`, comments in `.github/workflows/ci.yml`, `AGENTS.md`,
`.agents/rules-index.md` and `.agents/skills/preflight/SKILL.md`.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`). A judge cannot: the change edits gate files.

## 2. One changed-files rule (D5)

- [x] 2.1 `scripts/changed-files.sh` from `scripts/tools-changed.sh:29-50`; `tools-changed.sh` calls it and runs
  `task test:tools` when it exits non-zero, after its reason. Tests first: `TestChangedFiles` (planted repositories:
  committed, uncommitted and untracked files, a rename, no `origin/main`, CI push, CI pull request, unknown event),
  and `TestToolsChanged` (`internal/harness/toolcheck/toolschanged_test.go:22`) keeps its cases, copying both
  scripts. Check: `task verify`.

## 3. Selection (D1, D2, D3)

- [x] 3.1 `scripts/integration-changed.sh` and `task test:integration:changed`, which runs only that script. Tests
  first, in planted modules with a stand-in `task` that records its arguments: `TestIntegrationChanged` with a library
  package `a`, an integration package `b` whose test imports `a` through `c`, and an integration package `d` that does
  not; a change in `a` runs `./b` only; a change to a `testdata` file of `d` runs `./d`; docs only runs nothing and
  writes an empty `coverage/integration.pkgs` and the fingerprint; each D2 path runs everything; a CI push runs
  everything; a failing `go list` runs everything. A mutant that drops `./b` from the selection is caught;
  `task mutate:check` takes only a Go file, so the mutant is applied to the script by hand and the run recorded in
  `notes/3.1.md`. Check: `task verify`.
- [x] 3.2 `test:integration` writes `coverage/integration.pkgs` (`Taskfile.yml:137-147`); `verify.sh` lists
  `test:integration:changed` in place of `test:integration` (`scripts/verify.sh:23,34`). Pins first:
  `TestUnitInvocationsPinned` (`internal/harness/toolcheck/mergegate_test.go:41-56`) gets the new line and the new
  task, and its sensitivity cases the package-list line dropped and `test:integration` left in verify; the verify group
  cases (`:240-251`) name the new step; `TestCIWorkflowPinned` (`:581`) gets the `integration` job's `fetch-depth: 0`.
  Check: `task verify`.

## 4. Coverage (D4)

- [x] 4.1 `scripts/cover-check.sh` reads `coverage/integration.pkgs`, skips and names an integration or merged floor
  whose integration package did not run, and refuses a missing list (`:102-111`). Tests first, beside
  `TestCoverCheckRefusesAnUnmeasuredTree` (`internal/harness/toolcheck/cover_test.go:249`): a skipped floor is named
  and passes; a listed floor below 80% fails; a missing list fails. Check: `task verify`.

## 5. Docs and rules

- [x] 5.1 `docs/testing.md` (`:44`, `:65-70`) and `docs/test-infrastructure.md` (`:117-120`) say what a verify pass
  runs and how to run everything; the preflight skill (`:44-69`); `.agents/contracts/semengine-developer.md:435` only
  if its sentence turns false. Check: `task docs:check`.
- [x] 5.2 `AGENTS.md` § 3 row "Integration tests ... run under plain `go test`" and § 5 row "A step ends at a local
  clean-tree `task verify` pass", with their `.agents/rules-index.md` rows (`:64`), say that a pass runs the
  integration tests the change reaches and `main` runs all. Check: `task ateam:doctor` (size and row parity).
- [x] 5.3 The time on three kinds of change, timed: in a local clone at this branch's head with its `origin/main`
  pointed at that head (this branch itself changes paths on the run-everything list), make one throwaway edit like
  each of #944 (a file under `openspec/`), #923 (a comment in `processor/graph-index-spatial`) and #954 (a comment in
  `processor/graph-ingest`), run `task test:integration:changed` and `task cover:check` for each, and record the
  times against the proposal's estimates in `notes/5.3.md`; the edits are never committed. Check: the note.

## 6. Archive

- [ ] 6.1 After the approving review record: `openspec archive verify-974-scoped-integration` and spec sync, in one
  commit touching only documents. Check: `task spec:check`.
