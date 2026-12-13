# Tasks: fix-914-smoke-restart-evidence

One PR. Gates per code task: `task verify` on a clean tree. The test is seen to fail before the fix.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:a0c04a964cfc`:
  <https://github.com/C360Studio/semengine/pull/978#issuecomment-7676344112>; after review round 1 re-judged at
  `sha256:308e2e9fe188`: <https://github.com/C360Studio/semengine/pull/978#issuecomment-7679536270>

## 1. The fix

- [x] 1.1 Test first: `TestHelperEndsWhenItsTestProcessEnds` also reads the helper-parent's stderr file once the
  grandchild is gone and requires the grandchild's exit line in it, for each of the four ways the parent ends.
  Premises: `internal/harness/prochost/prochost_test.go:402-523`. Check: seen to fail on the base, quoted in
  `notes/1.1-1.3.md`.
- [x] 1.2 `prochost.Start` passes the test binary's stderr as `cmd.ExtraFiles[0]`; `prochost.Stderr()` writes to
  `os.Stderr`, then descriptor 3 inside a helper (to `os.Stderr` alone outside one); `Helper`'s exit line goes through
  it. Premises: `prochost.go:41-64,88-145`. Check: the test passes; `task test:unit`.
- [x] 1.3 During smoke startup, let the existing component manager's Debug start and completion messages through to
  `prochost.Stderr()`, with component names and any failure messages, through the handler's existing `slog` level
  setting (Debug until `StartAll` returns, then Info). In the warm-restart evidence, show the named starts and
  outcomes after "starting the restarted stack" on a completed run, and show that a forced timeout retains the named
  startup lines already emitted. Identify outstanding starts by name, allowing for concurrency. An unmatched entry
  indicates an unfinished startup path, not proof of the underlying cause. `docs/testing.md` says a helper's lines
  written to `prochost.Stderr()` reach the test output even on a timeout. Premises:
  `internal/smoke/stack_integration_test.go:210-232,328-333`, `service/component_manager_lifecycle.go:73-128`,
  `docs/testing.md:116-124,687-688`. Check: both runs quoted in `notes/1.1-1.3.md`; `task verify`.

- Evidence for 1.1 to 1.3: the test failed first and both smoke runs are quoted in `notes/1.1-1.3.md`; `task verify`
  passed on a clean tree at `c31cc900` (`verify: ok`).

## 2. Review rounds

- [x] 2.1 A helper whose test process ended exits even when the test binary's stderr is a full pipe nobody reads: on
  stdin end-of-file the watcher writes the reason to the stderr file, only then arms a two-second nonzero exit with
  `time.AfterFunc`, attempts the inherited write directly and exits nonzero as soon as it returns. Test first:
  `TestHelperEndsWhenItsTestStderrIsStalled` runs the helper-parent outside `Start` with its stderr a pipe it fills,
  idle and with a `prochost.Stderr()` write already waiting, and requires the grandchild gone within the failure bound
  and its reason in its stderr file before the pipe is read. Premises: review record
  <https://github.com/C360Studio/semengine/pull/978#issuecomment-7678401564>, `prochost.go:83-84`. Check: seen to
  fail on `be4891ab`, quoted in `notes/2.1.md`; `task verify`. Evidence: the test failed on `be4891ab` and fails
  again without the `time.AfterFunc` line (`notes/2.1.md`); `task verify` passed on a clean tree after the
  re-judgment (`verify: ok`).

- [x] 2.2 Review round 2: the "logging" row no longer sends a signal it cannot order after its handler. The test
  fills the pipe before it starts the helper-parent, and `park-log` writes its line through `prochost.Stderr()` as it
  starts; the row waits for that line in the grandchild's stderr file before it kills the helper-parent. Premises:
  review record <https://github.com/C360Studio/semengine/pull/978#issuecomment-7679872526>,
  `prochost_test.go:56-69,596-610`. Evidence: with a 250 ms start delay in both helpers (a throwaway overlay) both rows
  pass, and both fail again with the timer removed (`notes/2.2.md`); `task verify` passed on a clean tree
  (`verify: ok`).

## 3. Review and archive

- [x] 3.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `95b4c890` by codex (gpt-6.3-astra, high), round 3:
  <https://github.com/C360Studio/semengine/pull/978#issuecomment-7680471076>
- [x] 3.2 Archive: `openspec archive fix-914-smoke-restart-evidence` in one documents-only commit. Check:
  `task spec:check`.
