# Tasks: wait-between-ingest-retries

One pull request, #1132. Premises are at base `be825038`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 1. The change

- [x] 1.1 `processor/graph-ingest/keyed_ingest.go` and `consume.go`: the wait by delivery count, and none on the last
  delivery (D1, D2). Check, seen to fail first: the unit table and the retried-failure cases in the design.
- [x] 1.2 The stop and panic paths stay immediate (D3). Check: the tests of the two stop paths tell a plain Nak from a
  delayed one; the lane's own panic path (`OnPanic` in `buildIngestPool`), which this change does not touch, is checked
  by reading it and has no test.
- [x] 1.3 Integration test: storage gone at the first delivery and back before the second; the input is applied and not
  parked. Check: it fails on the base commit.
- [x] 1.4 Each new assertion shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.5 `docs/contract.md` ("Delivery and parked input"), the graph-ingest README (the waits, `max_deliver`,
  `max_ack_pending`, late inputs) and the ledger row. Check: `task docs:check`, `task ledger:diff`.
- [x] 1.6 The pull request body carries the release note. Check: the body.
- [x] 1.7 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. Approved at `f1fddb0a`:
  <https://github.com/C360Studio/semengine/pull/1132#issuecomment-8074476258>
- [x] 2.2 Archive: `openspec archive wait-between-ingest-retries` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
