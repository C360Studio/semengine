# Tasks: refuse-archival-fixed-stream

One pull request. Premises are at `main` `c2e72891`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `config`: `validateExceptionDeclarations` (`config/stream_bounds.go:666`) refuses an entry that names a
  fixed framework stream, before it checks `owner` and `reason`, with the sentence `resolveStreamDeclarations`
  (`:193`) gives a `streams` entry; both use one function. Check, seen to fail first: `Validate` and `EnsureStreams`
  (with no NATS client) refuse a complete entry and an empty one with `errFixedFrameworkStreamCollision` and that
  sentence; an archival entry for `LOGS` is still accepted.
- [x] 1.2 `composition`: the offline check reports one `config_invalid` finding naming the stream. Check: seen to fail
  before 1.1.
- [x] 1.3 The refusal and its place before the `owner` and `reason` check shown able to fail with `task mutate:check`.
  Check: the verdicts in `notes/1.md`.
- [x] 1.4 `config/README.md` § Streams, `config/doc.go` § Streams, the `config` and `config/stream_bounds.go` rows of
  `docs/admission-ledger.yaml`. Check: `task docs:check`.
- [x] 1.5 Check: `task verify` passes on a clean tree (at `3fd4ed6a`; only this file changed after it).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1160#issuecomment-8098051783> (at `0d7b7b64`).
- [x] 2.2 Archive: `openspec archive refuse-archival-fixed-stream` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
