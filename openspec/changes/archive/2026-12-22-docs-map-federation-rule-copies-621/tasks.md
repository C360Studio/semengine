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

- [x] 2.1 An independent reviewer approves the head. Check: the record's URL. APPROVE at `14ff28d8` by codex
  (gpt-6.3-astra, high): <https://github.com/C360Studio/semengine/pull/1083#issuecomment-7953774210>
- [x] 2.2 Round 1 (<https://github.com/C360Studio/semengine/pull/1083#issuecomment-7952096107>), finding 1: every page
  that states the one-copy rule says *enabled* cron rule, that copies schedule on their own and actions *can* repeat,
  and that a refused save follows from a stale revision: `configuration.md`, `operations.md`, `entity-watching.md`, and
  the matching lines of `docs/contract.md` and `docs/repository-map.md`. Check: a staggered `@every 15m` pair and a
  disabled-then-enabled rule against each sentence.
- [x] 2.3 Round 1, finding 2: the `fusionnats` row of `docs/repository-map.md` says how a reply is decoded, not that
  other shapes are refused. Check: against `decodeReply` and the `fusion` spec.
- [x] 2.4 Round 2 (<https://github.com/C360Studio/semengine/pull/1083#issuecomment-7952931366>): the clause on when
  copies tick is gone, and every sentence this change adds or edits about when, how often or in what order copies act
  says "can" or names its guarantee. Check: the sentence list in the round 2 answer on the pull request.
- [x] 2.5 Archive the change in one documents-only commit. Check: `task spec:check`.
