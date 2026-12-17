# Tasks: sweeper-late-start-1033

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`. Judged by codex
  (gpt-6.3-astra, high) at `sha256:e987ecdd971b`:
  <https://github.com/C360Studio/semengine/pull/1056#issuecomment-7806855175>

## 1. The change

- [ ] 1.1 In `processor/rule/deadline_sweep_test.go`, the case "a sweep started after input stopped" builds its pack
  with `sweepRule("linger")` and takes new fakes after the first `joinSweeper`. Check: `task mutate:check` with
  `Run` sweeping before it checks for a stop reports `verdict: detection` at the listing assertion, with the report on
  the pull request; `task verify` passes.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive sweeper-late-start-1033` in one documents-only commit. Check: `task spec:check`.
