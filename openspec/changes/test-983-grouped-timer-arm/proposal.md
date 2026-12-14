# Proposal: test-983-grouped-timer-arm

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:bf24127fecc5

Track: `quick`: one check in `internal/harness/contract` and its sensitivity cases; no spec Requirement, capability,
production code or record change. Closes #983.

## Why

`TestNoOwnDeadlineInTests` refuses a `select` arm that receives from a timer and fails the test, unless
`// Own deadline: <reason>` is on the line above (`harness-boundaries` spec, "No own deadlines in tests").
`isTimerReceive` (`internal/harness/contract/testtext_test.go:436-459` on `main` at `6d2bc077`) matches the received
expression's shape without unwrapping grouping parentheses, so these arms, all kept by gofmt, pass unrefused:

- `case <-(time.After)(d):`
- `case <-(time.After(d)):`
- `case <-(timer.C):`

## What changes

`isTimerReceive` unwraps grouping parentheses (`ast.Unparen`) around the received expression and the `time.After`
callee; unwrapping the received expression also covers the `.C` selector. Three sensitivity cases refuse the three
forms, naming the file and line as their plain forms do, and each is shown to fail with its unwrap removed. A dotted
timer name and a whole grouped receive ignore grouping too (decisions below).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Grouped dotted timer names.** Recommended: keep the three cases in #983. In `isDottedName`, switch on
  `ast.Unparen(e).(type)` so the existing recursion ignores grouping in a dotted timer name. Add a failing-arm
  sensitivity case for `case <-(s.timer).C:` with the same file, line and note as `s.timer.C`. Show that removing
  this unwrap breaks that case. Leave the imported package name check unchanged.
- **Grouped receives.** Recommended: `case (<-timer.C):` and `case (<-time.After(d)):` compile, survive gofmt and
  pass unrefused today (review round 1 on PR #1005, MEDIUM). `isTimerReceive` applies `ast.Unparen` to the receive
  before asserting the unary `<-`. Both spellings are checked with a reason above (no violation) and without one (one
  violation at the arm's line), and removing this unwrap loses them. Other option: a separate issue before #983
  closes.

## Impact

`internal/harness/contract/testtext_test.go` only. No repository test file changes count: on `main` no arm uses a
grouped form (task 1.2 checks this).
