# Tasks: test-502-eventually-polls

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The fix

- [ ] 1.1 graph-ingest's 11 polls wait with `probe.Await` under `t.Context()`; `ownDeadlineRecord["processor/graph-ingest"]`
  falls by 11. Premises: `processor/graph-ingest/authority_gate_integration_test.go:201`, `:224`, `:339`;
  `dataflow_integration_test.go:54`, `:64`; `fact_lane_fence_integration_test.go:84`, `:89`;
  `keyed_ingest_integration_test.go:104`, `:259`; `poison_scoping_integration_test.go:63`;
  `readiness_integration_test.go:381`; `internal/harness/probe/await.go:21-47`. Check: one condition never met is
  shown to hang until `go test -timeout`; the package's integration tests pass; `TestNoOwnDeadlineInTests`;
  `task verify`.
- [ ] 1.2 config's poll (`config/manager_identity_integration_test.go:512`) waits with `probe.Await` under
  `t.Context()`; `ownDeadlineRecord["config"]` 25 to 24. Check: the test passes; `TestNoOwnDeadlineInTests`;
  `task verify`.
- [ ] 1.3 storagereport: the four real-clock consumer tests (`storage_report_consumer_test.go:289`, `:305`, `:402`,
  `:420`) run in `synctest` bubbles and wait with `synctest.Wait()`; the bubble-clock polls
  (`storage_report_test.go:835`, `:878`, `:936`; `storage_inventory_test.go:1100`; the `eventually` helper at
  `storage_report_consumer_test.go:185`) carry `// Own deadline: bubble clock, ...`;
  `ownDeadlineRecord["natsclient/storagereport"]` 6 to 1. Check: each converted test is shown able to fail (a
  dropped row or sync fails its assertion); the package tests pass; `TestNoOwnDeadlineInTests`; `task verify`.
- [ ] 1.4 The held-handler `Close` spelling is posted on #965 with its sites. Check: the comment's URL.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-502-eventually-polls` in one documents-only commit. Check:
  `task spec:check`.
