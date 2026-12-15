# Tasks: docs-only-checks-1002

One PR. Every file it changes outside `openspec/` is an agent instruction file, so the gate is `task verify` on a clean
tree.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:c6f66954ab26` after one No ruling:
  <https://github.com/C360Studio/semengine/pull/1008#issuecomment-7740669527>

## 2. Change

- [x] 2.1 The developer contract states the exception beside "A step is done", names the preflight skill, and says
  what the handoff names, asking for a `task verify` pass only when the branch changes code. Check: read against
  `.agents/skills/preflight/SKILL.md` § 2.
  Evidence: § 2 lists the documents-only checks and adds `task spec:check` for `openspec/`; the contract names no check
  itself.
- [x] 2.2 The reviewer contract, the protocol, the rules-index row and the `AGENTS.md` row carry the same exception, and
  the protocol says how to read `review-pr` § 4 on a documents-only re-review.
  Check: `git grep -n 'task verify' -- AGENTS.md .agents .claude .codex .gemini` shows no text that asks for a full
  `task verify` on a documents-only commit, `review-pr` § 4 aside, which the protocol rule covers and which stays
  unedited. Two cases read through the final text need no full run: a re-review after a prose fix on a code pull
  request, and a documents-only pull request with no earlier local `task verify` pass. `AGENTS.md` is
  under 24,000 bytes; `task ateam:doctor`; `task verify`.
  Evidence: the grep leaves only `review-pr` § 4. Re-review after a prose fix: the protocol's "For a documents-only
  re-review" sentence. Documents-only pull request with no earlier pass: the developer contract's last § Handoff
  sentence and the same protocol sentence. `AGENTS.md` is 23,998 bytes, as before. `task verify` ran at the commit the
  pull request's `Review request` names, and its result is there.
- [x] 2.3 Review round 1 (<https://github.com/C360Studio/semengine/pull/1008#issuecomment-7741328702>): the reviewer
  exception covers only a documents-only pull request, or a re-review whose entire range since the last reviewed commit
  changes only documents; the rules-index `PASS` clause says "local run", as `AGENTS.md` does. The developer's
  per-commit rule stays. Check: both #987 ranges still need `task verify`; a README-only pull request with no baseline
  and a prose-only follow-up to a code review need only preflight; `task verify`.
  Evidence: `git diff --name-only ebdb7c54...ad1f0bd8` and `git diff --name-only ad1f0bd8..9b464523` (pull request #987)
  both list `natsclient/*.go` files, so neither case applies and both need the full run, though each range's last commit
  changes only `tasks.md`. The README-only pull request is the first case, the prose-only follow-up the second.
  `task verify` ran at the commit the pull request's round 1 comment names.

## 3. Land

- [x] 3.1 After the approving review record, archive the change in one documents-only commit. Check: the checks
  preflight selects for it (`task fmt:check`, `task docs:check`, `git diff --check`, `task spec:check`).
  Approved by codex (gpt-6.3-astra, high) at `63eeb9ca`:
  <https://github.com/C360Studio/semengine/pull/1008#issuecomment-7742003115>.
