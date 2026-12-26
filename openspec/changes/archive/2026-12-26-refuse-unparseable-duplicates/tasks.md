# Tasks: refuse-unparseable-duplicates

One pull request. Premises are at `main` `c2e72891`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `main` with #1160 and #1162 merged in, and every premise checked again there. Check:
  `git merge-base --is-ancestor` on both squash commits.
- [x] 1.2 `config`: `unknownStreamValues` (`config/stream_drift.go:121`) also reports a nonempty `duplicates` that
  `parseDurationWithDays` refuses, and `buildStreamConfig` (`config/streams.go:399`) loses the fallback and its warning.
  Check, seen to fail first: `soon`, `106752d` and one space are refused by `Validate` with the stream and the value,
  ordinary and archival; `EnsureStreams` refuses before any JetStream call, and `createStream` refuses a declaration that
  skipped validation; one error lists it beside a bad `max_age`; omitted, `0s`, `30m` and `7d` are accepted.
- [x] 1.3 Tests that expect the fallback now expect the refusal: `a duplicates window falls back to the server default`
  (`config/port_policy_test.go:339`) and `TestCreateStream_DuplicatesWindow_InvalidFallsBackToDefault`
  (`config/streams_duplicates_integration_test.go:110`). Check: `go test ./config`, with and without `-tags integration`.
- [x] 1.4 `composition`: the offline check reports one `config_invalid` finding naming the stream and the value. Check:
  seen to fail before 1.2.
- [x] 1.5 The refusal shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.6 `config/README.md` § Streams, `config/doc.go` § Streams, the `config` row of `docs/admission-ledger.yaml`.
  Check: `task docs:check`.
- [x] 1.7 Check: `task verify` passes on a clean tree (at `947a3d54`; only this file changed after it).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1163#issuecomment-8099857841> (at `f7da676b`).
- [x] 2.2 Archive: `openspec archive refuse-unparseable-duplicates` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
