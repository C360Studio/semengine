# Tasks: remove-safe-unmarshal-1096

One pull request, #1103. Premises are at base `c9e50318`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `processor/rule/config.go:104` calls `component.DecodeConfig`, and the `checkExactKeys` call at `:120` goes with
  `configKeys` (`:72`), its only reader. The duplicate-key and null checks stay. Check, seen to fail first:
  `TestConfigRefusesKeyInAnotherCase` in `processor/rule` requires construction and port declaration to refuse `PACK_ID`
  naming both spellings; today the error names one. `TestConfigRefusesUnknownKeys` and `TestDeclarePortsMatchesConstruction`
  still pass, and `FuzzDeclarePorts` explores for one minute with no failure.
- [x] 1.2 Delete `SafeUnmarshal` (`component/validation.go:177-222`) and `Validatable` (`:266-269`), their tests and test
  types in `component/validation_test.go`, and the `DecodeConfig` comment's sentence on `SafeUnmarshal`. `TestDecodeConfig`
  gains the case only the deleted tests held: a nil or non-pointer target with an empty configuration. Check:
  `task build`, `go test ./component/`.
- [x] 1.3 The nine `Validate` comments that name `component.Validatable` say what the method does. Check:
  `git grep -nE 'SafeUnmarshal|component\.Validatable' -- '*.go'` prints nothing.
- [x] 1.4 The new rule test and the added `TestDecodeConfig` case shown able to fail with `task mutate:check`. Check: the
  verdicts, posted on the pull request.
  Evidence: <https://github.com/C360Studio/semengine/pull/1103#issuecomment-8034430808>

## 2. Records

- [x] 2.1 `component/README.md` § Decoding a configuration describes `DecodeConfig` alone. The `component` and
  `processor/rule` rows of `docs/admission-ledger.yaml` record the change. Check: `task docs:check`, `task verify`.
- [x] 2.2 The pull request body lists both removed symbols and the replacement, for the upgrade page.

## 3. Verify

- [x] 3.1 `task verify` passes on a clean tree at the last code-changing commit.

## 4. Review and archive

- [x] 4.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1103#issuecomment-8039312399>, round 2, at `ff31c32c`.
- [x] 4.2 Round 1 (<https://github.com/C360Studio/semengine/pull/1103#issuecomment-8038079530>) asked for one change:
  `resolveConfig` in `processor/rule/config.go` runs `component.ValidateFactoryConfig` before it decodes, so a direct
  call of `rule.DeclarePorts` refuses what the registry refuses. Check: the two cases added to
  `TestDeclarePortsMatchesConstruction` and the two seeds added to `FuzzDeclarePorts`; what failed before the fix, and
  the mutation and fuzz results, are in [notes/4.2.md](notes/4.2.md).
- [x] 4.3 Archive with the spec delta applied, in one documents-only commit. Check: `task spec:check`.
