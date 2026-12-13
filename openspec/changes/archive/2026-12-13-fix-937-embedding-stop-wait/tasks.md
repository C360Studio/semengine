# Tasks: fix-937-embedding-stop-wait

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:82c33317413c`:
  <https://github.com/C360Studio/semengine/pull/981#issuecomment-7678816799>

## 1. The fix

- [x] 1.1 In `TestStopWithEndedContextInitiatesTeardownAndRetries`, wait for the `feeds`, `repairs`, `worked` and
  `cached` goroutines to end with no deadline of the test's own, and say in its doc comment that `feeds` can take up
  to the follower's drain budget. Premises: `processor/graph-embedding/hop1_integration_test.go:632-660`;
  `processor/graph-embedding/component.go:367-374`; `graph/follower/follower.go:275-345`. Check: the test is shown
  able to fail (a `Stop` that does not end the run context hangs it); `-run TestStopWithEndedContext` under `-race
  -tags integration` passes 20 runs; `task verify`.

- Evidence for 1.1: the change is commit `44711f6a`. With `c.runCancel()` removed from `cleanup` by `go test
  -overlay`, the test hung at its wait (`hop1_integration_test.go:655`) until `panic: test timed out after 1m0s`; with
  the change it passed 20 of 20 runs. `task verify` on a clean tree at `e161de4b`: `verify: ok`. Details:
  <https://github.com/C360Studio/semengine/pull/981#issuecomment-7678757993>

- [x] 1.2 In the merge of `main` that brings in #980, lower `processor/graph-embedding` in `ownDeadlineRecord`
  (`internal/harness/contract/owndeadline_record_test.go`) from 2 to 1. #980 merged as `9525bf3d`. Check:
  `TestNoOwnDeadlineInTests` passes; `task verify`.

- Evidence for 1.2: on the merged tree before the edit, `TestNoOwnDeadlineInTests` failed, reporting one unmarked
  deadline call in `processor/graph-embedding` against a record of 2 and asking for the record to be lowered to 1;
  with the record at 1 it passes. The edit is in merge commit `308b9ccf`.

- [x] 1.3 A comment on #806 records #937's evidence: the CI failure's 5.07 s against 0.05 s on a pass. Check: the
  comment's URL. <https://github.com/C360Studio/semengine/issues/806#issuecomment-7678841961>

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `d9b48b05` by codex (gpt-6.3-astra, high): <https://github.com/C360Studio/semengine/pull/981#issuecomment-7682317476>
- [x] 2.2 Archive: `openspec archive fix-937-embedding-stop-wait` in one documents-only commit. Check:
  `task spec:check`.
