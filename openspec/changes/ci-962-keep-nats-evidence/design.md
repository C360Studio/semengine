# Design: ci-962-keep-nats-evidence

Issue #962. Base `8d55de36`. Every `file:line` below is at that commit.

## Context

- **The integration run** is `go test -race -failfast -tags=integration -count=1 -p 2 -shuffle=on -timeout 10m`
  (`Taskfile.yml:146`). With `-failfast` a package starts no new test after its first failure, so `TestMain`'s
  `shared.Stop` removes the shared server soon after it. With `-timeout` the test binary panics and exits: no
  `t.Cleanup` and no code after `m.Run` runs.
- **Shared server** (`internal/harness/natsfixture/shared.go:54`): each test's `Reset` empties the server and
  registers an end-of-test connection check (`:163`), which runs after the test's own cleanups.
- **Own server** (`fixture.go:139`): `New` registers `Stop` on `t.Cleanup` (`:145`). `TB` (`:130`) has `Helper`,
  `Errorf`, `Logf`, `Cleanup`; its implementers are `*testing.T` and `internal/harness/scorecard/tb.go`'s
  `programTB`, which has a `failed` field.
- **Containers left behind** carry the label `org.c360studio.semengine.test` valued `<package> pid <n>`
  (`sweep.go:46`); Ryuk is off, so nothing removes them before the next run's 30-minute sweep. The broker's password
  is in the container's command (`--auth <token>`, `fixture.go:224`), so `docker inspect` gives what a client needs.
- **Logs**: `containerLogs` reads a container's log capped at 256 KiB (`deps.go:52`).
- **CI** (`.github/workflows/ci.yml`): the `Integration` job ends with `task verify -- integration` and uploads
  nothing. PR #977 (#974) also edits this file and merges first; this change merges `main` after it.

## Goals / Non-Goals

Goals: the issue's "Done when" list. Non-goals: the helper process's log on a timeout (#914); message bodies; keeping
evidence from local runs unless a developer sets the variable; the `Checks` job.

## Decisions

**D1. One writer, three callers.** `writeEvidence(ctx, folder, url, log, logErr)` connects to `url`, reads every
stream's `StreamInfo` and every consumer's `ConsumerInfo` through `jetstream`, and writes `server.log` and
`jetstream.json` (`{"streams":[{"info":…,"consumers":[…]}]}`, indented) into `folder`: the server log, stream and
consumer information, and errors for partial reads. A read that fails is written into `jetstream.json` under
`"errors"` beside whatever was read, and the log is
written whatever the connection does: evidence is partial, never absent. The two callers in the test process use a
fresh 30-second context (the test's own has ended when cleanups run); the program bounds its whole run at five
minutes.

**D2. In the test process.** When `SEMENGINE_NATS_EVIDENCE_DIR` is set and `t.Failed()`:

- the shared server writes `<dir>/<package>/<test name>/`. Once the shared server is available, `Reset` registers
  this failure-only cleanup before its reset assertions. Go runs cleanups last-registered first, so it runs after the
  test's cleanups and the end-of-test connection check, before the next reset or `Stop`: a reset assertion or a
  connection check that first fails the test leaves evidence too;
- `New`'s cleanup writes the same folder (suffixed `-own-<short container id>`) before `Stop`; `TB` gains `Failed()`
  and `Name()` for it. A test may stop its own server itself (an outage test does), which removes the container before
  the cleanup knows the verdict, and a later `go test -timeout` panic would skip the cleanup altogether. So with
  evidence enabled, before explicitly removing an own server, `Stop` uses the same writer to save its bounded log and
  JetStream reads in a fresh, fixture-specific folder under the artifact root (the `-own-<short container id>` folder
  above). `New`'s cleanup discards only that fixture's provisional files on success. On failure or process timeout the
  files remain available for upload. A passing test leaves no evidence. With the variable unset nothing is written.
  Cleanup's own Stops (`New`'s, and `Shared.Stop` after `m.Run`) take no snapshot. The reads are bounded by the
  evidence budget and the connect's 5-second dial timeout, so a paused server is still removed; removal never waits
  on a broker reply.

A failure to write is reported with `t.Logf` and does not fail the test further: the test has already failed, and
the evidence is a diagnostic. Path parts are made safe by replacing every byte outside `[A-Za-z0-9._-]` with `_`.

**D3. After the job.** `go run ./internal/harness/natsfixture/natsevidence <dir>` lists containers with the label,
and for each writes `<dir>/leftover/<label value>-<short id>/`: `server.log` from Docker and, while the container
runs, `jetstream.json` through its mapped client port and the `--auth` token from its command. It prints one line per
container, exits 0 when there is nothing to collect, and non-zero only when Docker cannot be listed; per-container
failures are printed and written beside the files. It removes nothing: the runner is discarded and locally the sweep
does it. Like every natsfixture path, it turns Ryuk off before its first testcontainers call (testcontainers reads
its configuration once per process), but runs no sweep, which could remove a container it is about to read.

**D4. CI.** In the `Integration` job, the `task verify -- integration` step sets
`SEMENGINE_NATS_EVIDENCE_DIR: ${{ runner.temp }}/nats-evidence` (a job-level `env` cannot read the `runner` context);
after it, a step `if: failure()` runs D3, and a step `if: failure()` runs
`actions/upload-artifact` (pinned by commit like every other action) with `name: nats-evidence`,
`if-no-files-found: warn` and a 14-day retention. A passing job skips both, so it uploads nothing and adds no time.
`toolcheck`'s `TestCIWorkflowPinned` requires the run line to be the last step
(`internal/harness/toolcheck/mergegate_test.go:768`). `Checks` still ends with its verify step; only for `Integration`
does the guard skip trailing `if: failure()` steps first. Its sensitivity test gains a clean case with two such steps
after Integration's line, a failing one with an `if: always()` step there, and a failing one with an `if: failure()`
step after Checks' line.

## Proof

- Integration tests in `natsfixture`, each creating a stream and a durable consumer first: a shared-server test that
  passes until the end-of-test connection check reports an open client; a reset that fails on an open connection
  with the server running; and an own server under a `testing.TB` that reports `Failed()`. After each, its folder
  exists, `jetstream.json` names that stream and consumer, and `server.log` holds the ready line. With the variable
  unset, nothing is written. A test runs `natsevidence`'s collect function against an own server's label value and
  finds the same.
- Shown able to fail: dropping either caller's write makes its test fail, and registering the shared server's evidence
  cleanup after the connection check fails both shared-server tests (mutation runs quoted in notes).
- CI: one throwaway commit adds a failing assertion in one package and a test that waits on `t.Context()` past
  `-timeout` in another, each after creating a stream and consumer; the run's artifact holds both packages' folders.
  The commit is reverted; both run links and the passing run's job time against recent `main` runs go in the PR.

## Risks

- A test that fails while the server is unreachable gets a log and an error line, not stream state (D1).
- A large log is capped at 256 KiB, the start-failure cap.
- `jetstream.json` may hold subjects and stream names only; no secrets beyond the per-run broker token, which is
  not written.
