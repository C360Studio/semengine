# Tasks: refuse-deadline-publish-subjects

One pull request, #1177. Premises are at `main` `321d46e7`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:fece897239a9`:
  <https://github.com/C360Studio/semengine/pull/1177#issuecomment-8101435806>

## 1. The change

- [x] 1.1 `processor/rule`: `checkPublishSubject` (`builtin.go:182`) refuses `rule-deadline.>`, built from
  `deadlineSubjectRoot`. Check, seen to fail first: `TestBuiltinCheck` and `TestLoadRefusesReservedSubject` (every action
  list) for a written subject, `TestPublishAction` for a filled one, `TestOutputsPublish` for a product's handler. The
  neighbours and a subject of each other engine stream stay accepted.
- [x] 1.2 Integration test `TestPublishNeverReplacesADeadline`: with a deadline pending, a second rule's template fills
  that timer's subject; the action fails, classified invalid, and the stream still holds the timer. Check: seen to fail
  before 1.1.
- [x] 1.3 The refusal shown able to fail at load and at send with `task mutate:check`. Check: the verdicts in
  `notes/1.md`.
- [x] 1.4 Docs: `processor/rule/docs/actions.md:145`, `docs/syntax.md:228`, `docs/deadlines.md`, `doc.go:34`, the
  `Outputs` comment (`outputs.go:23`), a `v0.1.0-alpha.24` section in `MIGRATION.md`, and the rule row of
  `docs/admission-ledger.yaml` (`:5620`). Check: `task docs:check`.
- [x] 1.5 Check: `task verify` passes on a clean tree. Passed at `574218e3`, run as its two groups, `checks` and
  `integration`, at the same time.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. Approved at `49b223f3`:
  <https://github.com/C360Studio/semengine/pull/1177#issuecomment-8102231720>
- [x] 2.2 Archive: `openspec archive refuse-deadline-publish-subjects` in one documents-only commit, syncing the spec
  delta. Check: `task spec:check`.
