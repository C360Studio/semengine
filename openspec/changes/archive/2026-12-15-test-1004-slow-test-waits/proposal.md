# Proposal: test-1004-slow-test-waits

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:cd469a3e0bf3

Track: `quick`: three packages' integration tests only; no Requirement added or changed, no production code.
Closes #1004. Milestone `harness-a`.

## Why

In the issue's run, 19 integration tests held 273 s in `processor/graph-query`, `processor/rule` and `internal/smoke`.
Nearly all of it is production's fixed intervals, none configurable: 5 s between readiness writes to `GRAPH_STATUS`, 5
s before graph-query reopens `COMMUNITY_INDEX`, 5 s before a waiting rule delivery comes again, and about 20 s until
nats.go reports a deleted bucket's watch lost. Some tests pay an interval two or three times, or pay one they do not
prove.

## What changes

One rule: a test pays an interval once, and only where it proves something about it. The 19 tests fall into three
cases; `tasks.md` names each test and its finding.

- **The wait proves nothing (4 tests).** Wait on the component's own state, or set the state up before `Start`.
  Example: `TestDebounceFoldsUpdates` waits for the published readiness record only to know the replay is over; the
  follower's `QueryReady` says so at once.
- **The same wait is paid several times (3 tests).** Pay it once and assert the same things after it. Example:
  `TestDeadlineCatchUp` waits out one redelivery per entity, one after the other; both entities can wait together.
- **The time is what the test proves (12 tests).** Left as they are. Example: `TestReadinessPerPack` reads the
  published readiness record, so it waits for the next write.

Expected saving, from the run below: about 35 s in graph-query, 45 s in rule and 8 s in smoke, of 791 s.

Measured before, on `1ac93950` (12 cores, load 9.6 at start, 6.8 at end, another session's tests running):
`go test -race -tags=integration -count=1 -p 3 -timeout 20m -json` on the three packages passed, with graph-query
289 s, rule 271 s, smoke 230 s. The same command is run after.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Production intervals stay fixed.** Recommended: no new setting and no test-only hook. Other option: make the 5 s
  reopen and redelivery delays configurable, which adds product surface for tests' sake.
- **Three unlisted tests in `processor/rule` change too.** Recommended: `TestEntityMatchHistorySurvivesRestart`,
  `TestReplayedTombstoneListsNothing` and `TestPutDeleteRecreateOrder` wait for the replay exactly as
  `TestDebounceFoldsUpdates` does, and the same one-line change saves about 20 s. Other option: the 19 only.
- **`TestBusyLaneKeepsWaitingDelivery` keeps its 2 s acknowledgement wait.** Recommended: leave its 8 s. A 1 s wait
  saves 4 s but halves the time a loaded machine has to send a progress signal before the server redelivers. Other
  option: shorten it.
- **The last smoke check waits on the index that answers.** Recommended: in `TestSmoke_OneConfigAnswers`, the spatial
  and temporal questions are asked again until that index reports the revision asked for, as the word search is
  already. The stack's other readiness records are no longer read after those last writes; the test has read them twice
  by then, which is what the spec's scenario states. Other option: keep the two reads, about 8 s.
- **Other slow tests are not in this change.** Recommended: the full run found three long tests the issue could not
  see: `TestSearchScorecard` 121 s, `TestSmoke_WarmRestartOverALargeStore` 107 s and
  `TestLosingTheProviderKeepsWordSearch` 35 s. They go on #1004 as a comment for the coordinator to place.

## Impact

Integration test files in the three packages. No production code, spec or doc. No file is shared with the open pull
requests #1006, #1007, #1008 or #1009 as they stand; #1007 is held and may later edit graph-query's tests.
