# Tasks: warn-missing-responder-911

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  First ruling, No at `sha256:3f2cebaaf8f3`, replaced the registration function with one composition check:
  <https://github.com/C360Studio/semengine/pull/1027#issuecomment-7770206821>
  Judged by codex (gpt-6.3-astra, high) at `sha256:83fbd9596160`:
  <https://github.com/C360Studio/semengine/pull/1027#issuecomment-7770340473>

## 1. The change

- [x] 1.1 Tests first in `composition`, over the real factories: the 64-case `TestValidateReportsMissingResponder`;
  `TestValidateMissingResponderEdges` (keys absent, keys null, responder disabled, responder refused, responder
  renamed); `TestEveryGraphQueryEnableKeyIsChecked`; `TestAnalyzeConfiguredWhenTheGraphCannotBeBuilt`; and the new type
  in `TestValidateFindingsVocabularyIsClosed` (`composition/validate_test.go:39`). Check: they fail without the check.
  Evidence: with `AnalyzeConfigured` returning `Analyze`'s result, all six tests failed; of the 64 combinations, the 37
  with a true key and no component failed and the other 27 passed.
- [x] 1.2 `TypeMissingResponder` and its severity (`composition/findings.go:46`, `:78`), `AnalyzeConfigured` with its
  private three-boolean struct, and `Validate`'s call (`composition/validate.go:68`). Check: the tests of 1.1 pass;
  `task mutate:check` detects the severity changed to error, the presence check reading the configuration map instead
  of the declarations, and the second finalize dropped.
  Evidence: `go test ./composition/...` passes; `task mutate:check` gave the verdict detection for all three.
- [x] 1.3 The boot call (`service/component_manager.go:429`) and `TestBootWarnsOfMissingResponder` in
  `service/component_manager_boot_findings_integration_test.go`, which compares the kept warnings with `Validate`'s for
  the same configuration. Check: it fails with the call left as `Analyze`, and passes with it changed.
  Evidence: both seen, the first through a build overlay. With the severity changed to error, boot is refused and the
  test fails.
- [x] 1.4 Documents: `composition/doc.go`; `service/doc.go` and `service/README.md`, which name `Analyze` as the boot
  check; the three keys in `processor/graph-query/README.md` and `MIGRATION.md`; the `composition` row of
  `docs/admission-ledger.yaml`. Check: `task docs:check`.
- [x] 1.5 Merge `origin/main` once #1007, #1024 and #1023 are in, then `task verify` on a clean tree. Check: it passes.
  Evidence: `main` at `44db6b69` merged as `9529de86`; `task verify` passed there on a clean tree.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  APPROVE at `5c23e55f` by codex (gpt-6.3-astra, high), no findings:
  <https://github.com/C360Studio/semengine/pull/1027#issuecomment-7774922052>
- [x] 2.2 Archive: `openspec archive warn-missing-responder-911` in one documents-only commit, with the count of finding
  types in the `composition-validation` Purpose, which says fifteen, set to seventeen. Check: `task spec:check`.
