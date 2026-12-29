# Tasks: decide-108-no-resume-point

One documents-only pull request. Gate: `task docs:check` and `task spec:check`.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The README

- [ ] 1.1 `processor/graph-index/README.md`, "Replay on every start", says what the proposal lists. Check: each number read
  against the measurement on #108, and `git grep -n "open decision" processor/graph-index` finds nothing.
- [ ] 1.2 `task docs:check` and `task spec:check` pass.

## 2. Review and archive

- [ ] 2.1 A review record approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive decide-108-no-resume-point` in one documents-only commit. Check: `task spec:check`.
