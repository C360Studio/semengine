# Tasks: natsfixture-open-tracker

Gates per task: `task docs:check` and `task spec:check`; `task verify` on a clean tree before the ready handoff.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.

## 2. Change

- [x] 2.1 Record every listed package, its pin count and where the tree opens its client in `inventory.md`, from
  the pin and `origin/main` greps it names. Check: `task docs:check`.
- [x] 2.2 Comment on PR #940 that the pin's `internal/maxdelivery/observer_integration_test.go:60` test client is
  that port's to open through `natsfixture.Open` on the package's shared server, as #195 asked. Check: the
  comment's link in the pull request:
  [#940 comment 7599786289](https://github.com/C360Studio/semengine/pull/940#issuecomment-7599786289).

## 3. Land

- [x] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
