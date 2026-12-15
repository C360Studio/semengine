# Proposal: ci-798-integration-parallel

Approved-by: Coby Leuschke (2026-12-15) sha256:74369a31e39b

Track: `quick`: changes one requirement of one capability (`integration-test-runner`) and adds none. Closes #798.
Milestone `harness-a`; code starts after #1009 (#1003) and #1010 (#1004) merge. Gate file changed: `Taskfile.yml`.

## Why

Issue #798 asks to split the `Integration` job across runners because it sets how long a pull request waits. That is
still true, less often. Since #977, 89 pull request runs had a green `Integration` job: 36 ran no integration test and took
about a minute, 40 took over 10 minutes and 23 over 14. `Checks` takes 4.

The job runs two packages at a time on a runner with four cores. The `2` came from SemStreams and was never measured
here (`docs/admission-ledger.yaml:219`). In the 26 full runs the load averaged about 1.5 over the last five minutes, so
the runner looks half idle. Running four at a time should save what a second runner saves.

Estimated seconds of tests, from the package times of `main` on 13 and 14 December. The average and the count replay
the 137 commits merged since 15 November with #1003's selection rule (`notes/measure.md`):

| Option | Every package | Average per merged change | Changes over 10 minutes | Extra runner time, full run |
| --- | --- | --- | --- | --- |
| Today: one runner, two at a time | 808 | 466 | 63 of 137 | none |
| **One runner, four at a time** | 505 | 312 | 0 | none |
| Two runners, two at a time | 489 | 312 | 0 | about 2 minutes |
| Three runners, two at a time | 383 | 261 | 0 | about 3 minutes |

Runner time costs no money here: the repository is public. What a split costs is machinery: a list of groups and a
guard that no package is missed, merged coverage profiles, changes to `Required`'s inputs, and extra jobs that start
for nothing on a change that runs no integration test.

## What changes

- `task test:integration` runs four packages at a time instead of two (`-p 4`), locally and in CI.
- `Integration` stays one job. The selection, coverage floors, `Required` and the time limits do not change.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Run four packages at once on one runner, and do not split the job.** Recommended: it is estimated to take about
  five minutes off a full run, the same as a second runner, for one changed number. This replaces the group conditions
  in #798's "Done when". Other options: split into three runners, about two minutes faster again on a full run; or
  leave CI as it is.
- **Keep the change only if CI shows it works.** Recommended: five full CI runs, all green, with a median test step
  at least 25% shorter than the latest five full runs of `main`. A failure these runs cause ends the trial and is not
  rerun past. If the trial misses either mark, the number stays at two and the split comes back to you with the
  measured times. Other option: change it on the estimate alone.
- **Use the same number on developers' machines.** Recommended: local runs get faster too, and the command stays the
  same in both places. The cost is up to four test databases at once for each running verify, so several agents
  verifying together load the host more. Other option: four in CI only, with two commands to keep in step.

## Impact

`Taskfile.yml`, its pin in `internal/harness/toolcheck/mergegate_test.go`, the `integration-test-runner` spec,
`docs/testing.md` and the ledger row in `docs/admission-ledger.yaml`. `ci.yml` is not edited.
