# Tasks: rule-core-11-cron

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Units A
and B (task groups 2 and 3) each end at a local clean-tree `task verify` pass and are a stop for review.

## 1. Design

- [x] 1.1 The design review passes; the owner fills `Approved-by:`, or under hold-my-beer a judge writes
  `Judged-by:`. Check: `task spec:queue` shows no hold.
- [x] 1.2 A cross-provider judge answers, before any code (round 2 of the simplicity question, after the judge's No at
  PR #826 comment 7310637247, under the owner's ruling on #790, comment 7310413370): "Is this the simplest design that
  meets the ruling, and does it avoid being too clever: robfig/cron in the processor (D1); the firing record in
  `RULE_STATE` with no new field and no `RULE_SCHEDULES` (D2); the timer started last and stopped first by the
  processor, with `Stop` joining each admitted tick through its actions and save, retryable on the first completion
  signal, and a startup read or decode error failing `Start` (D3); admission by halt, then overlap, then the keyed pool,
  with no entry for a deleted or disabled rule (D4); one read, `fire(fireCron)` and one fenced save per tick, the fence
  undoing nothing (D5); missed ticks reported once at startup from `LastChecked`, never replayed (D6); the pin's parser,
  `@every` and the local zone (D7); and the substitution, metrics and one-copy rules (D8-D10)?" (`design.md` D1-D13),
  recording `Judged-by:` on PR #826 (owner ruling, #9 comment 7256403168), or the owner declines. Check: the comment
  URL.
  Done: the simplicity judge answered Yes at `bbc7796d` (PR #826 comment 7310747393), under the owner's ruling on
  #790 (comment 7310413370).
- [x] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved (for example #761). Check:
  `git log -1 origin/main`.
  Done: `origin/main` is still `e7a31510`, already the branch's base; nothing to merge.

## 2. Unit A: load, substitution, dependency

- [x] 2.1 Tests first, each seen to fail: `TestLoadCronRule` (schedule missing or unparsable, no action, each
  refused field, `logic` `or`, the accepted specs of probe P1 including `@every` and a zone prefix, an enabled cron
  rule loading), `TestExpressionRuleRefusesCronFields`, `TestCronWhenPathCheck`. Premises: `load.go:69-176`,
  `:178-206`, `:245-318`; pin `cron_rule.go:31-33`, `:135-199`. Check: each failed against the base
  (`notes/2.1.md`), then passes.
  Done: each failed against the base (build) and a stub (assertions), then passed (`notes/2.1.md`).
- [x] 2.2 `robfig/cron/v3` v3.0.1 in `go.mod`, the cron checks in `Load`, the shortcut removed, `definition.go`'s text
  corrected. Check: 2.1 passes; `task tidy:check`, `task vuln`.
  Done: 2.1 passes; `task tidy:check` and `task vuln` pass (`notes/2.1.md`).
- [x] 2.3 `TestScheduleSubstitution` first, seen to fail, then `$schedule.*` in `resolve`. Premise:
  `execution_context.go:216-229`; pin `cron_substitution.go:74-89`. Check: it passes; matches the
  `rule-substitution` delta; `task verify` on a clean tree.
  Done: evidence in `notes/2.1.md`; `task verify` ok on a clean tree at `0b50704a`.

## 3. Unit B: the timer and the tick

- [x] 3.1 Tests first, each seen to fail: `TestCronStep`, `TestMissedTicks`, then inside `testing/synctest`
  `TestCronTimerTicksOnSchedule`, `TestCronTickAdmission`. Premises:
  `fire.go:117-199`, `evaluation.go:82-222`, `state_tracker.go:23-85`; pin `cron_scheduler.go:336-363`, `:477-551`;
  probes P3-P5. Check: each failed against a stub (`notes/3.1.md`), then passes.
  Done: each failed against a stub (`TestCronTickAdmission` by hanging, and by two mutation detections), then
  passed (`notes/3.1.md`).
- [x] 3.2 The timer in the run state (started last in `start`, stopped first in `drain`), admission (halt, overlap,
  keyed pool), the read-fire-save, the startup missed-tick report, the boot-error policy, the four collectors, enabled
  cron rules in status and `active_rules`, a cron-only pack with no input. Check: 3.1 passes; `task verify` on a clean
  tree.
  Done: `task verify` ok on a clean tree at `5b51ed27`; judgement calls in `notes/3.1.md`.
- [x] 3.3 Integration tests, each seen to fail against the base or a mutant (`notes/3.3.md`): `TestCronRuleFires`,
  `TestCronStateSurvivesRestart`, `TestStopFinishesHeldCronFire`, `TestRestartWithoutCronRules`,
  `TestCronBootReadFails`, `TestCronMetrics`,
  `TestConstructionAdmitsCronOnlyPack`, `TestMessageDeliverySkipsCronRules`, and the lifecycle suite with a cron rule.
  Check: each passes; `task verify` on a clean tree.
  Done: evidence and the one recorded survivor in `notes/3.3.md`; `task verify` ok on a clean tree at `5b51ed27`.

## 4. Docs, ADRs, ledger

- [x] 4.1 `docs/adr/031-time-trigger-primitive.md` ported with its header (D12); the ADR-111 Question 6 note; the cron
  sections in `processor/rule/docs/configuration.md` and `operations.md` (the local zone and prefix, missed ticks, D9
  metrics, D10 one copy); `README.md`, `doc.go` and `docs/syntax.md` corrected. Check: `task docs:check`.
  Done: `task docs:check` reports `Summary: 0 issues in 0 files`; `docs/state-tracking.md` also corrected where it said
  cron rules are not run.
- [x] 4.2 Ledger: the `processor/rule` row (cron carried; D2-D4 and D9's dropped surface; robfig in
  `dependencies_and_side_effects`), and an ADR-031 row. Check:
  `task ledger:diff -- processor/rule docs/adr/031-time-trigger-primitive.md`.
  Done: that command exits 0 (the ADR row is adapt, so it reports 1 differing file).

## 5. Close-out

- [x] 5.1 Comments, each saying the work is implemented on this PR: #790 (what is implemented); #196 (no cron state
  machine left to adopt `internal/lifecycleguard`); #791 (PR 12 adds live cron register and remove, and deletes a
  removed cron rule's record); #703 (cron stays on robfig by the owner's ruling; deadlines stay on NATS for PR 14).
  Notes linked from a PR comment. Check: comment URLs in the PR body.
  Done: #790 c7315186883, #196 c7315187555, #791 c7315188218, #703 c7315193003; notes linked in PR #826 c7315589701;
  URLs in the PR body.
- [x] 5.2 `implemented-by:` and `reviewed-by:` in the PR body after an approving review record at the head. Check:
  both lines in the PR body.
  Done: both lines in the PR body; Codex APPROVE at `9342a982` (PR #826 c7317118014).
- [x] 5.3 Archive the change and sync the specs in the final documents-only commit. Check: the archived change
  is under `openspec/changes/archive/` and the four current specs contain the accepted deltas.
  Done: archived with `openspec archive`, which applied the four deltas to `openspec/specs/`. Strict validation
  then refused two `rule-processor` requirements over 500 characters; both were shortened and the timer half of
  `Stop` became its own requirement, in the delta and the spec alike.

After the archive commit, run `task merge:check -- 826` at that head and record the result in a PR comment.
