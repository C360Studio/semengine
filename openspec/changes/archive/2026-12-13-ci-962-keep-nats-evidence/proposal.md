# Proposal: ci-962-keep-nats-evidence

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:e1da77434303

Track: `design`. It adds Requirements to two capabilities (`nats-fixture`, `merge-gate`). Closes #962.

## Why

A failed `Integration` job leaves only its log; the NATS server each package ran against goes with the runner. So
issues #951 ("which consumer stayed"), #953 (did the recreated stream keep old messages) and #900 (keys missing after
a first push) could not be explained from what CI kept; nine flakes since October closed with no cause found. With
no test deadline of its own, a wrong wait now ends as a `go test -timeout` panic, which runs no test cleanup.

## What changes

- **A failed test writes its server's evidence.** When `SEMENGINE_NATS_EVIDENCE_DIR` is set and a test has failed,
  natsfixture writes, before the server is emptied or removed, a folder per test holding `server.log` (the
  container's log) and `jetstream.json` (every stream and consumer as the server reports them, and the errors of
  any read that failed). The shared server registers the write before its reset assertions, so it runs after the
  test's cleanups and the end-of-test connection check: a test failed by that check, or by a reset assertion, keeps
  evidence too. An own server writes it from its cleanup before `Stop`, or from `Stop` itself, before removal, when
  the test stops it; a passing test's cleanup deletes those. With the variable unset nothing changes.
- **A dead test process's servers are collected after it.** A program, `internal/harness/natsfixture/natsevidence`,
  finds every container still carrying the fixture's label and writes the same two files for each. After a
  `go test -timeout` panic those containers are still running (no cleanup ran, and Ryuk is off).
- **CI keeps it.** The `Integration` job sets the variable; on failure it runs the program, then uploads the folder
  as a run artifact. A passing job runs neither step and uploads nothing. `docs/test-infrastructure.md` says how to
  read it.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Two collection paths.** Recommended: in the test process for an assertion failure, and a program after the job
  for a timeout. An assertion failure must be caught in-process: the shared server's next reset (or `Stop` after
  `-failfast`) would empty it. A timeout can only be caught from outside. Other option: keep every failed test's
  container running and collect all of them afterwards; the shared server would then need a fresh container after
  each failure, which changes the fixture more.
- **What is kept.** Recommended: the server log and `jetstream.json` (stream infos, consumer infos, read errors).
  Message bodies and key-value values are not copied. Other option: also copy every stream's messages, which can be
  large and holds nothing #951 or #953 needed beyond the counts and sequences the infos carry.
- **`natsfixture.TB` gains `Failed() bool` and `Name() string`** so an own server knows its test failed and names
  its folder after it. `*testing.T` has both; the one other implementer, the scorecard program's `programTB`, already
  keeps a `failed` field. Other option: dump an own server only on timeout, missing every assertion failure in the 15
  test files outside `natsfixture` that start one.
- **The CI guard lets failure-only steps follow Integration's verify line.** Recommended: `merge-gate`'s "CI runs
  verify as two parallel jobs" says `Checks` ends with its verify step and only `Integration` may append
  `if: failure()` steps after its own, and `toolcheck`'s workflow test checks that. Other option: run the collector
  and upload inside `task verify`, which cannot upload an artifact and would run on every local verify.
- **Shown on this pull request.** Recommended: one throwaway commit that makes one package fail an assertion and
  another time out, so one CI run shows both ways; it is reverted before review, and the run links go in the PR.

## Impact

Harness code only: `internal/harness/natsfixture` (evidence writer, `TB.Failed`, `TB.Name`), the new
`natsevidence` program, `internal/harness/scorecard/tb.go` (`Failed`, `Name`), `.github/workflows/ci.yml` (an env
line on one step, two `if: failure()` steps, one new pinned action, `actions/upload-artifact`),
`internal/harness/toolcheck/mergegate_test.go` (the guard above), `docs/test-infrastructure.md`, and the two spec
deltas. No production code. `scripts/gate-files.sh` is absent; the change edits `ci.yml`, a CI workflow.
