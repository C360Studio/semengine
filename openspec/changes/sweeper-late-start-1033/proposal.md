# Proposal: sweeper-late-start-1033

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:e987ecdd971b

Track: `quick`: two lines in one unit test; no spec Requirement, capability or production code change.
Closes #1033.

## Why

The case "a sweep started after input stopped" of `TestDeadlineSweeperStop`
(`processor/rule/deadline_sweep_test.go:391`) asserts that a sweeper started after input stopped lists no records. The
assertion cannot fail: the case asks for a sweep of `linger`, but its only live rule is `on-entities`, so `sweep`
returns at the live-rule lookup before it would list anything.

Confirmed on `main` at `2cd932e6`: with `deadlineSweeper.Run` changed to sweep before it checks for a stop,
`task mutate:check` reports `verdict: survivor`. The product code is correct.

## What changes

In that case only:

- The pack is built with `sweepRule("linger")`, so `linger` is live.
- The fakes are replaced by new ones after the first sweeper is joined, so the count holds only the late sweeper's
  listings, not the one the pack's own start makes.

A trial through Go's `-overlay` with `-race` passes on the unchanged product code, and with the wrong change fails at
the listing assertion ("Should be zero, but was 1").

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Only this case changes.** Recommended: the fixture #1033 gives, and nothing else in the test or the package. Other
  option: a separate new test for the late start, which would repeat this case.

## Impact

`processor/rule/deadline_sweep_test.go` only; no gate file. No open pull request changes or plans to change this file
(#1051, #1052, #1053 and #1054 read, with their `tasks.md`), so merge order does not matter.
