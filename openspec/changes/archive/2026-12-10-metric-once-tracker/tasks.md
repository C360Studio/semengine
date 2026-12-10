# Tasks: metric-once-tracker

Gates per task: `task docs:check` and `task spec:check`; `task verify` on a clean tree before the ready handoff.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.

## 2. Change

- [x] 2.1 Record every pin site and its disposition on the tree in `inventory.md`, from the pin and `origin/main`
  greps it names. Check: `task docs:check`.
- [x] 2.2 Comment on #485 that the pin's `graph/clustering/metrics.go` registers through `metric.RegisterOrGet` and
  keeps the collectors it returns when tier 2 brings it back, as #68 asked. Check: the comment's link in the pull
  request: [#485 comment 7598001960](https://github.com/C360Studio/semengine/issues/485#issuecomment-7598001960).

## 3. Land

- [x] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
