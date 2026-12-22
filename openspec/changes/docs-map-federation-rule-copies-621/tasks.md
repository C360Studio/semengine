# Tasks: docs-map-federation-rule-copies-621

One Markdown-only PR. Gates per task: `task fmt:check`, `task docs:check`, `git diff --check`; `task spec:check` for the
change itself.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:c71daa2b86b2`:
  <https://github.com/C360Studio/semengine/pull/1083#issuecomment-7951718305>

## 1. The pages

- [x] 1.1 `docs/repository-map.md` (#621, #1045). Check: every path in the new rows exists; both `AnalyzeConfigured`
  call sites; no capability list, tag or ledger count left to go stale.
- [x] 1.2 `docs/concepts/16-federation.md` (#848). Check: each "is here" and "is not here" statement against the tree.
- [x] 1.3 `processor/rule/docs/configuration.md`, `entity-watching.md` and `operations.md` (#841). Check: each link's
  anchor exists; the `rule-processor` requirements "One copy of a pack with entity rules" and "One copy of a pack with
  cron rules" still hold.

## 2. Review and archive

- [ ] 2.1 An independent reviewer approves the head. Check: the record's URL.
- [ ] 2.2 Archive the change in one documents-only commit. Check: `task spec:check`.
