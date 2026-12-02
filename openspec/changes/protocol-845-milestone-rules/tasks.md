# Tasks: protocol-845-milestone-rules

Gates per task: `task docs:check`, `task ateam:doctor` and `task spec:check`; the change is documents only.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 Rewrite "What gates a release" in `.agents/protocol.md` with the four rules. Check: `task docs:check`.
- [ ] 2.2 Add the row to `AGENTS.md` and `.agents/rules-index.md` and shorten the "Milestones" line. Check:
  `task ateam:doctor` (size limit, row parity).
- [ ] 2.3 Bring "Releases and milestones" in `docs/repository-map.md` up to date. Check: `task docs:check`.

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
