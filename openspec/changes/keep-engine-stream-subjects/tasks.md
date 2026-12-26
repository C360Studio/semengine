# Tasks: keep-engine-stream-subjects

One pull request. Premises are at `main` `321d46e7`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `resolveStreamDeclarations` (`config/stream_bounds.go:200`): an entry without subjects for a stream the engine
  declares takes the engine's subjects. Check, seen to fail first: for each of the five streams, an omitted, `null` and
  empty list resolve to the engine's subjects with the entry's bounds, and a listed one is kept; a port on `logs.x`
  passes beside a `LOGS` entry without subjects and one on `LOGS` is refused; on a real server a `LOGS` stream left with
  the subject `LOGS` is set back to `logs.>` and stores a publish on `logs.INFO.x`.
- [ ] 1.2 `reconcileStreamConfig` (`config/stream_drift.go:218`): no declared subjects are compared as the stream's name,
  unless the live stream has none. Check, seen to fail first: a second `EnsureStreams` logs no difference for an ordinary
  entry without subjects. Checks that pass before and after: a live stream on `work.>` is set to its own name, and a
  sourced and a mirrored stream keep an empty list on a real server.
- [ ] 1.3 Each new branch shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [ ] 1.4 `config/README.md` § Streams, `config/doc.go` § Streams, the `StreamConfig` comment (`config/streams.go:27`),
  the `config` row of `docs/admission-ledger.yaml`. Check: `task docs:check`.
- [ ] 1.5 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive keep-engine-stream-subjects` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
