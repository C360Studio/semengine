# Proposal: fix-914-smoke-restart-evidence

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:a0c04a964cfc

Track: `quick`. No spec Requirement is added and one capability changes: two existing `process-host` requirements
gain a sentence each. Closes #914. Milestone `test-discipline`.

## Why

When `TestSmoke_WarmRestartOverALargeStore` timed out inside `restartStack` (#906), nothing said which component's
`Start` had not returned. The stack runs in a `prochost` helper whose stdout and stderr go to files under
`t.TempDir()`; the test's cleanup prints them only when the test failed
(`internal/harness/prochost/prochost.go:119-140`). A `go test -timeout` panic runs no cleanup, so on exactly that
failure the helper's log is never printed. The progress lines #907 added come from the test process, not the helper.
And the helper logs at Info, while the component manager names each component's start ("Starting component") and
its success ("Component started successfully") at Debug (`service/component_manager_lifecycle.go:73-128`), and
starts a phase's components concurrently, so even the file cannot name a start that never returned.

## What changes

- `prochost.Start` hands the helper the test binary's own stderr as an extra inherited file (descriptor 3). A new
  `prochost.Stderr()` returns a writer that writes to the helper's stderr file and then to that descriptor. The helper
  writes both copies itself, so nothing in the test process has to survive for the line to reach `go test`'s output.
- The line a helper writes when its test process has ended goes through the same writer, so a timeout's output also
  says that the helper exited and why.
- The smoke stack helper logs through `prochost.Stderr()` (its `slog` handler and its exit error). During smoke
  startup it lets the component manager's existing Debug start and completion messages through, with component names
  and any failure messages: its handler's existing level setting (a `slog.LevelVar`) is Debug until the services'
  `StartAll` returns, then Info. An outstanding start is the named "Starting component" with no matching outcome,
  allowing for concurrency; an unmatched entry shows an unfinished startup path, not the underlying cause. No new
  production instrumentation, per-component tracking, watchdog or deadline.
- `TestHelperEndsWhenItsTestProcessEnds` also checks that the grandchild's exit line reached the helper-parent's
  stderr, in all four ways the parent ends, the `-timeout`-style panic among them. It fails on today's code.

What a developer sees change: when the smoke package fails or times out, its output carries the stack helper's log
lines, unframed, before the panic, with each component's named start and outcome. Startup at Debug also lets
through other packages' Debug lines until `StartAll` returns, such as graph-index's per-entity "entity rows
unchanged" on a warm restart (327 Debug lines after the restart began in a local run of 4,000 entities). A passing
package prints nothing new (`go test` without `-v` prints a passing package's output only on failure); with `-v` the
helper's log lines appear in the output.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The helper writes the copy itself, through an inherited descriptor.** Recommended: no copier in the test process,
  which a timeout panic kills. Other option: `cmd.Stderr = io.MultiWriter(file, os.Stderr)`, whose copier dies with
  the test process, after which the helper dies of a broken pipe on its next stderr write and its exit line is lost.
- **Only what a helper writes through `prochost.Stderr()` is copied.** Recommended: a helper's own Go panic trace
  stays in its stderr file, which a test that is still running prints on failure. Other option: re-point descriptor 2
  inside the helper through a pipe and a copier, which loses a crash's trace from both places when the copier dies.
- **The settlement helpers in `processor/graph-ingest` are not changed.** Recommended: they can adopt
  `prochost.Stderr()` when one of them needs it; this change answers the smoke failure. Other option: switch them too.

## Impact

`internal/harness/prochost/prochost.go`, `prochost_test.go`, `internal/smoke/stack_integration_test.go`,
`docs/testing.md` (two sentences), and the `process-host` spec. Test-only code; no exported production symbol,
`go.mod` or configuration change. Whether #906's hang is a known flake (`class:flake`) stays the owner's call, outside
this change. No open pull request touches these files; #976 and #977 merge first and do not overlap.
