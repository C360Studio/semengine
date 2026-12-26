# Tasks: refuse-reserved-publish-subjects

One pull request, #1154. Premises are at base `17bd6116`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Judged by codex (gpt-6.3-astra, high) at `sha256:5aefdabcef4a`:
  <https://github.com/C360Studio/semengine/pull/1154#issuecomment-8092450141>

## 1. The change

- [x] 1.1 `processor/rule`: one check of a publish subject, called at load (`builtin.go:90`) and at send
  (`outputs.go:80`), replaces the `user.response.>` one (D1 to D5). Check, seen to fail first: the load, template and
  handler tests in `design.md`.
- [x] 1.2 Integration test `TestPublishNeverWritesABucket`: a rule that fires with a bucket's subject leaves the key as
  it was. Check: seen to fail before 1.1.
- [x] 1.3 Each refusal shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.4 Docs: `processor/rule/docs/actions.md:122,326`, `docs/syntax.md:228`, `doc.go:35`, the `Outputs` comment
  (`outputs.go:23`), a `v0.1.0-alpha.23` section in `MIGRATION.md`, and the rule row of `docs/admission-ledger.yaml`
  (`:5607`, `:5641`). Check: `task docs:check`.
- [x] 1.5 Check: `task verify` passes on a clean tree. Passed at `f7bbe020`, run as its two groups, `checks` and
  `integration`, at the same time.
- [x] 1.6 Review round 1: `TestLoadRefusesReservedSubject` covers `on_deadline` and an empty subject; the wording of
  the empty-part reason, the template exception and the integration test's ordering comment. Check: the new cases fail
  when the load refusal is removed (`notes/1.md`), and `task verify` on a clean tree. Passed at `458b1df2`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. Approved at `a95e0326`:
  <https://github.com/C360Studio/semengine/pull/1154#issuecomment-8094021515>
- [x] 2.2 Archive: `openspec archive refuse-reserved-publish-subjects` in one documents-only commit, syncing the spec
  deltas. Check: `task spec:check`.
