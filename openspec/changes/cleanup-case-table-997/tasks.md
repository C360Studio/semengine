# Tasks: cleanup-case-table-997

One PR. Agent instruction files change, so the gate is `task verify` on a clean tree.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`.
  Recorded by claude on the owner's words of 2026-12-15 in Enjoy conversation `905a4cca5a38cce0820c4fc93bec57fc`:
  "I approve the #997 proposal at sha256:f136800738b6".

## 2. Change

- [ ] 2.1 `docs/testing.md` § "Concurrency and cleanup" (line 551) holds the table, each case with one example taken
  from the tree or a merged pull request; text there that repeats a row is cut. Check: each example exists at the
  cited place; every `// Own deadline:` reason in the tree fits a row; the sites #988 and #994 list each fit a row.
- [ ] 2.2 `.agents/protocol.md` § "Work lifecycle" gains a clean-up rule: the table and its ruling, what a first and a
  later lane carry, the unlisted case, the order. The site list is in `tasks.md`, notes or the pull request
  description, checked in code review, not at the proposal gate. Check: `ateam state next` skips an issue whose
  `Depends on:` names an open one (`waits on #n`); `task spec:check` and `task merge:check` pass with no change present.
- [ ] 2.3 `semengine-developer.md` and `semengine-reviewer.md` point at that rule. Their own-deadline bullets point at
  the table, and no longer say the check cannot see a context deadline, which it has seen since #963.
- [ ] 2.4 `AGENTS.md` and `.agents/rules-index.md` § 5 each gain one row, and "starts with an OpenSpec change" names the
  exception. Check: `wc -c AGENTS.md` under 24,000; `task ateam:doctor`.
- [ ] 2.5 #988 has a comment with the line `Depends on: #994`. Check: the comment's link.
- [ ] 2.6 `task verify` passes on a clean tree.

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check: the checks
  preflight selects for it.
