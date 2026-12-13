# Tasks: test-963-own-deadline-check

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The check

- [ ] 1.1 `TestNoOwnDeadlineInTests` finds, in every `*_test.go` file, a context deadline call and a polling call as
  the `harness-boundaries` delta defines them, admits one with `// Own deadline: <reason>` on the line above, and
  compares each package's unmarked calls with `internal/harness/contract/owndeadline_record_test.go`, failing on a
  rise (naming every call) and on a fall the record does not follow (naming the count to record). Premises:
  `internal/harness/contract/testtext_test.go` (`ownDeadlineViolations`). Check: the test passes on the tree;
  `TestNoOwnDeadlineCallsSensitivity` fails one case per spelling and passes the cleanup roots, the two direct hour
  forms (`time.Hour`, `time.Now().Add(time.Hour)`) and a marked call; it fails
  `context.WithTimeout(t.Context(), min(2*time.Second, time.Hour))` and
  `context.WithTimeoutCause(t.Context(), 2*time.Second, fmt.Errorf("expected %v", time.Hour))`.
- [ ] 1.2 Shown able to fail on the real tree: a new `context.WithTimeout(t.Context(), ...)` in a package with no
  record fails naming it; marking one recorded call without lowering the record fails naming the count; dropping
  `Eventually` from the checker fails the sensitivity cases. Check: the output quoted in `notes/1.2.md`.
- [ ] 1.3 `docs/testing.md` ("Concurrency and cleanup"), the `AGENTS.md` row and the `.agents/rules-index.md` row say
  what the check sees and still cannot see. Check: `task ateam:doctor`; `task docs:check`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-963-own-deadline-check` in one documents-only commit. Check:
  `task spec:check`.
