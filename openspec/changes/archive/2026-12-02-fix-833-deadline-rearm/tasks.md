# Tasks: fix-833-deadline-rearm

Gates per code task: `task verify` on a clean tree.

## 1. Design

- [x] 1.1 The design review passes; the owner fills `Approved-by:`, or under hold-my-beer a judge writes
  `Judged-by:`. Check: `task spec:queue` shows no hold.
  Done: the judge approved D1-D7 at `sha256:3fcf138413d8` (PR #852 comment 7348629108, commit `b77db1fd`).

## 2. The re-arm sweep

- [x] 2.1 Tests first, each seen to fail against the base: `TestDeadlineReenabled` (a timer that falls due while its
  rule is disabled fires once after the rule is enabled again, entity still matching; and runs nothing when the entity
  left the condition meanwhile), `TestDeadlineRestartReenabled` (rule disabled, timer falls due, pack restarted with
  the rule enabled: fires once), `TestDeadlineSweepPending` (a still-future pending deadline is armed again at its own
  due time and fires once, not twice), `TestDeadlineSweepFailure` (an exhausted read is logged and counted once and the
  next record is re-armed; an exhausted listing ends only its rule's sweep). Premises: `deadline.go:219-234`,
  `deadline.go:303-305`, `apply.go:129-152`, `apply.go:172-178`. Check: each failed against the base
  (`notes/2.1.md`), then passes.
  Done: base failures and mutants in `notes/2.1.md`.
- [x] 2.2 `TestDeadlineSweeperStop`, inside `synctest.Test` with fakes that pause listing, submission and re-arm:
  start, sweep and stop; cancel while listing, while submission waits on a full lane, and during a retry wait, each
  returning the context's error with no goroutine left; a nil context refused; an apply after `closeRules` refused;
  the keyed pool's shutdown returning only after every submitted job ended. `TestDeadlineSweeperStall`, in the same
  kind of bubble with no `Stop`: a submission held past one minute makes `stuck()` name the rule and `submitting`;
  record jobs paused after the last submission make it name `waiting for records`; releasing either clears it, and the
  finished line follows the last completed job. Premises: `entity_input.go:646-655`, `processor.go:303-313`,
  `delivery.go:128-131`, `delivery.go:298-365`, `entity_input.go:488-503`, `processor.go:465-470`. Check: each fails
  against the base, then passes.
  Done: see `notes/2.1.md`; `TestDeadlineSweeperStall` reads `Processor.Health` as well as `stuck()`.
- [x] 2.3 Implement D2 to D7: the `deadlineSweeper` with `Run(ctx)` and `request`, the sweep context cancelled by
  `endInput`, `drain` joining the worker after `endInput` and before the helpers, `Start` and `activate` requesting
  sweeps, at most three attempts per listing, read and publish, and the D7 progress state read by `stuck()`. Check:
  2.1 and 2.2 pass; `task verify` on a clean tree.
  Done: `processor/rule/deadline_sweep.go`, wired in `apply.go`, `delivery.go`, `entity_input.go`,
  `state_tracker.go` and `deadline.go`.

## 3. Docs and spec

- [x] 3.1 `processor/rule/docs/deadlines.md`: say when a deadline rule becomes live and what the sweep re-arms; drop
  the dropped-for-good case from what is not promised; keep "a deadline added to a rule arms only later entries".
  Check: `task docs:check`.
  Done: section "When a rule becomes live again".
- [x] 3.2 Archive the change and sync `rule-processor` in one documents-only commit after the approving review record.
  Check: `task spec:check`.
  Done: archived after the approving record at `b02d323b`.
