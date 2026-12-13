# Proposal: fix-937-embedding-stop-wait

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:82c33317413c

Track: `quick`. One test file changes; no spec Requirement is added and no capability under `openspec/specs/` changes.
Closes #937. Milestone `test-discipline`.

## Why

`TestStopWithEndedContextInitiatesTeardownAndRetries` (`processor/graph-embedding/hop1_integration_test.go:636-660`)
calls `Stop` with an expired context, then gives the `feeds`, `repairs`, `worked` and `cached` goroutines two seconds,
a deadline of its own, to end. It failed once in CI: `feeds` was still running two seconds after `Stop`.

What the evidence says. The test passes in 0.05 to 0.22 s (20 of 20 runs here, `-race -tags integration`). The CI
failure took 5.07 s. The test's own wait ends at 2 s, and its cleanup's `Stop` then waits for `feeds`, so `feeds` ended
about 5 s after `Stop`: `kvwatch.DrainBudget`. `feeds` runs the follower, which opens its `ENTITY_STATES` watch with
`WatchAll` under the run context (`graph/follower/follower.go:294`), not through `kvwatch.Open`. When `Stop` ends that
context while the watch opens, nats.go can leave the watch's update channel open for good, and the follower's stop
waits out the 5 s budget before returning (`internal/kvwatch/kvwatch.go:22-38`). That is the window #806 tracks, and
the follower is one of its listed sites; #806 sits in milestone `v0.1.0-beta.6` by the owner's decision of 2026-12-10.
One CI failure cannot prove this path, but the 5.07 s fits it and fits no 2 s timing alone.

So the goroutine was not hung: it ended within the follower's own bound, after the test had stopped waiting. The test's
two seconds is the deadline the repository's rule forbids (`docs/testing.md`; `go test -timeout` is the one deadline).

## What changes

- In the test, wait for each of the four goroutines to end, with no deadline of the test's own. A `Stop` that did not
  end the run context leaves them running for good, and that still fails: the package's `go test -timeout`, whose
  goroutine dump shows where each one is parked. The follower's 5 s drain applies only after the run context has
  ended, so it cannot hide that failure.
- Say in the test's doc comment that `feeds` can take up to the follower's drain budget to end.
- Once #980 is on `main`, lower `processor/graph-embedding` in `ownDeadlineRecord` from 2 to 1 in the merge that
  brings it in, since this removes one of that package's two recorded calls.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Fix the test here; leave the follower's watch to #806.** Recommended: the test is the defect #937 names, and the
  follower's watch is a known, filed defect the owner placed in `v0.1.0-beta.6`. Other option: also open the follower's
  watch through `kvwatch.Open` in this pull request, which brings one site of #806 into `test-discipline` and needs a
  test that stops the follower while its watch opens.
- **No new issue.** The follower's 5 s stop on this path is #806; this pull request adds a comment there linking #937's
  evidence (5.07 s against 0.05 s). Other option: file it as its own issue.

## Impact

`processor/graph-embedding/hop1_integration_test.go`, and, once #980 is on `main`,
`internal/harness/contract/owndeadline_record_test.go`. No production code, exported symbol, spec, harness or CI change.
