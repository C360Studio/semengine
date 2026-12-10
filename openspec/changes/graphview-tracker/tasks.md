# Tasks: graphview-tracker

Gates per task: `task docs:check` and `task spec:check`; `task verify` on a clean tree before the ready handoff.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.

## 2. Change

- [x] 2.1 Record every site #477 and its comments name, and the other KV watches in the tree, with their
  dispositions in `inventory.md`, from the greps it names. Check: `task docs:check`.
- [x] 2.2 Replace ADR-081's sentence "Adoption sites in this repository are tracked in issue #477" with where each
  site ended, naming ADR-115 for the message logger. Check: `task docs:check`.
- [x] 2.3 Comment on #485 that its design decides whether the pin's `graph/clustering/enhancement_worker.go:239`
  attaches to a `pkg/graphview` view or keeps its own watch, as #477 tracked. Check: the comment's link in the pull
  request ([comment](https://github.com/C360Studio/semengine/issues/485#issuecomment-7599788513)).

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
