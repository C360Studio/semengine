# Tasks: test-967-graph-ingest-deadlines

One PR. Gates per code task: `task verify` on a clean tree. Site lines are in `processor/graph-ingest` on `main` at
`8026ad94`.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 The 96 waits that reach a JetStream API call take `context.WithTimeout(t.Context(), time.Hour)`:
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
- [ ] 1.2 The 32 waits take the test's context: `component_integration_test.go:99`, `:121`, `component_test.go:658`,
  `health_integration_test.go:201`, `lifecycle_integration_test.go:142`, `:202`, `:262`, `:556`, `:587`,
  `stop_join_integration_test.go:54` (a `Stop`, under `t.Context()`); `lifecycle_owner_test.go:258`, `:303`,
  `stop_join_integration_test.go:96` (a `Stop`, under the test's hour context);
  `query_prefix_integration_test.go:125` (`t.Context()`: a mock bucket, an in-process handler); the helpers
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
- [ ] 1.3 The four kept deadlines carry `// Own deadline: <reason>` on the line above:
  `component_integration_test.go:115`, `lifecycle_integration_test.go:177`, `:576`, `stop_join_integration_test.go:82`.
  Check: `TestNoOwnDeadlineInTests` passes with `ownDeadlineRecord["processor/graph-ingest"]` at 11.
- [ ] 1.4 The owner-child proof (`test_owner_child_test.go`) runs each mode through `prochost.Start` and
  `TestHelperProcess`, in `test_owner_integration_test.go`; the parent waits with `p.Wait(t.Context())` and reads the
  helper's output through a new `(*prochost.Process).Output`, which returns the stdout and stderr of a helper that has
  exited.
  `graphIngestOwnerChildRequest`, its test, `TestGraphIngestOwnerChildFixture` and the 5 s `exec.CommandContext` go.
  Check: unmutated, each mode passes; with a mode no helper serves, the parent fails on the exit code; under an
  overlay whose fixture blocks without reading its context, the parent hangs until `go test -timeout` and the helper's
  PID, recorded on entry, exits after the parent is gone. `prochost`'s tests cover `Output` before and after exit.
- [ ] 1.5 A follow-up issue in `backlog` lists the duration-argument bounds left in place: the 44 uses of
  `wireRequestTimeout` in 16 files. Linked from this PR without a closing keyword. Check: the issue URL.
- [ ] 1.6 After #986 merges, `main` is merged into this branch, `ownDeadlineRecord["processor/graph-ingest"]` is
  removed, and every count is checked again. Check: `TestNoOwnDeadlineInTests` and `task verify` on a clean tree.
  Hold: #986 merges first

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-967-graph-ingest-deadlines` in one documents-only commit. Check:
  `task spec:check`.
