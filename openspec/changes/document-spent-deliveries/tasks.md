# Tasks: document-spent-deliveries

One documents-only PR. Gate: `task docs:check`, `task spec:check`, `task fmt:check`, `git diff --check`.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`. Judged by codex
  (gpt-6.3-astra, high) at `sha256:16b20d23202d`:
  <https://github.com/C360Studio/semengine/pull/1164#issuecomment-8097568680>

## 1. The documents

- [x] 1.1 `docs/contract.md` and `processor/graph-ingest/README.md` say what the proposal lists. Check: each sentence
  read against `processor/graph-ingest/keyed_ingest.go` and `natsclient/delivery_settlement.go`, and the statement on
  the server's count against the probe in `notes/probe.md`.
- [x] 1.2 The four gates above pass on a clean tree.

## 2. Review and archive

- [ ] 2.1 A reviewer approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive document-spent-deliveries` in one documents-only commit. Check: `task spec:check`.
