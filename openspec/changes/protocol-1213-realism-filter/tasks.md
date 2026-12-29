# Tasks: protocol-1213-realism-filter

Gates per task: `task docs:check`, `task ateam:doctor` and `task spec:check`; the change is documents and agent
instruction files only.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 Write the filter into "File" and bring "What gates a release" up to date in `.agents/protocol.md`. Check:
  `task docs:check`.
- [ ] 2.2 Bring the reviewer contract's sentence on unfiled defects into line. Check: `task docs:check`.
- [ ] 2.3 Change the #212 row in `AGENTS.md` and `.agents/rules-index.md`. Check: `task ateam:doctor` (size limit,
  row parity).
- [ ] 2.4 Correct the two lines that name `backlog` in `docs/repository-map.md` and the `semengine-status` skill.
  Check: `task docs:check`.

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
