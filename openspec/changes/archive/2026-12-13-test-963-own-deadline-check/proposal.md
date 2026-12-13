# Proposal: test-963-own-deadline-check

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:72e1dbb80078

Track: `quick`. It changes one Requirement ("No own deadlines in tests") in one capability (`harness-boundaries`) and
adds no Requirement. Closes #963. Milestone `test-discipline`.

## Why

`go test -timeout` is the one deadline for work that must finish (`docs/testing.md`, "Concurrency and cleanup").
`TestNoOwnDeadlineInTests` refuses only a failing `select` arm on a timer. The two other spellings, a
`context.WithTimeout` on the test's context and a polling call such as `require.Eventually`, are left to review, and
they came back (#937 fired in CI on 2026-12-10; #554 and #502 list sites). The tree holds 369 of them in 30 packages:
352 context deadlines and 17 `require.Eventually` calls. Every flake class with a mechanical check stopped; every
class left to review came back.

## What changes

- `TestNoOwnDeadlineInTests` also finds, in every test file, a context deadline (`WithTimeout`, `WithDeadline` and
  their `Cause` forms) on a parent that is not a cleanup root, and a polling call (`Eventually`, `Never`, their `f`
  and `WithT` forms). The same `// Own deadline: <reason>` comment on the line above admits one.
- Existing calls are not rewritten here. `internal/harness/contract/owndeadline_record_test.go` records each
  package's count; the test fails when a package has more (naming every call) and when it has fewer and the record
  was not lowered (naming the count to write). The cleanup is #937, #554, #502 and the package issues after this one.
- Sensitivity cases: one per spelling, the cleanup roots and two hour forms passing, a short budget naming an hour
  failing, a rise, a fall, a stale entry.
- `docs/testing.md`, the `AGENTS.md` row and the `.agents/rules-index.md` row say what the check sees and still
  cannot see.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Which parent is "the test's own context".** Recommended: every parent except `context.Background()`,
  `context.TODO()` and a `context.WithoutCancel(...)` call (the roots a cleanup uses, since `t.Context()` is
  cancelled when cleanup runs); a parent in a variable counts as the test's own, because the check does not follow
  assignments. Cost: a cleanup deadline on a variable parent is refused until it spells its root inline or is marked.
  Other option: only a parent that calls `.Context()` (`t.Context()`, `b.Context()`), which misses the common
  `ctx := t.Context()` then `WithTimeout(ctx, ...)` shape (38 sites today).
- **The hour fallback.** Recommended: check only the second argument, grouping parentheses ignored. For `WithTimeout`
  and `WithTimeoutCause`, exempt the direct duration `time.Hour`; for `WithDeadline` and `WithDeadlineCause`, exempt
  `time.Now().Add(time.Hour)`. Any other budget counts, so `time.Hour` inside another calculation or in a cause
  grants no exception. A named constant worth an hour is counted; its cleanup renames or marks it.
- **Polling calls on any receiver.** Recommended: the six names on any receiver, so `require.New(t)` and testify
  suites are covered; nothing else in the tree uses those names. Other option: only the `require.` and `assert.`
  packages, the issue's four.
- **The record is a Go map in the contract package.** Recommended: one `map[string]int` keyed by package directory,
  exact match, which shows each lowering in the diff of the change that cleans a site. Other option: a `testdata`
  text file, which needs a parser and a format.
- **A deadline on a cleanup root stays review work.** A `WithTimeout(context.Background(), ...)` that bounds work
  that must finish, not cleanup, is not seen; telling the two apart needs to know where the call sits.

## Impact

`internal/harness/contract/testtext_test.go`, the new `owndeadline_record_test.go`, `docs/testing.md`, `AGENTS.md`,
`.agents/rules-index.md` and the `harness-boundaries` spec. No production code. Merges after #977, #978 and #979,
which also edit `AGENTS.md`, `.agents/rules-index.md` or `docs/testing.md`.
