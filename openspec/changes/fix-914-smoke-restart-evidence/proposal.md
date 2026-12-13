# Proposal: fix-914-smoke-restart-evidence

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:a0c04a964cfc

Track: `quick`. No spec Requirement is added; two existing `process-host` requirements change. Closes #914.

## Why

When `TestSmoke_WarmRestartOverALargeStore` timed out inside `restartStack` (#906), nothing said which component's
`Start` had not returned. The stack runs in a `prochost` helper whose stdout and stderr go to files under
`t.TempDir()`; the test's cleanup prints them only when the test failed
(`internal/harness/prochost/prochost.go:119-140`). A `go test -timeout` panic runs no cleanup, so on exactly that
failure the helper's log is never printed. And the helper logs at Info, while the component manager names each
concurrent start and its success at Debug (`service/component_manager_lifecycle.go:73-128`), so even the file cannot
name a start that never returned.

## What changes

- `prochost.Start` hands the helper the test binary's own stderr as an extra inherited file (descriptor 3). A new
  `prochost.Stderr()` returns a writer that writes to the helper's stderr file and then to that descriptor. The helper
  writes both copies itself, so nothing in the test process has to survive for the line to reach `go test`'s output.
- When its test process ends, a helper writes the reason to its stderr file, then arms a two-second `time.AfterFunc`
  exit and attempts the inherited copy, exiting as soon as it returns: a full pipe nobody reads loses the copy.
- The smoke stack helper logs through `prochost.Stderr()`. Its handler's existing level setting (a `slog.LevelVar`) is
  Debug until the services' `StartAll` returns, then Info, so the component manager's existing Debug start and
  completion messages come through with component names and any failure messages. An outstanding start is a named
  "Starting component" with no matching outcome, allowing for concurrency: an unfinished startup path, not the cause.
  No new production instrumentation, per-component tracking, watchdog or deadline.
- `TestHelperEndsWhenItsTestProcessEnds` checks that the grandchild's exit line reached the helper-parent's stderr, in
  all four ways the parent ends; `TestHelperEndsWhenItsTestStderrIsStalled` checks the helper still exits when that
  stderr is a full pipe nobody reads, with and without a log write already waiting on it. Both fail on today's code.

What a developer sees change: a failed or timed-out smoke run's output carries the helper's log, unframed, with each
component's named start and outcome, plus other Debug lines until `StartAll` returns, such as graph-index's
per-entity "entity rows unchanged" (327 Debug lines after a local warm restart of 4,000 entities). In package-list
mode, as `task verify` runs `go test`, a passing package prints nothing new; in local-directory mode (`go test` with
no package argument) and under `-v` the helper's log appears on a pass too.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The helper writes the copy itself, through an inherited descriptor.** Recommended: no copier in the test process,
  which a timeout panic kills. Other option: `cmd.Stderr = io.MultiWriter(file, os.Stderr)`, whose copier dies with
  the test process, after which the helper dies of a broken pipe on its next stderr write and its exit line is lost.
- **Only what a helper writes through `prochost.Stderr()` is copied.** Recommended: a helper's own Go panic trace
  stays in its stderr file, which a test that is still running prints on failure. Other option: re-point descriptor 2
  inside the helper through a pipe and a copier, which loses a crash's trace from both places when the copier dies.
- **A two-second timer ends the exit's copy.** Recommended: a draining reader takes the line at once; the bound stays
  under the tests' 10-second failure bound. Other option: no attempt, which drops the copy every time.
- **The settlement helpers in `processor/graph-ingest` are not changed.** Recommended: they can adopt
  `prochost.Stderr()` when one of them needs it; this change answers the smoke failure. Other option: switch them too.

## Impact

`internal/harness/prochost/prochost.go`, `prochost_test.go`, `internal/smoke/stack_integration_test.go`,
`docs/testing.md` (two sentences), and the `process-host` spec. Test-only code; no exported production symbol,
`go.mod` or configuration change. Whether #906's hang is a known flake (`class:flake`) stays the owner's call, outside
this change. #977 also edited `docs/testing.md`, in other hunks; it merged first and merged in cleanly.
