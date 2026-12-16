# Tasks: boot-config-1018

One pull request. Premises are at base `de33178c`.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Judged by codex (gpt-6.3-astra, high) at `sha256:9b02def9a798`:
  <https://github.com/C360Studio/semengine/pull/1019#issuecomment-7749856612>

## 1. The change

- [x] 1.1 `BootConfig` on `service.Dependencies` (`service/dependencies.go:17`); `NewComponentManager` reads a copy of it
  instead of `service/component_manager.go:207-211` (D1). Check, seen to fail first: a stored edit made after the
  capture and before `ConfigureFromServices` does not reach the component's factory, reaches it with the field nil, and
  shows in the live manager both times; `/services` still reports a later change; an edit of the caller's value after
  composition changes nothing. The edit is made with `PutComponentToKV`, which changes the manager before it returns,
  so no test waits on the watcher.
- [x] 1.2 `NewMetrics` reads security from the field when it is set (`service/metrics.go:88-93`). Check, seen to fail
  first: with a TLS setting only `BootConfig` holds, the server shows that setting; with the field nil it does not.
- [x] 1.3 The refusals (D2, D3). Check, seen to fail first: the stem instead of the minted ID and another org, each with
  `deps.Platform` set and empty; a component without a factory name; malformed component settings. Each returns an
  error naming the cause with no factory run. `task mutate:check` detects the validation and
  the checked copy being dropped. The platform check's tests need the integration tag, which that command does not pass,
  so dropping it was run by hand with Go's `-overlay` (`notes/1.md`).
- [x] 1.4 `internal/smoke/stack_integration_test.go:319` passes `BootConfig: effective` (D4). Check: the smoke tests pass.
- [x] 1.5 `docs/boot.md` (steps 3, 4 and 8, the table of skipped steps), `service/README.md`, `service/doc.go` and the
  `service` row of `docs/admission-ledger.yaml`. Check: `task docs:check`; `task verify` on a clean tree.
- [x] 1.6 Review round 1 (<https://github.com/C360Studio/semengine/pull/1019#issuecomment-7752369620>): `docs/boot.md`
  says which file snapshots the platform check lets through and limits the pending-setting example to an enabled service;
  task 1.3 names which checks the manual overlay runs cover. Check: `task docs:check`.
- [x] 1.7 Review rounds 1 to 3 asked for exact numbers in the copied model endpoint options. The judge ruled to cut that
  handling (<https://github.com/C360Studio/semengine/pull/1019#issuecomment-7753901268>): the copy is plain
  `json.Marshal` and `json.Unmarshal`, and #1022 tracks the rounding. Check: the tests of 1.1 to 1.3 pass, and
  `task verify` passes on a clean tree.

- Evidence: `notes/1.md`; `task verify` passed on a clean tree at `3cfa4127`.

## 2. Review and archive

- [x] 2.1 `main` with PR #1015 is merged into this branch, then another agent's review approves the head. Check: the
  record's URL. Approved by codex (gpt-6.3-astra, high) at `e0d91b40`:
  <https://github.com/C360Studio/semengine/pull/1019#issuecomment-7754466291>
- [x] 2.2 Archive: `openspec archive boot-config-1018` in one documents-only commit, syncing the `service-lifecycle`
  delta. Check: `task spec:check`.
