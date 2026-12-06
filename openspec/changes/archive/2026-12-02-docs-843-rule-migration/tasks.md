# Tasks: docs-843-rule-migration

Gates per task: `task docs:check`.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.

## 2. Change

- [x] 2.1 Write `processor/rule/MIGRATION.md`: the rows the approved proposal lists, each with its replacement and a
  file and line on `main`, the silent breaks first. Check: `task docs:check`.
- [x] 2.2 Link the page from `processor/rule/README.md`. Check: `task docs:check`.

## 3. Land

- [x] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
