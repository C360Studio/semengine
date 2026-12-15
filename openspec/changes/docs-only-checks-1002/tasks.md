# Tasks: docs-only-checks-1002

One PR. Every file it changes outside `openspec/` is an agent instruction file, so the gate is `task verify` on a clean
tree.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 The developer contract states the exception beside "A step is done", names the preflight skill, and says
  what the handoff names. Check: read against `.agents/skills/preflight/SKILL.md` § 2.
- [ ] 2.2 The reviewer contract, the protocol, the rules-index row and the `AGENTS.md` row carry the same exception.
  Check: `git grep -n 'task verify' -- AGENTS.md .agents .claude .codex .gemini` shows no text that asks for a full
  `task verify` on a documents-only commit; `AGENTS.md` is under 24,000 bytes; `task ateam:doctor`; `task verify`.

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check: the checks
  preflight selects for it (`task fmt:check`, `task docs:check`, `git diff --check`, `task spec:check`).
