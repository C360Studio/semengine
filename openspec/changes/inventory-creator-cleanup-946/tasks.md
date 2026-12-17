# Tasks: inventory-creator-cleanup-946

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 In `natsclient/storagereport/storage_inventory_integration_test.go`, add `defer closeClient(t, creator)` right
  after `creator` connects, and replace `require.NoError(t, creator.Close(ctx))` with `closeClient(t, creator)`.
  Check: with an assertion planted to fail after `creator.JetStream()`, and again with one planted just before the
  close, only the planted assertion fails: no connection is reported open and the package's next tests pass. The same
  first plant on `main` leaves one connection open and fails the next reset. Without a plant the package passes;
  `task verify` passes.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive inventory-creator-cleanup-946` in one documents-only commit. Check:
  `task spec:check`.
