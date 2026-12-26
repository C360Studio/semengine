# Tasks: refuse-port-policy-mismatch

One pull request, #1129. Premises are at base `be825038`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Judged by codex (gpt-6.3-astra, high) at `sha256:f5f4562d83e8`:
  <https://github.com/C360Studio/semengine/pull/1129#issuecomment-8068740771>

## 1. The change

- [x] 1.1 `config`: `resolveStreamDeclarations` compares each port with the declaration that decides
  (`config/stream_bounds.go:237-239` drops the port's policy today), outputs then inputs, and `planStreams` refuses with
  one error (D1 to D7). Check, seen to fail first: the four `config` tests in `design.md`.
- [x] 1.2 `composition`: `TestPortPolicyMismatchRefused`. Check: seen to fail before 1.1.
- [x] 1.3 Each refusal shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.4 `config/README.md` § Streams (`:378`, `:390`): the entry decides, the five fields and what each is compared
  with, and both ways out when refused, with their limits (D7); `config/doc.go`, the field comments in
  `component/port_jetstream.go:11-17`, and the `config` row of `docs/admission-ledger.yaml`. Check: `task docs:check`.
- [x] 1.5 Check: `task verify` passes on a clean tree. Passed at `0e0ab9ef`.
- [x] 1.6 Review round 1: `parseDurationWithDays` (`config/config.go:574`) refuses a day count outside the range of a
  duration, so an age that wraps to the port's own is a mismatch. Check: the reviewer's two examples seen to fail first,
  the callers listed in `notes/1.6.md`, and `task verify` on a clean tree. Passed at `99b852e7`.
- [x] 1.7 Review round 2: `planStreams` refuses an archival stream's `max_age` that is not a duration, which 1.6 had made
  fail only when that stream was created. Check: the tests in `notes/1.7.md` seen to fail first, no value that boots at
  `2ea57aca` fails after a stream has changed, and `task verify` on a clean tree. Passed at `24152b9e`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. Approved at `ffb9bdaa`:
  <https://github.com/C360Studio/semengine/pull/1129#issuecomment-8072855999>
- [x] 2.2 Archive: `openspec archive refuse-port-policy-mismatch` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
