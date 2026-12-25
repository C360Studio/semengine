# Tasks: refuse-unparseable-max-age

One pull request. Premises are at #1129's head `8397ef14`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 #1129 has merged and `main` is merged into this branch; every premise below is checked again there.
  Hold: #1129 merges
- [ ] 1.2 `config`: `unknownStreamValues` (`config/stream_drift.go:120`) also reports a nonempty `max_age` that
  `parseDurationWithDays` refuses, so `planStreams` (`config/stream_bounds.go:494`) lists it before port mismatches and
  missing bounds. The first line of that error names the age too. Check, seen to fail first: an archival stream with
  `soon`, `106752d` and a value of only spaces is refused by `Validate`, and by `EnsureStreams` before any JetStream
  call; an archival stream with no age, `7d`, `0s` or `-5h` is accepted.
- [ ] 1.3 Tests whose expected error changes, because the age is now reported by its own error: `unparseable max_age is
  not a declaration` (`config/stream_bounds_test.go:133`), and in `config/port_policy_test.go` the out-of-range ages on
  an output port, an input port, at `EnsureStreams` and on a stream with no port. Each still proves a refusal. Check:
  `go test ./config`.
- [ ] 1.4 `composition`: the offline check reports `config_invalid` naming the stream and the value for an archival
  stream. Check: seen to fail before 1.2.
- [ ] 1.5 The refusal shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [ ] 1.6 `config/README.md` § Streams, `config/doc.go` § Streams, the `config` row of `docs/admission-ledger.yaml`.
  Check: `task docs:check`.
- [ ] 1.7 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive refuse-unparseable-max-age` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
