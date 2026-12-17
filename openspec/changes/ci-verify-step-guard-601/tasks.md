# Tasks: ci-verify-step-guard-601

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `TestCIWorkflowPinnedSensitivity` gains four planted workflows, written first: `if: false` and
  `continue-on-error: true` on the verify step of `checks` and of `integration`. Check: all four fail on the guard of
  `main`.
- [ ] 1.2 `ciWorkflowViolations` refuses any `if` and any `continue-on-error` on those two steps, naming the job, its
  run line and the field. Check: the four cases and the real `ci.yml` pass; removing either condition fails its two
  cases; `task verify`.
- [ ] 1.3 File an issue for `continue-on-error` on the whole `checks` or `integration` job. Check: its number is in the
  PR body, with no closing keyword.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive ci-verify-step-guard-601` in one documents-only commit. Check: `task spec:check`.
