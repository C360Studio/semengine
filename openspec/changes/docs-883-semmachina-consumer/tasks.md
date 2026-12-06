# Tasks: docs-883-semmachina-consumer

Gates per task: `task docs:check`, `task ateam:doctor` and `task spec:check`; the change is documents only.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 Add semmachina to the consumer list in `AGENTS.md` and shorten the `task --list` sentence. Check:
  `task ateam:doctor` (size limit, row parity).
- [ ] 2.2 Give semmachina its row in `docs/inventory-scope.md`, add the sentence to "Starter set", and take it out
  of the "post-MVP or not returning" row. Check: `task docs:check`.

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
