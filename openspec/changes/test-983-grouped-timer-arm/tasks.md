# Tasks: test-983-grouped-timer-arm

One PR. Gates per code task: `task verify` on a clean tree. Lines are on `main` at `6d2bc077`.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `TestNoOwnDeadlineInTestsSensitivity` gains three cases, `grouped callee` (`case <-(time.After)(d):`),
  `grouped call` (`case <-(time.After(d)):`) and `grouped timer channel` (`case <-(timer.C):`), each with a
  `t.Fatal` body, each wanting `x/x_test.go:5` and the `// Own deadline:` note like its plain form. Check: the three
  fail on `main`'s `isTimerReceive`.
- [ ] 1.2 `isTimerReceive` (`internal/harness/contract/testtext_test.go:436-459`) applies `ast.Unparen` to the
  received expression and to the `time.After` callee. Check: the three cases pass; with the received-expression
  unwrap removed `grouped call` and `grouped timer channel` fail, and with the callee unwrap removed `grouped callee`
  fails; `TestNoOwnDeadlineInTests` passes on the real tree with `ownDeadlineRecord` unchanged; `task verify` passes.
- [ ] 1.3 The grouped spellings #983 does not name (`(time).After`, `(s.timer).C`) are listed in a comment on #983.
  Check: the comment's URL.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-983-grouped-timer-arm` in one documents-only commit. Check:
  `task spec:check`.
