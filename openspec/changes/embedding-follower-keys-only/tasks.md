# Tasks: embedding-follower-keys-only

One pull request, #1217 (`Closes #750`). Premises are at base `3fbc6eb3`. No task changes a gate file.

## 1. Approval

- [ ] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. The change

- [ ] 2.1 Measure a restart over a large store with every whole-bucket reader composed, graph-embedding included with
  text to embed and vectors stored, on the unchanged code and on 2.2's: for each watch the most bytes nats.go queued and
  the messages it dropped, and for the connection the most bytes the server held. This is a large-store load: run it
  only when no other measurement runs on the machine. Check: `notes/2.1.md` holds the numbers and the script. Stop and
  hand off if graph-lexical, graph-clustering, graph-index-spatial or graph-index-temporal dropped a message, or the
  server held more than 40 MB for each reader.
- [ ] 2.2 graph-embedding sets `KeysOnly` (`processor/graph-embedding/component.go:320`) and counts its input in
  `reconcileLocked` (`hop1.go:73`) instead of `deliver` (`hop1.go:34`). Tests, the first two seen to fail first:
  `TestWatchCarriesKeysOnly` (the server lists one consumer on `KV_ENTITY_STATES`, headers only),
  `TestDataFlowCountsEachEntityRead` (deletes count none, merged writes once) and `TestDataFlowCountsReplayedBytes`.
  `TestRecreatedRevisionWaitsForWorker` waits on the input count of a delivery (`hop1_integration_test.go:588-612`) and
  must wait on the delivered revision instead. Check: the package's integration tests, and `task mutate:check` on the
  field and on the count, recorded in `notes/2.2.md`.
- [ ] 2.3 The sentences this makes false: `DataFlow`'s doc comment and `deliver`'s in `processor/graph-embedding`, its
  `README.md:145`, and its admission-ledger row. Check: `task docs:check`, `task ledger:diff`.
- [ ] 2.4 `docs/boot.md:77-89`: every reader by name, the rule of D4, the figures of 2.1, and 134 MB for the test's
  store. Check: `task docs:check`; the list matches `inventory.md` § 1.
- [ ] 2.5 The pull request body carries the release note on the input count. Check: the body.

## 3. Close

- [ ] 3.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [ ] 3.2 Archive the change and sync the spec, after the approving review record. Check: `task spec:check`.
