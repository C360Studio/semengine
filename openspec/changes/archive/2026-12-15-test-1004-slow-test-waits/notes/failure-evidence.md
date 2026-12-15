# Each changed test shown able to fail

Each row is one wrong change to production code, given to the build with `go test -overlay` and never written to the
tree, and what the changed test did. Run as `go test -tags=integration -count=1 -timeout 3m -run <test> <package>`
on the test code of `3c1ac46a`. "Fails" is a failed assertion at the named check. "Hangs" is a wait for an event that
never comes, ended by `go test -timeout`; the goroutine dump shows the test inside that wait.

| Test | Wrong change | Result |
| --- | --- | --- |
| `TestLocalSearchRecordStates`, `TestComposedVerbsCountAsForwardsDo` | a missing community view counts an error | both fail: `ErrorCount = 1, want 0` |
| the same two | a missing view reads `none` | both fail: `record_state "none"`, want `not_ready` |
| `TestLocalSearchAfterWatchLoss` | a failure after an opened view warns only when its text changes | fails in round 1: the loss is logged at Debug |
| `TestCommunityViewLogsEachNewFailureOnce` | a repeated failure is logged at Warn | fails on the second record |
| `TestDeadlineCatchUp` | a waiting firing is counted, but runs `on_deadline` | fails for both entities: a waiting firing runs nothing |
| `TestDeadlineCatchUp` | no firing waits for the entity path | hangs waiting for two waiting firings |
| `TestDeadlineReenabled` | a fired deadline stays pending in the record | fails: the record still holds it |
| `TestDeadlineReenabled` | the sweep skips an overdue deadline | hangs waiting for the re-armed firing |
| `TestDebounceFoldsUpdates` | a live write is not folded | fails in "three quick writes" |
| `TestDebounceFoldsUpdates` | a replayed write is folded | hangs in "a replayed write is not folded" |
| `TestEntityMatchHistorySurvivesRestart` | the saved match is ignored | fails: the replayed revision runs again |
| `TestReplayedTombstoneListsNothing` | every delete lists the records | fails on the listing count |
| `TestPutDeleteRecreateOrder` | a replayed put owes no recovery | fails in both replay subtests |
| `TestSmoke_OneConfigAnswers` | graph-index-spatial answers no hit | fails on the spatial answer |
| `TestSmoke_OneConfigAnswers` | graph-index-temporal answers no hit | fails on the temporal answers |

Two first attempts survived and were replaced, since each changed nothing these tests can see. Dropping only the
"record no longer matches" check left `TestDeadlineCatchUp` passing: an exit also clears the pending deadline, so the
firing is still stale. Dropping only the "revision already handled" check left `TestEntityMatchHistorySurvivesRestart`
passing: the saved match still stops a second entry.

`TestLocalSearchAfterWatchLoss` proves more than the assertion it took over. The moved check followed a failure with
a different text, so it passed even when the "view opened in between" condition was missing.

## After the first review: an empty answer with no data

The review found that the two empty-result questions in `TestSmoke_OneConfigAnswers` passed when the reply held no
`data` field, which the test refused before this change. `askIndexed` now requires the data, and a reply read at the
requested revision or above. Each wrong change below is applied alone, in that index's `answer`, only when the answer
is empty, and run with `go test -race -overlay`:

| Wrong change | graph-index-spatial | graph-index-temporal |
| --- | --- | --- |
| the reply omits `data` | fails: `the reply holds no data` | fails: `the reply holds no data` |
| the reply's `data` is `null` | fails: `the reply holds no data` | fails: `the reply holds no data` |
| the reply's `indexed_revision` is 1 | fails: `want 15 or above` | fails: `want 17 or above` |

With no wrong change the test passes (12.5 s).
