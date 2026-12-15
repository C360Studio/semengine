# Tasks: ci-798-integration-parallel

One pull request. Lines are on `main` at `1ac93950`. Gate file this change edits: `Taskfile.yml`.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`). Hold: OPEN-Q proposal awaits owner approval

## 1. Trial

- [ ] 1.1 Merge `main` with #1003 and #1004 in it, and record the `test:integration` step time of the latest five full
  runs of `main` at `-p 2` in `notes/measure.md`. When fewer than five exist after #1004, run the rest on `main` again.
  Hold: #1003 and #1004 merged
- [ ] 1.2 `requiredIntegrationCmds` (`internal/harness/toolcheck/mergegate_test.go:46`) takes `-p 4` first, and
  `TestUnitInvocationsPinned` is seen to fail against `Taskfile.yml`; then `Taskfile.yml:147` and its description
  (`:138`) change. Check: `task test:tools`, then `task verify` on a clean tree.
- [ ] 1.3 Five full CI runs at one head (`Taskfile.yml` is on the run-everything list, so each run here is full).
  Record each run's link, result, step time, end load and slowest packages in `notes/measure.md`. Check: all five
  green and the median step at least 25% below 1.1's. A red that the same commit does not show at `-p 2` ends the
  trial: restore `-p 2`, record the numbers and hand off with the split as the open question.

## 2. Documents

- [ ] 2.1 `docs/testing.md:69` and the `test:integration` row of `docs/admission-ledger.yaml:217-219`: the contract
  says `-p 4`, and the risk "inherited unmeasured" is replaced by what 1.3 measured. Check: `task docs:check`,
  `task ledger:check`.
- [ ] 2.2 The pull request body records the before and after wall time of a full CI run.

## 3. Archive

- [ ] 3.1 After the approving review record, archive the change and sync the `integration-test-runner` spec in one
  documents-only commit.
