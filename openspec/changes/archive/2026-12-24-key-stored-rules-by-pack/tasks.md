# Tasks: key-stored-rules-by-pack

One pull request, #1107. Premises are at base `c9e50318`; the code cited is the same at `f14811fd`. No task changes a
gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 1. The change

- [x] 1.1 `config`: `NewKeyFamily` takes a prefix of several tokens (`config/key_family.go:93`), and the configuration
  manager compares the prefix's first token with its own keys (`config/manager.go:160`) (D3). Check, seen to fail first:
  `TestNewKeyFamilyPrefix`, `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys`,
  `TestNestedKeyFamiliesAreSeparate`.
- [x] 1.2 `config`: `KeyFamily.ParentNames` (D4). Check, seen to fail first: `TestKeyFamilyParentNames`.
- [x] 1.3 `processor/rule`: `NewConfigManager(packID, logger)`, the key `rules.<pack_id>.<id>`, and `Start` binding the
  processor of its pack (`processor/rule/config_manager.go:21,63,113`) (D1, D2, D5). The `shortcut:` line at `:38` goes.
  Check, seen to fail first: `TestNewConfigManagerTakesEveryPackID`, `TestConfigManagerRefusesAmbiguousSelection`,
  `TestConfigManagersKeepPacksApart`.
- [x] 1.4 `processor/rule`: `Start` refuses a bucket holding `rules.<id>` keys (D4). Check, seen to fail first:
  `TestConfigManagerRefusesRulesWithoutAPack`.
- [x] 1.5 The new refusals and the pack in the key are shown able to fail with `task mutate:check`. Check: the verdicts
  in `notes/1.md`.
- [x] 1.6 Documents: every current statement of `rules.<id>` or of one reloading pack per deployment in
  `processor/rule/` (`doc.go`, `README.md`, `MIGRATION.md`, `docs/configuration.md`, `docs/examples.md`,
  `docs/operations.md`), `config/README.md`, `config/doc.go`, `docs/boot.md`, `docs/contract.md`,
  `docs/repository-map.md`, ADR-094's port note and the `config` and `processor/rule` ledger rows; and in Go text,
  `processor/rule/definition.go:95`, `processor/rule/load.go:69,89`, `config/manager.go:206,1304` and
  `graph/kvcatalog/kvcatalog.go:136,152`. `MIGRATION.md` gives the steps of the design's Migration Plan, rollback
  included. `docs/boot.md` says to pass the pack ID as a constant. `configuration.md` § "The product side is pending" is
  corrected: semteams and semboids have both moved. Check: `task docs:check`, and a search for `rules\.<id>` finds only
  text about the old layout.
- [x] 1.7 Check: `task verify` passes on a clean tree.
- [x] 1.8 Review round 1. `NewKeyFamily` refuses a prefix over 511 bytes or 63 tokens, so its watch filter is always valid
  (D3). `MIGRATION.md`: each command of the move runs only if the one before it succeeded, forward and back. Check, seen
  to fail first: `TestNewKeyFamilyPrefix`; also `TestKeyFamilyLongestMember`, and the runs of the move in `notes/1.md`.
- [x] 1.9 Review round 2. `MIGRATION.md`: the move saves each rule under fixed file names in a directory of its own, never
  under the key, and the rollback lists its keys. The warning of `Names` no longer says that the watch never delivers the
  key. Check: the published commands run with four kinds of ID (`notes/1.md`), and `TestKeyFamilyLongestMember` for the
  warning.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check:
  <https://github.com/C360Studio/semengine/pull/1107#issuecomment-8050304112>.
- [x] 2.2 Archive: `openspec archive key-stored-rules-by-pack` in one documents-only commit, syncing the three spec
  deltas and `rule-config`'s Purpose, which names `rules.<id>`. Check: `task spec:check`.
