# Tasks: test-967-graph-ingest-deadlines

One PR. Gates per code task: `task verify` on a clean tree. Site lines are in `processor/graph-ingest` on `main` at
`8026ad94`.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Approved by the owner at `sha256:910b43e5d85a`, head `74e1951f`:
  <https://github.com/C360Studio/semengine/pull/991#issuecomment-7697646392>

## 1. The change

- [x] 1.1 The 96 waits that reach a JetStream API call take `context.WithTimeout(t.Context(), time.Hour)`:
  `authority_gate_integration_test.go:214`, `:238`, `:271`, `:323`, `:350`, `:376`, `:419`, `:480`, `:532`, `:586`;
  `batch_integration_test.go:43`, `:91`, `:152`, `:181`, `:214`, `:271`, `:290`, `:325`;
  `batch_missing_integration_test.go:29`, `:121`; `cache_coherence_integration_test.go:49`;
  `cache_stale_repopulation_integration_test.go:65`; `cas_integration_test.go:22`;
  `commit_ambiguity_integration_test.go:76`, `:200`, `:337`; `component_integration_test.go:45`, `:66`, `:79`, `:134`;
  `config_ack_wait_integration_test.go:39`, `:73`; `dataflow_integration_test.go:24`; `discoverable_reads_test.go:20`;
  `entity_cache_stop_test.go:30`; `entity_mutation_integration_test.go:21`, `:87`;
  `fact_lane_fence_integration_test.go:25`, `:38`; `failed_start_callbacks_integration_test.go:137`;
  `file_restart_health_integration_test.go:24`; `guard_generation_integration_test.go:80`, `:166`;
  `health_integration_test.go:60`, `:110`, `:154`, `:193`, `:244`; `hierarchy_integration_test.go:52`;
  `hierarchy_replay_integration_test.go:117`; `hierarchy_sync_integration_test.go:80`, `:166`, `:250`, `:313`, `:460`,
  `:477`, `:568`, `:630`, `:682`; `keyed_ingest_integration_test.go:34`, `:82`, `:125`, `:169`, `:223`;
  `lifecycle_owner_test.go:112`, `:212`, `:279`; `long_apply_integration_test.go:55`;
  `memory_restart_health_integration_test.go:59`; `poison_scoping_integration_test.go:40`, `:97`;
  `query_integration_test.go:22`; `query_prefix_integration_test.go:32`, `:101`, `:174`, `:214`;
  `query_wire_contract_integration_test.go:32`; `readiness_gauges_integration_test.go:40`;
  `readiness_integration_test.go:145`, `:174`, `:253`, `:314`, `:375`, `:415`;
  `registered_type_gate_integration_test.go:105`, `:134`, `:154`, `:198`; `resident_stamp_integration_test.go:29`;
  `settlement_integration_test.go:288`; `stop_join_integration_test.go:30`;
  `structural_gate_wire_integration_test.go:37`, `:92`; `test_owner_integration_test.go:17`;
  `unconfirmed_write_integration_test.go:63`, `:112`. `componentTestTimeout` then bounds only the terminal `Stop` in
  `TestComponent_StartContextEndStopsNothing`'s cleanup and says so. Check: the package's unit and integration tests
  pass under `-race`.
  Why: each reaches a JetStream API call, which shortens a context with no deadline to 5 s (nats.go v1.56.0
  `jetstream/jetstream.go:461`, `:1277-1282`, probed on #985): `Start`'s bucket and consumer setup
  (`kvcatalog.EnsureCatalogBucket`, `setupSubscriptions`), direct `EnsureCatalogBucket`, `js.KeyValue`, `CreateStream`
  and `CreateOrUpdateConsumer` calls, and natsfixture's `Restart` (`stop_join_integration_test.go:30`), which needs a
  bounded context.

- Evidence for 1.1: commit `3d570e45`; `go test -race -count=1 -tags integration ./processor/graph-ingest/`: `ok`, and
  `task verify` on a clean tree: `verify: ok`. Details:
  <https://github.com/C360Studio/semengine/pull/991#issuecomment-7698185111>
- [x] 1.2 The 32 waits take the test's context: `component_integration_test.go:99`, `:121`, `component_test.go:658`,
  `lifecycle_integration_test.go:142`, `:202`, `:262`, `:556`, `:587` (a `Stop`, under `t.Context()`);
  `lifecycle_owner_test.go:258`, `:303`, `stop_join_integration_test.go:96` (a `Stop`, under the test's hour context);
  the deferred cleanup Stops at `health_integration_test.go:201` and `stop_join_integration_test.go:54` use the test's
  hour-bounded `ctx` from task 1.1. Each runs before its deferred cancel. Keep relay restoration and callback release
  before Stop;
  `query_prefix_integration_test.go:125` (`t.Context()`: a mock bucket and a real NATS request, `:125-157`); the helpers
  `health_integration_test.go:26` (`awaitHealthAfterTick`), `lifecycle_integration_test.go:492` (`awaitStatus`, and
  `statusBound` goes), `lifecycle_owner_test.go:86` (`awaitReleaseBegun`), `memory_restart_health_integration_test.go:42`
  (`awaitStreamVisible`), `pause_integration_test.go:52` (`awaitEntered`, its bound parameter removed),
  `readiness_integration_test.go:80` (`awaitEnvelopeAfterTick`, its `within` parameter removed),
  `settlement_integration_test.go:202` (`awaitSettlement`, its bound parameter removed, with `startSettlementHelper`'s)
  wait under the caller's context; `cache_stale_repopulation_integration_test.go:141`,
  `fact_lane_fence_integration_test.go:73`, `file_restart_health_integration_test.go:52`,
  `health_integration_test.go:228`, `long_apply_integration_test.go:88`, `readiness_integration_test.go:447`,
  `settlement_integration_test.go:326` (the test's hour context); `test_owner_integration_test.go:23`,
  `test_owner_test.go:22`, `:55`, `test_owner_child_test.go:104` (`t.Context()`). Check: under an overlay
  (`go test -overlay`) whose `cleanup` never returns from `WaitConsumerHandlers` after the callback is released,
  `TestStopJoinsCallbackAfterConnectionLoss` hangs at its last `Stop` until `go test -timeout`, and under one whose
  `Health` never reports stopped, `TestGraphIngestHealthAndDataFlowAnswerDuringAndAfterStop` hangs in
  `awaitReleaseBegun` likewise; unmutated, the package's tests pass.
  Why: a component `Stop` has no timer of its own (`component.go:553-593`: `WaitConsumerHandlers`, pool `Shutdown`,
  `Subscription.Drain`, the status loop's join); `probe.Await` polls on in-process state or on reads whose failure the
  poll retries; channel joins; a prochost `Wait` after `Kill`. Four helpers lose a duration parameter that only fed
  the removed deadline. `long_apply_integration_test.go:88` takes the hour context, not `t.Context()`: `FetchContext`
  on a context with no deadline uses a 30 s pull expiry (`jetstream_options.go:580-599`).

- Evidence for 1.2: commit `3d570e45`. With `cleanup` blocking once `WaitConsumerHandlers` returned nil,
  `TestStopJoinsCallbackAfterConnectionLoss` hung at its last `Stop` until `panic: test timed out after 45s`; with
  `Health` never reporting stopped, `TestGraphIngestHealthAndDataFlowAnswerDuringAndAfterStop` hung in
  `awaitReleaseBegun` likewise. Unmutated, the package passes. Details:
  <https://github.com/C360Studio/semengine/pull/991#issuecomment-7698185111>
- [x] 1.3 The four kept deadlines carry `// Own deadline: <reason>` on the line above:
  `component_integration_test.go:115`, `lifecycle_integration_test.go:177`, `:576`, `stop_join_integration_test.go:82`.
  Check: `TestNoOwnDeadlineInTests` passes with `ownDeadlineRecord["processor/graph-ingest"]` at 11.
  Why: each is the behaviour under test: a `Stop` already past its deadline (`component_integration_test.go:115`), a
  `Start` that must end on its 1 s context (`lifecycle_integration_test.go:177`, `:576`), a `Stop` that must end on
  its context while a callback is held (`stop_join_integration_test.go:82`).

- Evidence for 1.3: commit `3d570e45` marks the four; after `main` was merged (#986 removed the 11 polls) the count is
  0 and `TestNoOwnDeadlineInTests` passes with the entry removed. Details:
  <https://github.com/C360Studio/semengine/pull/991#issuecomment-7698185111>
- [x] 1.4 The owner-child proof (`test_owner_child_test.go`) runs each mode through `prochost.Start` and
  `TestHelperProcess`, in `test_owner_integration_test.go`; the parent waits with `p.Wait(t.Context())`, requires exit
  1, then reads the helper's output through a new `(*prochost.Process).Output`, which after `Wait` returns the stdout
  and stderr files prochost already writes and any read error. `Output`'s doc comment names the failure and #967: a
  stuck child can survive the parent's timeout, and the supervised child's exit 1 cannot tell the intended failure
  from an unrelated one without the captured output. A fixture that returns having failed is ended with `t.FailNow`.
  `graphIngestOwnerChildRequest`, its test, `TestGraphIngestOwnerChildFixture` and the 5 s `exec.CommandContext` go.
  Check: unmutated, each mode passes; a fixture that returns having failed exits 1; with a mode no helper serves, the
  parent fails on the exit code; under an overlay whose fixture blocks without reading its context, the parent hangs
  until `go test -timeout` and the helper's PID, recorded on entry, exits after the parent is gone. `prochost`'s
  tests cover `Output` after exit and its read error.
  Why: `test_owner_child_test.go:63` bounds the child test process at 5 s with `exec.CommandContext`; a package
  timeout skips that kill, and the child, run without `-test.timeout`, outlives the parent. The child's own 5 s
  (`:104`) takes `t.Context()` (task 1.2).

- Evidence for 1.4: commit `3d570e45`. Each mode passes; a mode no helper serves fails on `child exit = {Code:0 ...}`;
  without the `t.FailNow`, `cleanup-error` fails the same way; a fixture blocked whatever its context left the parent
  to panic at `test timed out after 30s`, and its PID, alive while the parent waited, was gone the second the parent
  exited, its line reading `stdin reached end-of-file`. Details:
  <https://github.com/C360Studio/semengine/pull/991#issuecomment-7698185111>
- [x] 1.5 File and link a backlog issue without a closing keyword. It lists the 39 remaining `wireRequestTimeout`
  uses in 14 files after this change and #986: `applied_sequence_integration_test.go:41`, `:193`;
  `authority_gate_integration_test.go:253`, `:299`, `:396`, `:444`, `:501`, `:551`;
  `batch_missing_integration_test.go:192`, `:245`; `commit_ambiguity_integration_test.go:109`, `:226`, `:364`
  (projection `Timeout` fields); `component_integration_test.go:175`; `damaged_detail_integration_test.go:34`, `:46`;
  `dataflow_integration_test.go:77`, `:96`, `:104`; `failed_start_callbacks_integration_test.go:178`, `:197`;
  `guard_generation_integration_test.go:142`; `query_integration_test.go:102`; `query_prefix_integration_test.go:59`,
  `:114`, `:157`, `:185`, `:238`, `:265`, `:308`; `query_verbs_integration_test.go:258`;
  `query_wire_contract_integration_test.go:64`, `:100`, `:118`, `:140`, `:161`;
  `structural_gate_wire_integration_test.go:50`, `:69`, `:111`. It lists the other broker request bounds under their
  own names or values: `coherenceRequestTimeout` (`cache_coherence_integration_test.go:29`, `:66`, `:78`),
  `nc.Request(..., 10*time.Second)` (`query_verbs_integration_test.go:118`), `graphmutation.NewClient(nc,
  5*time.Second)` (`registered_type_gate_integration_test.go:88`, `resident_stamp_integration_test.go:73`) and
  `graph.NewExactEntityReader(nc, 5*time.Second)` (`resident_stamp_integration_test.go:67`). Lines are recounted after
  merging `main`. Check: the issue's URL.

- Evidence for 1.5: <https://github.com/C360Studio/semengine/issues/998>, in `backlog`, lines recounted after merging
  `main`; since closed as a duplicate of #988, which carries the full list. Details:
  <https://github.com/C360Studio/semengine/pull/991#issuecomment-7698185111>
- [x] 1.6 After #986 merges, `main` is merged into this branch, `ownDeadlineRecord["processor/graph-ingest"]` is
  removed, and every count is checked again. Check: `TestNoOwnDeadlineInTests` and `task verify` on a clean tree.

- Evidence for 1.6: `main` `c1951a90` merged at `62226530`; the record line read 133 (the polls gone) and the 133
  sites matched the approved list; at `3d570e45` the entry is removed, `TestNoOwnDeadlineInTests` passes and `task
  verify` on a clean tree: `verify: ok`. Details:
  <https://github.com/C360Studio/semengine/pull/991#issuecomment-7698185111>

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.

- Evidence for 2.1: codex (gpt-6.3-astra, high) approves `5e21ac88`:
  <https://github.com/C360Studio/semengine/pull/991#issuecomment-7700650733>
- [x] 2.2 Archive: `openspec archive test-967-graph-ingest-deadlines` in one documents-only commit. Check:
  `task spec:check`.
