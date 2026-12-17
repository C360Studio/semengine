# Proposal: ci-verify-step-guard-601

Approved-by:

Track: `quick`: changes one existing requirement of one capability (`merge-gate`) and adds none.
Closes #601.

## Why

`.github/workflows/ci.yml` runs the repository's checks in two steps: `task verify -- checks` and
`task verify -- integration`. A test (`TestCIWorkflowPinned` in
`internal/harness/toolcheck/mergegate_test.go`) fails when either step is missing or changed. It compares only the
step's `run` line. An edit that adds `if: false` (the step never runs) or `continue-on-error: true` (its failure is
ignored) keeps that line, so the test passes while the job reports success without having checked anything.

On `main` at `2cd932e6`, planting each field on each step gave no violation in all four cases. The workflow sets
neither field today, so no run is being passed falsely.

## What changes

- The test fails when the verify step of `checks` or `integration` has any `if` or any `continue-on-error`, naming the
  job, the step's run line and the field. The step of the `required` job is already held to the same rule.
- Four planted workflows, one for each field on each step, show that the test can fail.
- The `merge-gate` spec states the rule under "CI runs verify as two parallel jobs".

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Any value of either field is refused, `if: always()` and `continue-on-error: false` included.** Recommended: the
  steps need neither field, the `required` job's step has the same rule, and the test does not have to evaluate GitHub
  expressions. Other option: refuse only values known to be harmful, which misses the ones nobody listed.
- **`continue-on-error` on the whole `checks` or `integration` job stays outside this change.** Recommended: #601 names
  the two steps, and what GitHub then reports to `Required` has not been checked; task 1.3 files it as its own issue.
  Other option: refuse it here too, one more condition and two more planted workflows. A job-level `if` that skips the
  job needs nothing: `Required` already fails on a skipped job.

## Impact

`internal/harness/toolcheck/mergegate_test.go` and the `merge-gate` spec. No workflow, script, `Taskfile.yml`,
production code or agent instruction file changes.

Open pull requests: #1051 (#803) will change `Taskfile.yml`, `ci.yml` and `merge-check.yml`, and #926 changes `ci.yml`.
Neither changes a file this one does; they can merge in any order.
