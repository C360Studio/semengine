# Proposal: fix-799-integration-cap

Track: `quick` (one capability, `merge-gate`; one requirement modified, none added). Closes #799.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- The `Integration` job's limit goes from 20 to 40 minutes (recommended). 40 is twice the slowest green run in the
  last 68, so a runner as slow as the slowest one seen still has 20 minutes in hand. The other option, 35 minutes, is
  about twice the median and leaves 15 minutes over the slowest. The `Checks` job keeps 15 minutes.
- The cost: a job that hangs now runs up to 40 minutes before GitHub cancels it, not 20. A hung test is still ended
  sooner by `go test -timeout`, which `task test:integration` sets.

## Why

The `Integration` job is cut off at 20 minutes (`.github/workflows/ci.yml:73`). The 68 green runs of the job from
2026-11-26 to 2026-11-29 took 14.9 to 19.9 minutes: median 16.4, 90th percentile 18.7. On PR #794 run 46279776439,
`task verify -- integration` printed `verify: ok` and GitHub then cancelled the job at the limit, so `Required` failed
with nothing broken. The same tree passed on other heads. The 20 minutes was a starting budget set when CI was split
into two jobs, before the integration job was measured on its own; the integration tests added since have used up its
margin. The owner ruled on #799 (comment 7258622853) to label it `class:flake` and fix it first by raising the limit;
shortening the fixed waits in the integration run (#797) stays the follow-up.

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:8bb4c3b26b40

## What changes

- `.github/workflows/ci.yml`: the `integration` job's `timeout-minutes` becomes 40, with a comment giving the reason.
- `TestCIWorkflowPinned` (`internal/harness/toolcheck/mergegate_test.go`) holds 40 for the job.
- The `merge-gate` spec's "Each CI job has a time limit" states 40 minutes and the measured times.

## Impact

`.github/workflows/ci.yml`, `internal/harness/toolcheck/mergegate_test.go`, `openspec/specs/merge-gate/spec.md`.
Nothing else names the limit (`git grep -n -iE '20.minute|timeout-minutes'` outside archived changes).
