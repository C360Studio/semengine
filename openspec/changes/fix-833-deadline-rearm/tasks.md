# Tasks: fix-833-deadline-rearm

Gates per code task: `task verify` on a clean tree.

## 1. Design

- [ ] 1.1 The design review passes; the owner fills `Approved-by:`, or under hold-my-beer a judge writes
  `Judged-by:`. Check: `task spec:queue` shows no hold.
  Hold: OPEN-Q proposal awaits owner approval

## 2. The re-arm sweep

- [ ] 2.1 Tests first, each seen to fail against the base: `TestDeadlineReenabled` (a timer that falls due while its
  rule is disabled fires once after the rule is enabled again, entity still matching; and runs nothing when the entity
  left the condition meanwhile), `TestDeadlineRestartReenabled` (rule disabled, timer falls due, pack restarted with
  the rule enabled: fires once), `TestDeadlineSweepPending` (a still-future pending deadline is armed again at its own
  due time and fires once, not twice), `TestDeadlineSweepFailure` (a record read that fails on every attempt is
  logged and counted once and the next record is still re-armed). Premises: `deadline.go:219-234`,
  `deadline.go:303-305`, `apply.go:129-152`, `apply.go:172-178`. Check: each failed against the base
  (`notes/2.1.md`), then passes.
- [ ] 2.2 Implement D2 to D5: the sweep (list the rule's record keys, one lane job per key that reads the record and
  re-arms a matching pending deadline at `max(due, now+1s)`), started from `startRules` for every enabled deadline
  rule and from `activate` for each rule that became live, joined at `Stop`; transient failures retried three times,
  then logged and counted. Check: 2.1 passes; `task verify` on a clean tree.

## 3. Docs and spec

- [ ] 3.1 `processor/rule/docs/deadlines.md`: say when a deadline rule becomes live and what the sweep re-arms; drop
  the dropped-for-good case from what is not promised; keep "a deadline added to a rule arms only later entries".
  Check: `task docs:check`.
- [ ] 3.2 Archive the change and sync `rule-processor` in one documents-only commit after the approving review record.
  Check: `task spec:check`.
