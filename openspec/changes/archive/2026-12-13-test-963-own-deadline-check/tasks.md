# Tasks: test-963-own-deadline-check

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  First judged No by codex (gpt-6.3-astra, high) at `sha256:d5fb4e4f760c`
  (<https://github.com/C360Studio/semengine/pull/980#issuecomment-7677994072>): the hour exception was too loose.
  Judged by codex (gpt-6.3-astra, high) at `sha256:72e1dbb80078`:
  <https://github.com/C360Studio/semengine/pull/980#issuecomment-7678373626>

## 1. The check

- [x] 1.1 `TestNoOwnDeadlineInTests` finds, in every `*_test.go` file, a context deadline call and a polling call as
  the `harness-boundaries` delta defines them, admits one with `// Own deadline: <reason>` on the line above, and
  compares each package's unmarked calls with `internal/harness/contract/owndeadline_record_test.go`, failing on a
  rise (naming every call) and on a fall the record does not follow (naming the count to record). Premises:
  `internal/harness/contract/testtext_test.go` (`ownDeadlineViolations`). Check: the test passes on the tree;
  `TestNoOwnDeadlineCallsSensitivity` fails one case per spelling and passes the cleanup roots, the two direct hour
  forms (`time.Hour`, `time.Now().Add(time.Hour)`) and a marked call; it fails
  `context.WithTimeout(t.Context(), min(2*time.Second, time.Hour))` and
  `context.WithTimeoutCause(t.Context(), 2*time.Second, fmt.Errorf("expected %v", time.Hour))`.
- [x] 1.2 Shown able to fail on the real tree: a new `context.WithTimeout(t.Context(), ...)` in a package with no
  record fails naming it; marking one recorded call without lowering the record fails naming the count; dropping
  `Eventually` from the checker fails the sensitivity cases. Check: the output quoted in `notes/1.2.md`.
- [x] 1.3 `docs/testing.md` ("Concurrency and cleanup"), the `AGENTS.md` row and the `.agents/rules-index.md` row say
  what the check sees and still cannot see. Check: `task ateam:doctor`; `task docs:check`.

- Evidence for 1.1-1.3: the check is commits `525ae4b0` and `98c07f8f` (hour fallback narrowed to its two direct
  forms). On `98c07f8f`, `TestNoOwnDeadlineInTests` passes on the tree (369 calls in 30 packages, matching
  `owndeadline_record_test.go`) and `TestNoOwnDeadlineCallsSensitivity` passes, each refusal case asserting the
  violation; `task ateam:doctor` and `task docs:check` pass (`AGENTS.md` 23,998 bytes). Failure output on the real
  tree and under mutants: `notes/1.2.md`. `task verify` on a clean tree at `98c07f8f` (12 cores, load 3.00 at start,
  5.25 at end): `verify: ok`.
  Merging `main` after #978 brought one more `context.WithTimeout(t.Context(), failureBound)` into
  `internal/harness/prochost/prochost_test.go`; the check refused it (`internal/harness/prochost: 11 deadline call(s)
  ..., the record allows 10`), and the record takes it as an existing call (`prochost` 11, 370 calls in all).
  Review round 1 (<https://github.com/C360Studio/semengine/pull/980#issuecomment-7681097613>): grouping parentheses
  around a callee, a parent or the hour form's `Add`/`Now` no longer change the decision; reason lookups and reports
  use the physical line, so a `//line` directive neither borrows a reason nor panics (timer arms too); `Eventuallyf`
  and `EventuallyWithTf` have refusal cases. Each piece is shown needed, and why examples cover the inputs:
  `notes/1.1.md`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. Round 1
  REQUEST CHANGES at `73fbd7f2` (<https://github.com/C360Studio/semengine/pull/980#issuecomment-7681097613>); APPROVE
  at `62093c80` by codex (gpt-6.3-astra, high): <https://github.com/C360Studio/semengine/pull/980#issuecomment-7681468441>
- [x] 2.2 Archive: `openspec archive test-963-own-deadline-check` in one documents-only commit. Check:
  `task spec:check`.
