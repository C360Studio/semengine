# Tasks: refuse-unparseable-max-age

One pull request. Premises are at `main` `e9f769f3`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 #1129 has merged (`e9f769f3`) and `main` is merged into this branch; every premise was checked again there and
  the proposal revised. Check: the table in `notes/consumers.md`.
- [x] 1.2 `config`: `unknownStreamValues` (`config/stream_drift.go:120`) also reports what `unparseableMaxAge` (`:134`)
  returns, for every stream; the first line of the error in `planStreams` (`config/stream_bounds.go:502`) names the age
  too, and its archival pass (`:514-530`) goes, keeping the exemption it sets on each declaration. Check, seen to fail
  first: an ordinary stream with `soon`, `106752d` and one space is refused by `Validate` with its value, does not match
  `ErrStreamBoundsUndeclared`, and is refused by `EnsureStreams` before any JetStream call; the same with a port that
  sets `retention_days`, ordinary and archival; one error lists a bad age beside an unknown `retention`. An
  ordinary stream with no age, `0s` or `-5h` and no such port still matches `ErrStreamBoundsUndeclared`.
- [x] 1.3 Tests whose expected error changes: `unparseable max_age is not a declaration` (`config/stream_bounds_test.go`)
  and, in `config/port_policy_test.go`, the out-of-range ages on an output port, an input port, at `EnsureStreams` and on
  a stream with no port, and the first line that `an entry's unknown value is reported by its own error alone` expects.
  Each still proves a refusal. `TestArchivalStream_UnparseableAgeIsRefusedBeforeAnyJetStreamCall` passes unchanged.
  Check: `go test ./config`.
- [x] 1.4 `composition`: the offline check reports `config_invalid` naming the stream and the value for an ordinary
  stream. Check: seen to fail before 1.2; `TestArchivalAgeRefused` passes unchanged.
- [x] 1.5 The refusal shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.6 `config/README.md` § Streams, `config/doc.go` § Streams, the `config` row of `docs/admission-ledger.yaml`.
  Check: `task docs:check`.
- [x] 1.7 Check: `task verify` passes on a clean tree (at `ccf337f0`; only this file changed after it).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1136#issuecomment-8076865879> (at `01f41a24`).
- [x] 2.2 Archive: `openspec archive refuse-unparseable-max-age` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
