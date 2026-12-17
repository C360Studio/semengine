# Tasks: ci-verify-step-guard-601

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:ee868ec3b503`:
  <https://github.com/C360Studio/semengine/pull/1052#issuecomment-7806712276>

## 1. The change

- [x] 1.1 `TestCIWorkflowPinnedSensitivity` gains five planted workflows, written first: `if: false` and
  `continue-on-error: true` on the verify step of `checks` and of `integration`, and `if: failure()` on the
  `integration` one, whose case wants the condition named. Check: all five fail on the guard of `main`.
  Evidence: on the guard of `2cd932e6` all five failed; the first four got no violation, the fifth one that does not
  name the condition.
- [x] 1.2 `ciWorkflowViolations` refuses any `if` and any `continue-on-error` on those two steps, naming the job, its
  run line and the field. `if: failure()` on the integration step is named too, and failure-only steps
  after it stay allowed. Check: the five cases, the existing "failure-only steps after the verify line" fixture and the
  real `ci.yml` pass; removing either condition fails its own cases; `task verify`.
  Evidence: all pass. With the `if` check off, its three cases fail; with the `continue-on-error` check off, its two
  fail; when the search for the verify step skips an `if: failure()` verify step again, the fifth case fails.
  `task verify` passed on a clean tree at `93c7bc44`.
- [x] 1.3 File an issue for `continue-on-error` on the whole `checks` or `integration` job. Check: its number is in the
  PR body, with no closing keyword.
  Filed as #1055.
- [x] 1.4 If #1051 lands first, merge `origin/main` before asking for review and keep both edits to
  `mergegate_test.go`. Check: `task verify` on the combined head; not needed
  when this change lands first.
  Not needed: the coordinator placed this change before #1051, which had not merged at the archive.
- [x] 1.5 Review round 1: an explicit null (`if: null`, `continue-on-error: null`) is refused too, on both verify steps
  and on the step of the `required` job, which reads the same two fields. Check: six planted workflows, failing before
  the fix.
  Evidence: before the fix all six got no violation; now all pass. Letting a null through again in either check fails
  only its own null cases.
- [x] 1.6 Review round 2: a YAML alias (`if: *failed`) is read from its target, not by its anchor's name, in the five
  places that read the two fields: the search for failure-only steps and the four messages. Check: two failure-only
  steps that share a condition stay allowed; four planted workflows want the aliased value in the message.
  Evidence: all five failed before the fix and pass now. Undoing the fix in one place fails only that place's fixture.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  Done: codex (gpt-6.3-astra, medium) APPROVE at `1d38afda`,
  <https://github.com/C360Studio/semengine/pull/1052#issuecomment-7809119971>.
- [x] 2.2 Archive: `openspec archive ci-verify-step-guard-601` in one documents-only commit. Check: `task spec:check`.
