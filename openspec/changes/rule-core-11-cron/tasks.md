# Tasks: rule-core-11-cron

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Units A
and B (task groups 2 and 3) each end at a local clean-tree `task verify` pass and are a stop for review.

## 1. Design

- [ ] 1.1 The design review passes; the owner fills `Approved-by:`, or under hold-my-beer a judge writes
  `Judged-by:`. Check: `task spec:queue` shows no hold.
  Hold: OPEN-Q proposal awaits owner approval
- [ ] 1.2 A cross-provider judge answers, before any code: "Is this the right shape for cron rules' durable timer and
  lifecycle: robfig/cron in the processor rather than NATS scheduled messages for now (D1); the last-fired facts in
  the rule's one `RULE_STATE` record, with no `ScheduleTracker` or `RULE_SCHEDULES` (D2); the timer owned by the
  processor's run state, started last and stopped first, with no separate lifecycle owner, so `Stop` joins every
  admitted tick before the run context ends (D3); the keyed pool in place of the pin's single lane, keeping the
  overlap skip and running no tick once input has stopped (D4); one read, `fire(fireCron)` and one fenced save per
  tick, with a failed save not re-running actions (D5); missed ticks reported, not replayed (D6); and the load,
  substitution, metrics and one-copy rules (D7-D10)?" (`design.md` D1-D13), recording `Judged-by:` on PR #826
  (owner ruling, #9 comment 7256403168), or the owner declines. Check: the comment URL.
- [ ] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved (for example #761). Check:
  `git log -1 origin/main`.

## 2. Unit A: load, substitution, dependency

- [ ] 2.1 Tests first, each seen to fail: `TestLoadCronRule` (schedule missing or unparsable, no action, each
  refused field, `logic` `or`, the accepted specs of probe P1, an enabled cron rule loading),
  `TestExpressionRuleRefusesCronFields`, `TestCronWhenPathCheck`. Premises: `load.go:69-176`, `:178-206`,
  `:245-318`; pin `cron_rule.go:31-33`, `:135-199`. Check: each failed against the base (`notes/2.1.md`), then passes.
- [ ] 2.2 `robfig/cron/v3` v3.0.1 in `go.mod`, the cron checks in `Load`, the shortcut removed, `definition.go`'s text
  corrected. Check: 2.1 passes; `task tidy:check`, `task vuln`.
- [ ] 2.3 `TestScheduleSubstitution` first, seen to fail, then `$schedule.*` in `resolve`. Premise:
  `execution_context.go:216-229`; pin `cron_substitution.go:74-89`. Check: it passes; matches the
  `rule-substitution` delta; `task verify` on a clean tree.

## 3. Unit B: the timer and the tick

- [ ] 3.1 Tests first, each seen to fail: `TestCronStep`, `TestMissedTicks`, then inside `testing/synctest`
  `TestCronTimerTicksOnSchedule`, `TestCronTickSkipsOverlap`, `TestCronTimerStopJoinsCallbacks`. Premises:
  `fire.go:117-199`, `evaluation.go:82-222`; pin `cron_scheduler.go:336-363`, `:477-551`; probes P3-P5. Check: each
  failed against a stub (`notes/3.1.md`), then passes.
- [ ] 3.2 The timer in the run state (started last in `start`, stopped and joined first in `drain`), the tick on the
  keyed pool, the overlap skip and the halt check, the read-step-save, missed ticks at `Start`, the four collectors,
  enabled cron rules in status and `active_rules`, a cron-only pack with no input. Check: 3.1 passes; `task verify` on
  a clean tree.
- [ ] 3.3 Integration tests, each seen to fail against the base or a mutant (`notes/3.3.md`): `TestCronRuleFires`,
  `TestCronStateSurvivesRestart`, `TestStopFinishesHeldCronFire`, `TestCronMetrics`,
  `TestConstructionAdmitsCronOnlyPack`, and the lifecycle suite with a cron rule. Check: each passes; `task verify` on
  a clean tree.

## 4. Docs, ADRs, ledger

- [ ] 4.1 `docs/adr/031-time-trigger-primitive.md` ported with its header (D12); the ADR-111 Question 6 note; the cron
  sections in `processor/rule/docs/configuration.md` and `operations.md` (D9 metrics, D10 one copy, the time zone);
  `README.md` and `doc.go` corrected. Check: `task docs:check`.
- [ ] 4.2 Ledger: the `processor/rule` row (cron carried; D2-D4 and D9's dropped surface; robfig in
  `dependencies_and_side_effects`), and an ADR-031 row. Check: `task ledger:diff -- processor/rule docs/adr/031-time-trigger-primitive.md`.

## 5. Close-out

- [ ] 5.1 Comments: #790 (what landed); #196 (no cron state machine left to adopt `internal/lifecycleguard`); #791 (PR
  12 adds live cron register and remove, and deletes a removed cron rule's record); #703 (cron stays on robfig; a
  later move calls the same tick step). Notes linked from a PR comment. Check: comment URLs in the PR body.
- [ ] 5.2 `implemented-by:` and `reviewed-by:` in the PR body; `task merge:check -- 826`. Check: it passes.
