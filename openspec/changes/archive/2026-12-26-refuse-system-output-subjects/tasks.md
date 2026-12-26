# Tasks: refuse-system-output-subjects

One pull request, #1157. Premises are at base `17bd6116`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 1. The change

- [x] 1.1 `component/port_resolver.go`: refuse an output port with a subject that starts with `$` (D1 to D3). Check, seen
  to fail first: the `component` and `composition` tests in `design.md`.
- [x] 1.2 `service`: the test that a product component declaring such a port in Go is refused. Check: seen to fail
  before 1.1.
- [x] 1.3 The refusal, its direction and its prefix each shown able to fail with `task mutate:check`. Check: the verdicts
  in `notes/1.md`.
- [x] 1.4 Docs: the port sections of `component/README.md` and `config/README.md`, and the `component` row of
  `docs/admission-ledger.yaml`. Check: `task docs:check`.
- [x] 1.5 Check: `task verify` passes on a clean tree. Passed at `ff61f33d` (its `checks` and `integration` halves).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1157#issuecomment-8095848723>.
- [x] 2.2 Archive: `openspec archive refuse-system-output-subjects` in one documents-only commit, syncing the spec
  delta. Check: `task spec:check`.
