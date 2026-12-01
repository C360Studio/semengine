# Tasks: rule-core-11-cron

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Units A
and B (task groups 2 and 3) each end at a local clean-tree `task verify` pass and are a stop for review.

## 1. Design

- [ ] 1.1 The design review passes; the owner fills `Approved-by:`, or under hold-my-beer a judge writes
  `Judged-by:`. Check: `task spec:queue` shows no hold.
  Hold: OPEN-Q proposal awaits owner approval
- [x] 1.2 The design question (cron on NATS scheduled messages, `design.md` D1-D13) is settled by the owner's three
  rulings on #790, with no judge Yes: comment 7309254871 (NATS scheduled messages; a late tick is counted missed),
  comment 7309643473 (no zone runs in UTC) and comment 7310038103 (a tick runs only when delivered within the grace
  window of an instant; a catch-up inside a later instant's window runs as that instant). Check: the comment URLs.
- [ ] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved (for example #761). Check:
  `git log -1 origin/main`.

## 2. Unit A: load and substitution

- [ ] 2.1 Tests first, each seen to fail: `TestScheduleParse` and `TestScheduleNext` (instants worked out by hand,
  daylight-saving gap and repeat), `TestLoadCronRule` (the grammar, six fields, `@every` refused, the zone, each refused
  field, `logic` `or`, an enabled cron rule loading), `TestExpressionRuleRefusesCronFields`, `TestCronWhenPathCheck`,
  `TestScheduleHeaders`, `TestScheduleSubstitution`. Premises: `load.go:69-176`, `:178-206`, `:245-318`;
  `execution_context.go:216-229`; `notes/probe-nats-cron.md` C2. Check: each failed against the base
  (`notes/2.1.md`), then passes.
- [ ] 2.2 `schedule.go` (parse and next instant), the translation to the server's pattern and zone header, the field
  checks in `Load`, the shortcut removed, `definition.go`'s text corrected, `$schedule.*` in `resolve`. Check: 2.1
  passes.
- [ ] 2.3 `TestScheduleCheckMatchesServer` (integration): a corpus with C2's forms, checked by `Load` and published to
  the fixture's server, expecting `@every 1h` accepted by the server and refused by `Load`, and a fired tick's
  `Nats-Schedule-Next` against our next instant. Check: it passes and is
  shown able to fail (`notes/2.3.md`); `task verify` on a clean tree.

## 3. Unit B: the timer input

- [ ] 3.1 Tests first, each seen to fail: `TestTickLateness`, `TestTickStep`, and the schedule-key round trip in
  `TestStateTrackerRoundTrip`. Premises: `fire.go:117-199`, `evaluation.go:82-222`, `state_tracker.go:23-85`;
  `notes/probe-nats-cron.md` P6, P9, P10; owner ruling #790 comment 7310038103. Check: each failed against a stub
  (`notes/3.1.md`), then passes.
- [ ] 3.2 In `start`: the stream ensure, the timer input bound in `input.go` on the delivery helper, then the reconcile;
  admission (late, unknown rule, overlap, halt); the lane job (read, `fire`, save, acknowledge); the three
  collectors; enabled cron rules in status and `active_rules`; a cron-only pack with no input. Check: 3.1 passes;
  `task verify` on a clean tree.
- [ ] 3.3 Integration tests, each seen to fail against the base or a mutant (`notes/3.3.md`): `TestCronRuleFires`,
  `TestTimerConsumerPrecedesSchedules`, `TestTimerReconcile`, `TestCronRestartWithPendingTick`,
  `TestCronCatchUpOutsideWindowMissed`, `TestCronCatchUpInLaterWindowRuns`, `TestCronRedeliveryNotRun`,
  `TestCronStateSurvivesRestart`, `TestCronTickSaveFails`, `TestStopFinishesHeldCronFire`,
  `TestStartFailsOnForeignTimerStream`, `TestCronTickAdmission`, `TestCronMetrics`,
  `TestConstructionAdmitsCronOnlyPack`, and the lifecycle suite with a cron rule. Check: each passes; `task verify` on
  a clean tree.

## 4. Docs, ADRs, ledger

- [ ] 4.1 `docs/adr/031-time-trigger-primitive.md` ported with its header (D12); the ADR-111 Question 6 note; the cron
  sections in `processor/rule/docs/configuration.md` and `operations.md` (the stream, UTC and zones with the
  `CRON_TZ=America/New_York 0 9 * * *` example, the observed-time rule and that a catch-up may run, what is not
  promised, D9 metrics, D10 copies); `README.md` and `doc.go` corrected. Check: `task docs:check`.
- [ ] 4.2 Ledger: the `processor/rule` row (cron carried, the robfig timer and `RULE_SCHEDULES` not carried, D9's
  dropped collectors), and an ADR-031 row. Check:
  `task ledger:diff -- processor/rule docs/adr/031-time-trigger-primitive.md`.

## 5. Close-out

- [ ] 5.1 Comments: #790 (what landed); #196 (no cron state machine left to adopt `internal/lifecycleguard`); #791 (PR
  12 changes schedules live and deletes a removed cron rule's record); #703 (`RULE_TIMERS`, its subjects and the
  late-tick rule, for deadlines). Notes linked from a PR comment. Check: comment URLs in the PR body.
- [ ] 5.2 `implemented-by:` and `reviewed-by:` in the PR body; `task merge:check -- 826`. Check: it passes.
