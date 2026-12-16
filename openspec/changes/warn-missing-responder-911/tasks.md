# Tasks: warn-missing-responder-911

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 Tests first for `component`: `TestDeclarationCarriesEnabledResponders` and
  `TestEnabledRespondersErrorRefusesTheInstance`. Then `EnabledResponder`, the two fields, and `declare`,
  `prepareComponent` and `cloneComponentDeclaration` (`component/registry.go:311`, `:192`, `:708`). Check: the tests pass,
  and `task mutate:check` detects the copy onto the admitted declaration being dropped and the clone being dropped.
- [ ] 1.2 graph-query: one list of key, responder and value behind `enableKey` (`processor/graph-query/query.go:158`) and
  the registration's function. Check: `TestConfigEnableKeys` and `TestDerivedIndexVerbsRefuseWhenNotEnabled` still pass.
- [ ] 1.3 Tests first for `composition`: the 64-case `TestValidateReportsMissingResponder` over the real factories,
  `TestValidateReportsDisabledResponder`, `TestAnalyzeReportsMissingResponderWhenTheGraphCannotBeBuilt`, and the new type
  in `TestValidateFindingsVocabularyIsClosed` (`composition/validate_test.go:39`). Then `TypeMissingResponder`, its severity
  and the check beside `requestConflictFindings` (`composition/analyze.go:41`). Check: the tests fail without the check
  and pass with it; `task mutate:check` detects the severity changed to error.
- [ ] 1.4 `TestBootWarnsOfMissingResponder` in `service/component_manager_boot_findings_integration_test.go`. Check: it
  passes, and fails with the severity changed to error.
- [ ] 1.5 Documents: `composition/doc.go`; the `embedding_enabled`, `spatial_enabled` and `temporal_enabled` text in
  `processor/graph-query/README.md` and `MIGRATION.md`; the three rows of `docs/admission-ledger.yaml`; the count of
  finding types in the `composition-validation` spec's Purpose, which says fifteen and will be seventeen. Check:
  `task docs:check`, `task spec:check`.
- [ ] 1.6 Merge `origin/main` once #1007, #1024 and #1023 are in, then `task verify` on a clean tree. Check: it passes.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive warn-missing-responder-911` in one documents-only commit. Check: `task spec:check`.
