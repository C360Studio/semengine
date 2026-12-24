# Tasks: key-stored-rules-by-pack

One pull request, #1107. Premises are at base `c9e50318`; the code cited is the same at `f14811fd`. No task changes a
gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `config`: `NewKeyFamily` takes a prefix of several tokens (`config/key_family.go:93`), and the configuration
  manager compares the prefix's first token with its own keys (`config/manager.go:160`) (D3). Check, seen to fail first:
  `TestNewKeyFamilyPrefix`, `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys`,
  `TestNestedKeyFamiliesAreSeparate`.
- [ ] 1.2 `config`: `KeyFamily.ParentNames` (D4). Check, seen to fail first: `TestKeyFamilyParentNames`.
- [ ] 1.3 `processor/rule`: `NewConfigManager(packID, logger)`, the key `rules.<pack_id>.<id>`, and `Start` binding the
  processor of its pack (`processor/rule/config_manager.go:21,63,113`) (D1, D2, D5). The `shortcut:` line at `:38` goes.
  Check, seen to fail first: `TestNewConfigManagerTakesEveryPackID`, `TestConfigManagerRefusesAmbiguousSelection`,
  `TestConfigManagersKeepPacksApart`.
- [ ] 1.4 `processor/rule`: `Start` refuses a bucket holding `rules.<id>` keys (D4). Check, seen to fail first:
  `TestConfigManagerRefusesRulesWithoutAPack`.
- [ ] 1.5 The new refusals and the pack in the key are shown able to fail with `task mutate:check`. Check: the verdicts
  in `notes/1.md`.
- [ ] 1.6 Documents: every current statement of `rules.<id>` or of one reloading pack per deployment in
  `processor/rule/` (`doc.go`, `README.md`, `MIGRATION.md`, `docs/configuration.md`, `docs/examples.md`,
  `docs/operations.md`), `config/README.md`, `config/doc.go`, `docs/boot.md`, `docs/contract.md`,
  `docs/repository-map.md`, ADR-094's port note and the `config` and `processor/rule` ledger rows; and in Go text,
  `processor/rule/definition.go:95`, `processor/rule/load.go:69,89`, `config/manager.go:206,1304` and
  `graph/kvcatalog/kvcatalog.go:136,152`. `MIGRATION.md` gives the steps of the design's Migration Plan, rollback
  included. `docs/boot.md` says to pass the pack ID as a constant. `configuration.md` § "The product side is pending" is
  corrected: semteams and semboids have both moved. Check: `task docs:check`, and a search for `rules\.<id>` finds only
  text about the old layout.
- [ ] 1.7 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive key-stored-rules-by-pack` in one documents-only commit, syncing the three spec
  deltas and `rule-config`'s Purpose, which names `rules.<id>`. Check: `task spec:check`.
