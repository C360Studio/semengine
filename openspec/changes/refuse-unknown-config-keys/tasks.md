# Tasks: refuse-unknown-config-keys

One pull request, #1106. Premises are at base `f14811fd`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `config`: the refusal, last in `loadRawJSONFromBytes` (`config/config.go:420`), as one function driven by a
  list of types, and the `Product` field on `Config` (D1, D2). Check, seen to fail first:
  `TestLoad_RefusesUndeclaredKeys` and `TestLoad_CarriesProductData`.
- [ ] 1.2 Tests that relied on the ignore: `TestLoad_AcceptsNamesOutsideTheLetterCaseRule` drops its two unknown-key rows
  (`config/load_test.go:377`), `TestLoader_Validation` drops `object_store` (`config/config_test.go:167`), and
  `TestConfigValidate_MigrationOverrideKeyAdmitsNothing` (`config/stream_bounds_test.go:200`) expects the refusal. Check:
  the unit and integration tests of `config` pass.
- [ ] 1.3 `config`: the stored `nats` check moves into `applyConfigKey` (`config/manager.go:841`) and runs every loader
  check; the error from Start names the repair (D3). Check, seen to fail first:
  `TestStoredUndeclaredNATSKeyFailsStart` and `TestUpdateConfigRefusesUndeclaredNATSKey`;
  `TestStoredNATSTokenFailsStart` still passes.
- [ ] 1.4 `composition/cli`: a row in `TestCLIExitCodes` (`composition/cli/main_test.go:244`). Check: seen to fail before
  1.1.
- [ ] 1.5 Each refusal shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [ ] 1.6 `config/README.md`, `config/doc.go` and the `config` row of `docs/admission-ledger.yaml` state the refusal,
  `product` (`null` means absent; the size and nesting limits count its contents), and how to repair a stored value. One
  sentence says that unknown keys inside `streams`, `archival_streams`, `security`, `components` and `model_registry` are
  still ignored; #1108 removes it. Check: `task docs:check`.
- [ ] 1.7 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive refuse-unknown-config-keys` in one documents-only commit, syncing the two spec
  deltas. Check: `task spec:check`.
