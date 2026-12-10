# Tasks: lifecycleguard-tracker

Gates per task: `task docs:check` and `task spec:check`; `task verify` on a clean tree before the ready handoff.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [x] 2.1 Record every owner #196 lists, and every other production lifecycle owner the sweep finds, with its
  disposition on the tree in `inventory.md`, from the greps it names. Check: `task docs:check`.

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
