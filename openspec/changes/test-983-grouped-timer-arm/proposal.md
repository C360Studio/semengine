# Proposal: test-983-grouped-timer-arm

Approved-by:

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
forms, naming the file and line as their plain forms do, and each is shown to fail with its unwrap removed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Only the three named forms.** Recommended: the change unwraps only where #983 names a gap. Other grouped
  spellings the issue does not name, such as `(time).After` or `(s.timer).C`, are listed in a comment on #983 for a
  follow-up, not fixed here. Other option: unwrap every level in this PR.

## Impact

`internal/harness/contract/testtext_test.go` only. No repository test file changes count: on `main` no arm uses a
grouped form (task 1.2 checks this).
