# Tasks: retry-read-tracker

Gates per task: `task docs:check` and `task spec:check`; `task verify` on a clean tree before the ready handoff.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.

## 2. Change

- [x] 2.1 Record every site #141 lists and its disposition on the tree in `inventory.md`, from the greps it names.
  Check: `task docs:check`.
- [x] 2.2 Add an amendment under ADR-110's Status recording the spatial and temporal sites gone, the clustering site
  under #485, and #141 closed. Check: `task docs:check`.
- [x] 2.3 Comment on #485 that ADR-110 Decision 7 binds the pin's `graph/clustering/summary_store.go:179` loop to
  `natsclient.KVStore.UpdateWithRetryRead` when tier 2 brings it back, as #141 tracked. Check: the comment's link in
  the pull request: [#485 comment 7598085437](https://github.com/C360Studio/semengine/issues/485#issuecomment-7598085437).

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
