# Tasks: fix-947-reset-purge

One PR. Gates per code task: `task verify` on a clean tree. The test is seen to fail before the fix.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The fix

- [ ] 1.1 Test first: `TestSharedServerAndReset` in `internal/harness/natsfixture/shared_integration_test.go` gains
  the subtest "deleted stream files still being removed", which publishes to the file stream `LEFTOVER`, makes a
  non-empty `.LEFTOVER` directory in the shared container, resets, recreates `LEFTOVER` and expects
  `ErrMsgNotFound`. Premises: `shared.go:126-131` (delete without purge), `shared_integration_test.go:191-246` (the
  "fixed names in turn" subtest it follows). Check: the assertion seen to fail on the base, quoted in
  `notes/1.1-1.2.md`.
- [ ] 1.2 `Shared.Reset` purges each stream before deleting it and fails the test when the purge fails; the comment
  says why. `docs/test-infrastructure.md` and `docs/repository-map.md` say the reset purges, then deletes. Check: the
  test passes; the same test against `shared.go` without the purge (a Go build overlay, since `task mutate:check` runs
  no integration test) fails at `shared_integration_test.go:310`; `go test -race -tags=integration -count=1
  -shuffle=1796936408318091905 ./config` passes; `task verify`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive fix-947-reset-purge` in one documents-only commit, syncing the `nats-fixture`
  delta. Check: `task spec:check`.
