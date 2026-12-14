# Tasks: test-966-service-config-deadlines

One PR. Gates per code task: `task verify` on a clean tree. Site lines are on `main` at `68502467`.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:3b75b82fb774`:
  <https://github.com/C360Studio/semengine/pull/989#issuecomment-7687372284>; the proposal was revised after
  review round 1 (<https://github.com/C360Studio/semengine/pull/989#issuecomment-7692794753>) and judged again at
  `sha256:e5f2bb63afcc`: <https://github.com/C360Studio/semengine/pull/989#issuecomment-7693655481>

## 1. The change

- [x] 1.1 The 25 waits that reach a JetStream API call take `context.WithTimeout(t.Context(), time.Hour)`:
  `config/key_family_integration_test.go:156`, `manager_arbitration_integration_test.go:32` (`testContext`),
  `manager_identity_integration_test.go:678`, `manager_integration_test.go:582`, `:622`, `:656`,
  `manager_lifecycle_adapter_integration_test.go:183`, `:196`, `manager_lifecycle_integration_test.go:48`, `:116`,
  `:158`, `:186`, `:230`, `:251`, `:273`, `:322`, `:416`; `service/message_logger_kv_integration_test.go:78`, `:128`,
  `:158`, `:187`, `:240`, `:272`, `:304`, `metrics_forwarder_integration_test.go:67`. Check: the two packages'
  integration tests pass under `-race`.

- Evidence for 1.1: commit `17769f9d`; `go test -race -count=1 -tags integration ./config/ ./service/`: both `ok`,
  and `task verify` on a clean tree: `verify: ok`.
  Details: <https://github.com/C360Studio/semengine/pull/989#issuecomment-7687744659>
- [x] 1.2 The 28 waits (27 after task 1.8) take the test's context, and a `select` or loop check whose only purpose
  was the removed deadline goes: `config/manager_lifecycle_adapter_integration_test.go:63` (the caller's context), `:133`
  (`t.Context()`), `manager_lifecycle_integration_test.go:215`, `:366`, `:445` (the test's hour context; `:215` drops
  its check that the one-second context had not ended); `service/base_integration_test.go:35`, `:53`,
  `component_startup_test.go:31`, `heartbeat_test.go:265`, `message_logger_http_test.go:56`, `:514`,
  `message_logger_kv_integration_test.go:223`, `message_logger_kv_watch_integration_test.go:140`,
  `message_logger_subscription_integration_test.go:81`, `:110`, `:189`, `:234`, `:338`, `:395`,
  `metrics_forwarder_integration_test.go:107`, `metrics_forwarder_test.go:230`, `service_manager_prop_test.go:202`
  (its pass token kept),
  `startup_observability_amendment_test.go:392`, `startup_observability_test.go:571`,
  `storage_observability_http_test.go:351`, `storage_observability_integration_test.go:66`,
  `storage_observability_test.go:47`, `:226`. (Task 1.8 returns `:215` to its one-second Stop.) Check: under an
  overlay (`go test -overlay`) that keeps the model-registry watcher's goroutine running after `Manager.Stop`,
  `TestStopWithAModelRegistryWatcherReturnsPromptly` hangs until
  `go test -timeout`; under one whose heartbeat loop never returns after release, the second `Stop` in
  `heartbeat_test.go` hangs likewise; unmutated, both packages' unit and integration tests pass.

- Evidence for 1.2: commit `17769f9d`. With the model-registry forwarder never returning,
  `TestStopWithAModelRegistryWatcherReturnsPromptly` hung at `manager.Stop(ctx)` until `panic: test timed out after
  45s`; with the heartbeat loop never returning after release, `TestHeartbeatFailedStopIsRetried` hung at the second
  `Stop`'s result until `panic: test timed out after 45s`. Unmutated, both packages pass.
  Details: <https://github.com/C360Studio/semengine/pull/989#issuecomment-7687744659>
- [x] 1.3 The nine kept deadlines carry `// Own deadline: <reason>` on the line above:
  `config/manager_lifecycle_integration_test.go:299`, `:436`; `service/base_lifecycle_test.go:153`,
  `component_manager_lifecycle_test.go:627`, `heartbeat_test.go:258`,
  `message_logger_subscription_integration_test.go:229`, `metrics_forwarder_test.go:223`, `service_manager_test.go:782`,
  `storage_observability_test.go:219`. Check: `TestNoOwnDeadlineInTests` passes with `ownDeadlineRecord["service"]`
  removed and `ownDeadlineRecord["config"]` at 1 (the poll #986 owns).

- Evidence for 1.3: commit `17769f9d` marks the nine; `TestNoOwnDeadlineInTests` passes with the `service` entry
  removed and `config` at 1, and `task verify`: `verify: ok`.
- [x] 1.4 `config_boot_process_restart_integration_test.go` runs the writer, then the reader once the writer has
  exited, through `prochost.Start` and a `TestHelperProcess` calling `prochost.Helper` per role; the parent waits with
  `p.Wait(t.Context())` and requires each role's own success exit code. Each helper's JetStream work takes
  `context.WithTimeout(t.Context(), time.Hour)` in the helper; its stops keep their bounded contexts.
  `fixture_client_integration_test.go`'s `TestMain` role dispatch, `configBootProcessParentBound` and
  `configBootProcessChildBound` go. Check: unmutated, both roles pass; with a role name no helper serves, the parent
  fails on the exit code; under an overlay (`go test -overlay`) whose role writes its PID to a file on entry and then
  blocks on a channel nothing closes, ignoring its context, the parent reaches `go test -timeout`, and that PID is
  shown to have exited after the parent ended.

- Evidence for 1.4: commit `17769f9d`. Both roles pass; the helper `config-boot-nobody` exited 0 and the parent
  failed on `expected: 3 actual: 0`; with the role blocked whatever its context, the parent panicked at
  `process.Wait(t.Context())` after 40 s, and PID 52262 from the role's file, alive until then, was gone the same
  second, its stderr reading `stdin reached end-of-file`.
  Details: <https://github.com/C360Studio/semengine/pull/989#issuecomment-7687744659>
- [x] 1.5 A follow-up issue in `backlog` lists the duration-argument bounds in these tests:
  `natsfixture.AwaitNativeDeliveryBlocked` (`config/manager_lifecycle_integration_test.go:362`,
  `service/message_logger_kv_watch_integration_test.go:479`), `natsfixture.AwaitNoStacks`
  (`config/manager_lifecycle_integration_test.go:376`, `service/message_logger_kv_watch_integration_test.go:491`),
  `server.ReadyForConnections(5*time.Second)` (`config/manager_lifecycle_integration_test.go:414`) and
  `control.NextMsg(stopBound)` (`service/message_logger_subscription_integration_test.go:268`). Check: the issue's
  URL.

- Evidence for 1.5: <https://github.com/C360Studio/semengine/issues/990>, in `backlog`.
- [x] 1.6 After #986 and #987 merge, `main` is merged, `ownDeadlineRecord["config"]` is removed and every count is
  rechecked with `TestNoOwnDeadlineInTests`.

- Evidence for 1.6: merge commit `61480278` brings in `main` at `360136cd` (#986 and #987 merged); the record keeps
  `main`'s lines for every other package and drops `config` and `service`. `go test -count=1 -run TestNoOwnDeadline
  ./internal/harness/contract/`: `ok`; `task verify` on a clean tree at `61480278`: `verify: ok`.

## 1R. Review round 1

Findings: <https://github.com/C360Studio/semengine/pull/989#issuecomment-7692794753>.

- [x] 1.7 `startSubscriptionLogger` starts the logger under `context.WithCancel(t.Context())`, cancelled once Start
  returns, as a caller's startup context ends. Check: `task mutate:check` with the logger's run context made from
  Start's context (`service/message_logger.go:282`) against `TestMessageLoggerRetriesSubscribeUntilConnected` reads
  detection.

- Evidence for 1.7: commit `27bc73b0`. `GOFLAGS=-tags=integration task mutate:check -- -pkg ./service -test
  TestMessageLoggerRetriesSubscribeUntilConnected -file service/message_logger.go -mutant <copy> -runs 1 -timeout 90s
  -expect-text 'the retry subscribes once the client connects'`: baseline pass (1.837s), mutant hang at the 1m30s
  timeout, after-run pass (1.794s), `verdict: detection: by hang, not by an assertion`.
- [x] 1.8 `TestStopWithAModelRegistryWatcherReturnsPromptly` keeps the one-second Stop and its assertion that the
  config-manager spec names, marked `// Own deadline:` as the behaviour under test. Check: the test and
  `TestNoOwnDeadlineInTests` pass.

- Evidence for 1.8: commit `27bc73b0`; `go test -tags integration -race -count=1 -run
  '^(TestStopWithAModelRegistryWatcherReturnsPromptly|TestNoOwnDeadlineInTests)$' ./config/
  ./internal/harness/contract/`: both `ok`.
- [x] 1.9 The proposal, the PR description and the boot helper's comment say the hour does not reach the JetStream
  calls a `Manager`'s Start makes under its run context (`config/manager.go:420-430`), which keep the 5 s default.
  Check: the revised proposal is judged.

- Evidence for 1.9: judged Yes at `sha256:e5f2bb63afcc`:
  <https://github.com/C360Studio/semengine/pull/989#issuecomment-7693655481>; the Judged-by line is commit `2f079001`.
- [x] 1.10 The cleanup-root deadlines that bound test-body work are filed as an issue labelled `status:blocked`, and the
  stale comments at `service/message_logger_kv_watch_integration_test.go:312-315` and
  `service/storage_observability_test.go:198` are refreshed. Check: the issue's URL.

- Evidence for 1.10: <https://github.com/C360Studio/semengine/issues/995>, labelled `status:blocked` on this pull
  request, milestone left to the owner; the comments are refreshed in commit `27bc73b0`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  APPROVE by codex (gpt-6.3-astra, high) at `8083b1f3`:
  <https://github.com/C360Studio/semengine/pull/989#issuecomment-7694688755>
- [x] 2.2 Archive: `openspec archive test-966-service-config-deadlines` in one documents-only commit. Check:
  `task spec:check`.
