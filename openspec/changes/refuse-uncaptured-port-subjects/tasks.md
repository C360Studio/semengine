# Tasks: refuse-uncaptured-port-subjects

One pull request, #1158. Premises are at base `17bd6116`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `config/stream_bounds.go`: compare each configured JetStream port's subjects with its stream's declaration
  (`:243-248` and `:271-284` compare policy only today), and refuse in the one error (D1 to D7). Check: the unit tests in
  `design.md`, seen to fail first, among them both split declarations of D1 and the enumeration.
- [ ] 1.2 The integration test in `design.md`, with the split declaration. Check: it passes against the pinned server.
- [ ] 1.3 Each refusal and each acceptance shown able to fail with `task mutate:check`. Check: the verdicts in
  `notes/1.md`.
- [ ] 1.4 Docs: `config/README.md` § Streams, `config/doc.go`, the comment on `Subjects` in `component/port_jetstream.go`,
  and the `config` row of `docs/admission-ledger.yaml`. Check: `task docs:check`.
- [ ] 1.5 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive refuse-uncaptured-port-subjects` in one documents-only commit, syncing the spec
  delta. Check: `task spec:check`.
