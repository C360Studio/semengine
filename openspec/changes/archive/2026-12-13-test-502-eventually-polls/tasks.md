# Tasks: test-502-eventually-polls

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  First judged No by codex (gpt-6.3-astra, high) at `sha256:86861de91e73`
  (<https://github.com/C360Studio/semengine/pull/986#issuecomment-7683533961>): a fifth real-clock caller of the
  consumer test's `eventually` helper was missed.
  Judged by codex (gpt-6.3-astra, high) at `sha256:1344abf39a0d`:
  <https://github.com/C360Studio/semengine/pull/986#issuecomment-7683612940>

## 1. The fix

- [x] 1.1 graph-ingest's 11 polls wait with `probe.Await` under `t.Context()`; `ownDeadlineRecord["processor/graph-ingest"]`
  falls by 11. Premises: `processor/graph-ingest/authority_gate_integration_test.go:201`, `:224`, `:339`;
  `dataflow_integration_test.go:54`, `:64`; `fact_lane_fence_integration_test.go:84`, `:89`;
  `keyed_ingest_integration_test.go:104`, `:259`; `poison_scoping_integration_test.go:63`;
  `readiness_integration_test.go:381`; `internal/harness/probe/await.go:21-47`. Each read uses the observation
  context and returns retryable read errors to `probe.Await`; `entityStreamConsumerState`
  (`fact_lane_fence_integration_test.go:121`), `entityStatesConsumerCount` (`poison_scoping_integration_test.go:28`)
  and `tryReadEnvelope` (`readiness_integration_test.go:46`) return their read errors instead of failing on them;
  assertions on malformed data stay. Check: one condition never met is shown to hang until `go test -timeout`; the
  package's integration tests pass; `TestNoOwnDeadlineInTests`; `task verify`.
- [x] 1.2 config's poll (`config/manager_identity_integration_test.go:512`) waits with `probe.Await` under
  `t.Context()`, its read returning retryable errors to `probe.Await`; `ownDeadlineRecord["config"]` 25 to 24.
  Check: the test passes; `TestNoOwnDeadlineInTests`; `task verify`.
- [x] 1.3 storagereport: all five real-clock consumer tests (`storage_report_consumer_test.go:289`, `:305`, `:402`,
  `:420`, `:466`) run in `synctest.Test` and wait with `synctest.Wait()`, asserting the expected watch and snapshot
  state in each. Every remaining caller of the `eventually` helper (`storage_report_consumer_test.go:332`, `:335`,
  `:343`, `:357`, `:364`; `storage_report_resync_test.go:37`, `:85`, `:120`, `:299`) is checked to run inside a
  bubble; then the helper's poll (`storage_report_consumer_test.go:187`) and the four direct bubble polls
  (`storage_report_test.go:835`, `:878`, `:936`; `storage_inventory_test.go:1100`) carry
  `// Own deadline: bubble clock, ...`; `ownDeadlineRecord["natsclient/storagereport"]` 6 to 1. Check: each of the
  five converted tests is shown able to fail; the package tests pass; `TestNoOwnDeadlineInTests`; `task verify`.
- [x] 1.4 A comment on #965 assigns it the held-handler `c.Close(endedContext(t))` sites in
  `natsclient/client_close_final_test.go`, naming each, and the requirement to make the client's 30 s drain fallback
  unreachable there; this pull request links it. Check: the comment's URL.

- Evidence for 1.1-1.4: the change is commit `2cd2487b`. `task verify` on a clean tree at `2cd2487b` (12 cores, load
  3.65 at start, 3.24 at end): `verify: ok`. `TestNoOwnDeadlineInTests` passes with the record at
  `processor/graph-ingest` 139, `config` 24, `natsclient/storagereport` 1; the five calls left are the marked
  bubble-clock polls. A never-met condition hangs until `go test -timeout` (the poll in `dataflow_integration_test.go`
  under a wrong `stale_sets`, panic at `-timeout 60s` inside `probe.Await`), each converted storage-report test is a
  `task mutate:check` detection, and every caller of the `eventually` helper is traced into a bubble:
  `notes/1.1.md`, `notes/1.3.md`. The #965 handover:
  <https://github.com/C360Studio/semengine/issues/965#issuecomment-7683633107>.
  Merging `main` after #985 (`8026ad94`) conflicted only on the record: `processor/graph-index` takes main's 5 and
  `processor/graph-ingest` is 133 (main's 144 less this change's 11); `TestNoOwnDeadlineInTests` passes there.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `f8cf082c` by codex (gpt-6.3-astra, high): <https://github.com/C360Studio/semengine/pull/986#issuecomment-7688448638>.
  Its one non-blocking NIT (a stale sentence in `tryReadEnvelope`'s doc comment) is filed as #992.
- [x] 2.2 Archive: `openspec archive test-502-eventually-polls` in one documents-only commit. Check:
  `task spec:check`.
