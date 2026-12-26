# Tasks: refuse-negative-replicas

One pull request. Premises are at `main` `c2e72891`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `config`: `unknownStreamValues` (`config/stream_drift.go:121`) also reports a negative `replicas`, and the
  first line of the error in `planStreams` (`config/stream_bounds.go:587`) becomes `invalid stream values:`. Check,
  seen to fail first: `-1` and `-2` are refused by `Validate` with the stream and the value, ordinary and archival,
  with and without a port that sets `replicas: 3`; `EnsureStreams` refuses before any JetStream call, and
  `createStream` refuses a declaration that skipped validation; one error lists it beside another bad value; omitted,
  `0`, `1` and `3` are accepted and create 1, 1, 1 and 3.
- [x] 1.2 `composition`: the offline check reports one `config_invalid` finding naming the stream and the value. Check:
  seen to fail before 1.1.
- [x] 1.3 The refusal and its boundary at zero shown able to fail with `task mutate:check`. Check: the verdicts in
  `notes/1.md`.
- [x] 1.4 `config/README.md` § Streams, `config/doc.go` § Streams, the `config` row of `docs/admission-ledger.yaml`.
  Check: `task docs:check`.
- [x] 1.5 `main` with #1160 merged in. Check: `git merge-base --is-ancestor` on its squash commit (`a547aebf`).
- [x] 1.6 Check: `task verify` passes on a clean tree (at `40a60306`; only this file changed after it).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1162#issuecomment-8098895098> (at `00a54866`).
- [x] 2.2 Archive: `openspec archive refuse-negative-replicas` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
