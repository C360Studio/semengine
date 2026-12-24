# Tasks: refuse-undeclared-entry-keys

One pull request, #1111. Premises are at `9a7a10f0`, the head of #1106. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 Merge `main` once #1106 is in it, and confirm the premises. Hold: #1106 merges first
- [ ] 1.2 `config`: the fourteen types join `closedTypes` (`config/config.go:764`) (D1). Check, seen to fail first: the
  new rows of `TestLoad_RefusesUndeclaredKeys`, and `TestClosedTypesCoverConfig`; `TestLoad_LeavesFreeFormValuesUnchecked`
  shown able to fail by a mutant.
- [ ] 1.3 `config`: the stored check covers `components.<name>` and `model_registry` (`config/manager.go:841`), and the
  repair text covers every stored value (`:1617`) (D2, D3). Check, seen to fail first:
  `TestStoredUndeclaredKeyFailsStart` and `TestUpdateConfigRefusesUndeclaredKey`.
- [ ] 1.4 Each refusal shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [ ] 1.5 `config/README.md`, `config/doc.go` and the `config` row of `docs/admission-ledger.yaml` state the refusal, what
  stays unchecked and the repair; the sentences saying these sections ignore unknown keys go. Check: `task docs:check`.
- [ ] 1.6 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive refuse-undeclared-entry-keys` in one documents-only commit, syncing the two spec
  deltas. Check: `task spec:check`.
