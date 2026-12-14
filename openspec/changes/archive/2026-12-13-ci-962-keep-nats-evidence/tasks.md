# Tasks: ci-962-keep-nats-evidence

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. The first ruling, No at `sha256:4805f4a4358d`
  (<https://github.com/C360Studio/semengine/pull/979#issuecomment-7676814919>), moved the shared server's evidence
  cleanup ahead of the reset assertions, dropped the account read, and kept failure-only steps to Integration.
  Judged by codex (gpt-6.3-astra, high) at `sha256:ccf9c4baeaff`:
  <https://github.com/C360Studio/semengine/pull/979#issuecomment-7677358736>

## 1. Evidence in the test process

- [x] 1.1 `writeEvidence` (design D1) and the two callers (D2); `natsfixture.TB` gains `Failed() bool` and
  `programTB` implements it. Check: the `natsfixture` integration tests for a failed shared-server test, a failed
  own-server test and the unset variable pass, and each fails first without its caller's write; the shared-server
  tests are a test failed only by the connection check and a reset that fails with the server running.
- [x] 1.2 Shown able to fail: with either caller's write removed, its test fails, and with the shared server's
  evidence cleanup registered after the connection check, both shared-server tests fail. Check: output in
  `notes/1.2.md`.

## 2. Evidence after the process

- [x] 2.1 `internal/harness/natsfixture/natsevidence` (D3), its doc comment naming #962 and the timeout it serves.
  Check: its integration test against an own server's container passes, and fails with the collect step removed.

## 3. CI and docs

- [x] 3.1 `ci.yml`'s `Integration` job sets the variable and runs the two `if: failure()` steps (D4), with
  `actions/upload-artifact` pinned by commit; `TestCIWorkflowPinned` lets only `if: failure()` steps follow
  Integration's verify line, and none follow Checks'. Check: `task test:tools`; the sensitivity cases with an
  `if: always()` step after Integration's line and an `if: failure()` step after Checks' line fail; `task verify`.
- [x] 3.2 `docs/test-infrastructure.md` says where the evidence is and what each file holds. Check: `task docs:check`.
- [x] 3.3 A throwaway commit makes one package fail an assertion and another time out; the run's artifact holds both
  folders; the commit is reverted. The run links, and the passing head run's `Integration` time against three recent
  `main` runs, are in `notes/3.3.md`. Check: the run links open.

## 4. Round-1 review fixes

- [x] 4.1 An explicit `Stop` of an own server writes the two files before removing it when the variable is set, and
  `New`'s cleanup removes them when the test passed (design D2). Check: `TestExplicitStopKeepsOwnServerEvidence`
  (failure before and after Stop, files checked before any cleanup and after it) and
  `TestExplicitStopWithoutFailureLeavesNothing` pass, and fail against an in-memory snapshot and without the removal;
  the paused-server and repeated-Stop tests pass with the variable set; the test choice is in `notes/4.1.md`.
- [x] 4.2 `docs/test-infrastructure.md` says the timeout folders hold the state when the collector read it, and the
  delta's "Own server per test" lists the six `TB` methods. Check: `task docs:check`; `task spec:check`.

## 5. Review and archive

- [x] 5.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL
  (<https://github.com/C360Studio/semengine/pull/979#issuecomment-7682777844>, APPROVE at b0fdbe11).
- [x] 5.2 Archive: `openspec archive ci-962-keep-nats-evidence` in one documents-only commit, syncing both deltas.
  Check: `task spec:check`.
