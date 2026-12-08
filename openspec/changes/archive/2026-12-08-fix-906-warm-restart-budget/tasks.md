# Tasks: fix-906-warm-restart-budget

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6-astra, high) at `sha256:2390b2bdc5b8`:
  <https://github.com/C360Studio/semengine/pull/907#issuecomment-7533409588>

## 1. The fix

- [x] 1.1 `cargoEntities`, `cargoManifestBytes` and `cargoBatch` in
  `internal/smoke/warm_restart_integration_test.go` become 4000, 32 KiB and 250, and the comment above them says the
  fault depends on bytes and the test's cost on the entity count. A `progress` helper writes each phase to stderr
  with the wall time, replacing the test's three `t.Logf` calls. Premises: `warm_restart_integration_test.go:18-40`,
  `:178-224`. Check: `go test -race -tags integration -run '^TestSmoke_WarmRestartOverALargeStore$' ./internal/smoke`
  passes; with `natsfixture.WithMaxPending` removed it fails on the slow-consumer count; the loaded whole-package
  pairs from the proposal are quoted in `notes/1.1.md`; `task verify`.
- Evidence for 1.1: the test passed (82.5 s) and failed on the slow-consumer count at the default `max_pending`, both
  quoted in `notes/1.1.md`; `task verify` passed on a clean tree at `e8b5a002` (`verify: ok`; `internal/smoke`
  205.3 s within `test:integration`).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `727866ae` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/907#issuecomment-7534633620>
- [x] 2.2 Archive: `openspec archive fix-906-warm-restart-budget` in one documents-only commit. Check:
  `task spec:check`.
