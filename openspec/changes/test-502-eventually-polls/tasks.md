# Tasks: test-502-eventually-polls

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  First judged No by codex (gpt-6.3-astra, high) at `sha256:86861de91e73`
  (<https://github.com/C360Studio/semengine/pull/986#issuecomment-7683533961>): a fifth real-clock caller of the
  consumer test's `eventually` helper was missed.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The fix

- [ ] 1.1 graph-ingest's 11 polls wait with `probe.Await` under `t.Context()`; `ownDeadlineRecord["processor/graph-ingest"]`
  falls by 11. Premises: `processor/graph-ingest/authority_gate_integration_test.go:201`, `:224`, `:339`;
  `dataflow_integration_test.go:54`, `:64`; `fact_lane_fence_integration_test.go:84`, `:89`;
  `keyed_ingest_integration_test.go:104`, `:259`; `poison_scoping_integration_test.go:63`;
  `readiness_integration_test.go:381`; `internal/harness/probe/await.go:21-47`. Each read uses the observation
  context and returns retryable read errors to `probe.Await`; `entityStreamConsumerState`
  (`fact_lane_fence_integration_test.go:121`), `entityStatesConsumerCount` (`poison_scoping_integration_test.go:28`)
  and `tryReadEnvelope` (`readiness_integration_test.go:46`) return their read errors instead of failing on them;
  assertions on malformed data stay. Check: one condition never met is shown to hang until `go test -timeout`; the
  package's integration tests pass; `TestNoOwnDeadlineInTests`; `task verify`.
- [ ] 1.2 config's poll (`config/manager_identity_integration_test.go:512`) waits with `probe.Await` under
  `t.Context()`, its read returning retryable errors to `probe.Await`; `ownDeadlineRecord["config"]` 25 to 24.
  Check: the test passes; `TestNoOwnDeadlineInTests`; `task verify`.
- [ ] 1.3 storagereport: all five real-clock consumer tests (`storage_report_consumer_test.go:289`, `:305`, `:402`,
  `:420`, `:466`) run in `synctest.Test` and wait with `synctest.Wait()`, asserting the expected watch and snapshot
  state in each. Every remaining caller of the `eventually` helper (`storage_report_consumer_test.go:332`, `:335`,
  `:343`, `:357`, `:364`; `storage_report_resync_test.go:37`, `:85`, `:120`, `:299`) is checked to run inside a
  bubble; then the helper's poll (`storage_report_consumer_test.go:187`) and the four direct bubble polls
  (`storage_report_test.go:835`, `:878`, `:936`; `storage_inventory_test.go:1100`) carry
  `// Own deadline: bubble clock, ...`; `ownDeadlineRecord["natsclient/storagereport"]` 6 to 1. Check: each of the
  five converted tests is shown able to fail; the package tests pass; `TestNoOwnDeadlineInTests`; `task verify`.
- [ ] 1.4 A comment on #965 assigns it the held-handler `c.Close(endedContext(t))` sites in
  `natsclient/client_close_final_test.go`, naming each, and the requirement to make the client's 30 s drain fallback
  unreachable there; this pull request links it. Check: the comment's URL.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-502-eventually-polls` in one documents-only commit. Check:
  `task spec:check`.
