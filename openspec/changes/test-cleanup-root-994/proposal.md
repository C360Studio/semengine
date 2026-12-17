# Proposal: test-cleanup-root-994

Approved-by:

Track: `quick`. It changes one Requirement ("No own deadlines in tests") in one capability (`harness-boundaries`) and
adds none. Closes #994.

## Why

`TestNoOwnDeadlineInTests` skips every limit built on `context.Background()`, `context.TODO()` or
`context.WithoutCancel(...)`, because cleanup needs one. Tests also use that form for work that must finish, where a
loaded machine can trip it before the work is wrong. `main` at `08fb1761` has 168 such limits: 75 inside a `t.Cleanup`
function or a deferred function, and 93 elsewhere.

## What changes

**The check** skips such a limit only where cleanup runs, read from the syntax tree:

1. inside a function literal passed to `t.Cleanup` or run by `defer`;
2. inside a named helper that the package's test files use only in those two places;
3. inside a function that takes a `*testing.M`: no test, and so no test context, exists there.

Anywhere else it counts like any other limit. `ownDeadlineRecord` stays empty.

**The 93 places** (listed in `notes/1.1.md`), by row of `docs/testing.md`, "Which form a wait takes":

| Case | Places | Form |
| --- | --- | --- |
| Cleanup the new rule recognises: 26 `TestMain` helpers, 1 cleanup-only helper | 27 | stays |
| Cleanup written as a local function (row 4) | 5 | becomes a named helper, same limit |
| A helper called from test bodies and from cleanup | 15 | each caller uses its own form |
| Work that must finish (row 1) | 7 | `t.Context()`; the one `Example`, which has none, drops its limit |
| JetStream calls for a whole test (row 2) | 13 | `probe.WithoutDefaultTimeout(t.Context())` |
| A fake clock, or the limit is what is tested (row 5) | 18 | stays, with a reason |
| The same, already marked | 8 | stays |

Eleven of the 15 shared helpers stop or close something, and test bodies call them 204 times (139 are `stopContext` in
`service`). Those calls move to `t.Context()`; the calls in cleanup keep their limit.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The check follows a helper's name.** Recommended: rule 2 above. It leaves 125 cleanup calls such as
  `defer closeClient(t, c)` as they are, and a later call from a test body fails the check. Other
  option: literals only, as #994 words it, with a comment on each helper; nothing would then stop a body call.
- **Cleanup also means after `m.Run()` in `TestMain`.** Recommended: row 4 of the table says so. Other option: the same
  comment 26 times.
- **An hour-long cleanup limit stays where it is today.** The `stopComponent` or `stopOutput` of seven packages uses
  one on purpose, so `go test -timeout` reports a stuck stop. Recommended: leave them, and give graph-ingest's fixture
  stop the hour too, because its own tests require a limit there. Other option: choose a short limit for each.
- **One pull request.** Recommended: most of it changes one argument per line, `service` gets its own commit, and #1060
  was the same size. Other option: the check and the rest first, then `service`'s 139 calls as a second lane.

## Impact

Not in this change: product code, limits passed as a duration (#988), and the 75 places already in cleanup.
93 test files in 21 packages, `testtext_test.go`, `docs/testing.md`, `.agents/rules-index.md` and the SemEngine
developer and reviewer contracts. No file is shared with #1051. No gate file changes: the repository has no
`scripts/gate-files.sh`, so it defines none.
