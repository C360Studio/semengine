# Tasks: fix-906-warm-restart-budget

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The fix

- [ ] 1.1 `cargoEntities`, `cargoManifestBytes` and `cargoBatch` in
  `internal/smoke/warm_restart_integration_test.go` become 4000, 32 KiB and 250, and the comment above them says the
  fault depends on bytes and the test's cost on the entity count. A `progress` helper writes each phase to stderr
  with the wall time, replacing the test's three `t.Logf` calls. Premises: `warm_restart_integration_test.go:18-40`,
  `:178-224`. Check: `go test -race -tags integration -run '^TestSmoke_WarmRestartOverALargeStore$' ./internal/smoke`
  passes; with `natsfixture.WithMaxPending` removed it fails on the slow-consumer count; the loaded whole-package
  pairs from the proposal are quoted in `notes/1.1.md`; `task verify`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive fix-906-warm-restart-budget` in one documents-only commit. Check:
  `task spec:check`.
