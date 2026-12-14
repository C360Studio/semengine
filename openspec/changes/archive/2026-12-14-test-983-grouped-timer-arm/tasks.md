# Tasks: test-983-grouped-timer-arm

One PR. Gates per code task: `task verify` on a clean tree. Lines are on `main` at `6d2bc077`.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:bf24127fecc5` after one No ruling:
  <https://github.com/C360Studio/semengine/pull/1005#issuecomment-7710917101>

## 1. The change

- [x] 1.1 `TestNoOwnDeadlineInTestsSensitivity` gains three cases, `grouped callee` (`case <-(time.After)(d):`),
  `grouped call` (`case <-(time.After(d)):`) and `grouped timer channel` (`case <-(timer.C):`), each with a
  `t.Fatal` body, each wanting `x/x_test.go:5` and the `// Own deadline:` note like its plain form. Check: the three
  fail on `main`'s `isTimerReceive`.
  Evidence: on `6d2bc077` with only the cases added, `go test ./internal/harness/contract -run
  TestNoOwnDeadlineInTestsSensitivity -count=1` failed `grouped_callee`, `grouped_call` and `grouped_timer_channel`.
- [x] 1.2 `isTimerReceive` (`internal/harness/contract/testtext_test.go:436-459`) applies `ast.Unparen` to the
  received expression and to the `time.After` callee. Check: the three cases pass; with the received-expression
  unwrap removed `grouped call` and `grouped timer channel` fail, and with the callee unwrap removed `grouped callee`
  fails; `TestNoOwnDeadlineInTests` passes on the real tree with `ownDeadlineRecord` unchanged; `task verify` passes.
  Evidence at `7d94ef61`: the sensitivity test passes; with `ast.Unparen(u.X)` back to `u.X` it fails `grouped_call`
  and `grouped_timer_channel`; with `ast.Unparen(x.Fun)` back to `x.Fun` it fails `grouped_callee`;
  `TestNoOwnDeadlineInTests` passes with `owndeadline_record_test.go` unchanged.
- [x] 1.3 Keep the three cases in #983. In `isDottedName`, switch on `ast.Unparen(e).(type)` so the existing
  recursion ignores grouping in a dotted timer name. Add a failing-arm sensitivity case for `case <-(s.timer).C:`
  with the same file, line and note as `s.timer.C`. Show that removing this unwrap breaks that case. Leave the
  imported package name check unchanged. Check: the case fails before the unwrap and with it removed, and passes with
  it; `task verify` passes.
  Evidence: `grouped_selector_timer_channel` failed before the `isDottedName` unwrap and failed again with
  `ast.Unparen(e)` back to `e`; with the unwrap it passes. Removing either 1.2 unwrap still fails the same cases as
  before. The `time` package check is unchanged: `(time).After(d)` does not compile. A `case <-((timer)).C:` case
  (`doubly_grouped_timer_name`, from review round 1) passes with the unwrap and fails with it removed.
- [x] 1.4 `isTimerReceive` applies `ast.Unparen` to the receive before asserting the unary `<-` (decision "Grouped
  receives"). The failing table gains `grouped timer channel receive` (`case (<-timer.C):`) and `grouped time.After
  receive` (`case (<-time.After(d)):`), each wanting `x/x_test.go:5` and the note; the clean fixture gains both with
  `// Own deadline: <reason>` above. Check: with a reason, no violation; without, one; removing the unwrap fails both
  table cases; `task verify` passes.
  Evidence: both table cases failed before the unwrap and fail again with `ast.Unparen(recv)` back to `recv`; with it,
  the sensitivity test passes, the clean fixture (both spellings with a reason) included. Removing each of the other
  three unwraps still fails only its own cases.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  Done: codex (gpt-6.3-astra, high) APPROVE at ad328b76,
  <https://github.com/C360Studio/semengine/pull/1005#issuecomment-7713198807>.
- [x] 2.2 Archive: `openspec archive test-983-grouped-timer-arm` in one documents-only commit. Check:
  `task spec:check`.
