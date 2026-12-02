# Tasks: skill-714-loop-supervision

Gates per task: `task docs:check` and `task ateam:doctor`; `task verify` on a clean tree before the push for review,
since role contracts change.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 Write `.agents/skills/loop-supervision/SKILL.md` and its Claude adapter, and list it in `.agents/README.md`.
  Each worked example cites a file on `main`; nothing planned is described as present. Check: `TestAgentSetupParity`
  (`task test:unit`) and `task ateam:doctor`.
- [ ] 2.2 Carry `orchestration-check` as the proposal's decisions say, with its Claude adapter and README entry.
  Check: as 2.1.
- [ ] 2.3 The reviewer contract's "Rules and orchestration" section with the six-question line, its "rules carry
  references" clause, and the developer contract's "Orchestration" section. Check: `task docs:check`.

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
