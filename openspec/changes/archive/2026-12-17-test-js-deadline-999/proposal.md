# Proposal: test-js-deadline-999

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:14db39940e24

Track: `quick`. It changes one Requirement ("No own deadlines in tests") in one capability (`harness-boundaries`) and
adds none. Closes #999. #994 and then #988 follow it.

## Why

`nats.go` v1.56.0 ends a JetStream call after 5 s when its context has no deadline, and `FlushWithContext` refuses such
a context (measured: `notes/probe.md`). Tests switch that off with `context.WithTimeout(t.Context(), time.Hour)`, which
reads like an hour-long test limit. `main` at `2cd932e6` has 185 hour-long context deadlines in 78 test files, the
reason is copied beside many of them, and the own-deadline check lets any hour through without one.

**Can one long default on the JetStream handle replace them? No.** `jetstream.WithDefaultTimeout` works, but it is set
where the handle is made. Of the 169 places that hold the hour for this reason, 1 uses only a handle its test makes.
156 reach JetStream, at least in part, through `natsclient.Client`, whose one constructor call (`client.go:595`) is
production code, so a test option there is a back door. In the last 12 the call that needs the hour is a restart of the
NATS fixture (6) or a flush (6), which that option does not cover.

## What changes

- New `probe.WithoutDefaultTimeout(parent) (context.Context, context.CancelFunc)` in `internal/harness/probe`. It is
  the hour-long context, and its comment is the one place that explains it.
- The places below change; no product code does. Each keeps the parent, limit and cancel it has today.

| Case (row of `docs/testing.md`, "Which form a wait takes") | Places | Form |
| --- | --- | --- |
| Direct JetStream call, flush with a context, or fixture restart (row 2) | 169 | the helper; the copied comment goes |
| A `synctest` fake clock drives the limit, on the test's context (row 5) | 8 | stays, with `// Own deadline: <reason>` |
| The same, on `context.Background()` (row 5) | 8 | stays, with `// Own deadline: <reason>` |

- `TestNoOwnDeadlineInTests` loses its hour exemption. A bare hour on the test's context then counts like any other
  limit. The helper needs no exemption: the check reads direct `context.With...` calls in test files only.
  `ownDeadlineRecord` stays empty.
- Row 2 of the table, the check's description in `docs/testing.md`, the rules-index row and one phrase in the
  SemEngine developer contract ("under an hour") say the same.

## Decisions you are making by approving

- **The helper takes the caller's context and returns the cancel function.** Recommended: each place changes one line
  and nothing ends earlier or later than today. Other option: take `t` and cancel in `t.Cleanup`, which saves the
  `defer cancel()` line but moves when the context ends in 169 places.
- **One helper for JetStream calls, flushes and fixture restarts.** Recommended: all three need a deadline that cannot
  fire first, and the comment names each reason. Other option: three names for one hour.
- **No exemption for a bare hour.** Recommended: use the helper or give a reason. Cost: a pull request that adds a bare
  hour after this merges fails the check until it changes that line.

## Not in this change

Limits inside product code stay, such as `natsclient.KVStore`'s 5 s per operation. Cleanup stays bounded, and no
child-process wait changes. Short limits on a cleanup root are #994; limits passed as a duration are #988.

## Impact

Test files in 13 packages, `internal/harness/probe`, `internal/harness/contract/testtext_test.go`, `docs/testing.md`,
`.agents/rules-index.md`, `.agents/contracts/semengine-developer.md` and the `harness-boundaries` spec. PR #1058 shares
six of the test files and `docs/testing.md`, and merges first. No gate file changes: the repository has no
`scripts/gate-files.sh`, so it defines none.
