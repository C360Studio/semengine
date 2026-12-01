# Design: rule-core-11-cron

Split plan PR 11 (#790), round 5, revised after the simplicity judge's No (PR #826 comment 7310637247): robfig in
the processor, by the owner's ruling. Pin paths are SemStreams
`8b99efe9`, `processor/rule/`; main paths are at base `e7a31510`. Evidence: `inventory.md` (§ n, F n) and the robfig
probes P1-P5 in `notes/probe-robfig.md`. `notes/probe-nats-cron.md` is kept as the history of rounds 2-4; this design
relies on none of it.

## Context

- **The ruling** (#790 comment 7310413370, replacing the three earlier rulings of 2026-12-01 and amending #703's "a
  timer is a message" for cron only):
  - Cron runs on robfig/cron inside the processor.
  - Missed ticks are logged and counted from the rule's firing record in `RULE_STATE`, and never replayed
    (ADR-031).
  - There is no `RULE_TIMERS` stream and no `RULE_SCHEDULES` bucket.
  - A schedule with no zone runs in the processor's local zone, and `@every` stays.
  - Deadlines (PR 14) stay on NATS one-shot messages.
- **Why a timer needs no store.** Recovery is log-only, so nothing missed is ever run. The only facts that must
  survive a restart are the firing record's: the fired time, the every-N count and the last tick handled. Those
  already live in `RULE_STATE` (`state_tracker.go:23-85`).
- **What main already has.**
  - Main refuses an enabled cron rule (`load.go:89-94`). A disabled one gets only the common checks, so a cron rule
    may carry conditions, and an expression rule may carry `actions` that never run (F10).
  - PR 7's one firing function, `fire(ctx, r, fireCron, st, ec, now)` (`fire.go:117-199`), applies cooldown and
    every-N from the stored `FireState`, runs each action's `when`, stops on a deny, and sets `FiredAt`. Its generated
    check covers `fireCron` (`fire_prop_test.go:101`).
  - The run state owns the keyed pool and the inputs. `drain` stops them in order before the run context ends
    (`delivery.go:47-89`, `:291-330`).
- **The pin's scheduler** has a second action loop with its gates in memory, a second bucket, a second lifecycle
  owner and one serial lane for every rule (F1-F5). Only the parser and the timer are carried.

## Goals / Non-Goals

Goals: an enabled cron rule fires its actions on its schedule through `fire`, from `Start` until `Stop`. Its cooldown,
every-N count and `$schedule.last_fired_at` survive a restart, and missed ticks are logged and counted.

Non-goals:

- adding, changing or removing a cron rule while running (PR 12, #791);
- deadlines (PR 14, #703);
- more than one copy of a pack (D10);
- `for_each` and ADR-031's other deferred extensions.

## Decisions

**D1. The timer: robfig/cron v3.0.1 in the processor, as at the pin (owner ruling).** One `cron.Cron` per processor
holds one entry per enabled cron rule, built at `Start` from the rules loaded. Each schedule is parsed once at load
with the pin's parser, so `Start` cannot fail on it. The dependency is MIT-licensed with no transitive modules, gets
a ledger line, and must pass `task vuln`.

**D2. The firing record: `RULE_STATE`, no `RULE_SCHEDULES`.** A cron rule keeps one record at
`<pack>.<rule>.schedule`, with no new field:

- `FiredAt`: the last tick that attempted an action (cooldown, `$schedule.last_fired_at`);
- `MatchCount`: the every-N count;
- `LastChecked`: the last tick handled (D6).

`ScheduleTracker`, `LastFireRecord` and the bucket are not carried. The pin needed the bucket because its gates lived
in memory (F2); a second copy of `FiredAt` could disagree with the record. The record is the only persisted state.
The timer itself is in memory and rebuilt at each `Start`.

**D3. Lifecycle (ADR-113): the processor owns the timer.** There is no `CronScheduler` type, no second
`Start`/`Stop`, and no `internal/lifecycleguard` copy.

- `Start` reports missed ticks (D6) under its own context, then starts the timer last, after the inputs. A `Start`
  that fails before the timer starts never starts it, and the existing cleanup stops what was started
  (`processor.go:350-352`).
- Boot errors (the round-1 simplicity judge's wording, PR #826 comment 7310637247):
  A missing record is a normal first start. On any other startup read or decode error, count the read failure and return
  an error identifying the rule and cause through the existing failed-Start cleanup. If the startup context ends, return
  its error. Start the timer only after these checks succeed. In `TestCronBootReadFails`, seed undecodable bytes, assert
  that Start fails naming the rule, that the read failure is counted, that no cron action ran and that the stored bytes
  remain intact.
- `Stop` stops the timer first, so no new tick is admitted. It then drains the inputs and the keyed pool as today.
  When `Stop`'s context ends first, `Stop` returns that error and keeps everything, and a later `Stop` resumes the
  same waits:
  On the first Stop, stop the timer and retain its callback-completion signal for the drain. A later Stop waits for the
  same completion. Drain the keyed pool through actions and saves before ending the run context.
- Proof: `TestStopFinishesHeldCronFire` (D11) checks the record is saved before `Stop` returns nil, not only that a
  callback returned.

**D4. Admission: the keyed pool replaces the pin's single lane.** The timer's callback only admits a tick; the work
runs on the keyed pool. In order:

1. **Halt.** A processor that stopped taking input (`haltReason`, `delivery.go:139`) runs no new tick, counted
   `halted`.
2. **Overlap.** A tick that comes while the rule's previous tick is queued or running is skipped, logged at Warn and
   counted `inflight_skipped`. robfig does not skip on its own (P4).
3. **Admit.** Otherwise the tick goes to the keyed pool under `schedule:<rule ID>`.

A deleted or disabled rule has no timer entry. Entries come only from the enabled cron rules loaded at `Start`, and
rules do not change while running until PR 12, which removes a rule's entry with the rule. A restart after the last
cron rule was removed starts no timer and reads no cron record; the old record stays, unread
(`TestRestartWithoutCronRules`).

The pin's one lane delayed every rule behind one slow rule (F5). The keyed pool gives one tick at a time per rule and
a joined shutdown.

**D5. One tick.** On its lane:

Read the record, treating absence as first use. On any other read error count the failure and run nothing. Build the
cron execution context, call the existing `fire(fireCron)`, stamp `LastChecked` with the handled tick's time, and save
once at the revision read or by create. Save cooldown and every-N outcomes too. Keep the existing failure reporting and
stale-write fence. An action that already ran cannot be undone by a save failure.

The fence is at the revision read (`evaluation.go:197-222`, ADR-110). After a failed or unconfirmed save, the next
tick reads whatever record is stored, so a cooldown may not hold once. A panic outside the handlers is recovered and
counted.

**D6. Missed ticks: a startup-only report (ADR-031).**

At startup, before starting the timer, take one report time for the pack. For each enabled cron rule with a saved
`LastChecked`, evaluate its current schedule from `LastChecked` converted to the processor's local zone, respecting any
explicit schedule zone. Count successive nonzero scheduled instants strictly after `LastChecked` and through the report
time, stopping at 100. For a nonzero count, warn with the rule, count and counted interval, and add the count to
`semengine_rule_cron_missed_ticks_total`. At the cap, report “at least 100”. A rule without a saved check time
contributes nothing. Reporting runs no actions and writes no state.

This counter sums startup observations. It estimates gaps from the last saved handled tick. For `@every`, the estimate
uses that timestamp as its interval origin. Restarting again before another tick is saved can report the same gap. An
action whose save was lost can appear in a gap. A running timer does no gap scan. Halted and overlapping callbacks
record their admission outcomes when observed. A running process makes no promise to reconstruct callbacks absent during
sleep or clock changes. Missed work is never replayed.

`LastChecked`, not `FiredAt`, is the base: it also covers ticks handled by cooldown or every-N.

**D7. Load.**

- **Cron rules.** `schedule` is required and parsed with the pin's parser: five fields, the descriptors including
  `@every`, and a `TZ=`/`CRON_TZ=` prefix (P1).
  - At least one action is required.
  - Refused: `conditions`, `on_enter`, `on_exit`, `while_true`, `on_recovery`, `rerun_on_recovery`, `max_iterations`,
    `entity.pattern`, and a `logic` of `or`.
  - A cron action's `when` may not read `$entity.`, `$message.`, `$prev.` or `$state.`, which nothing fills on a
    tick.
- **Expression rules.** `schedule` and `actions` are refused (F10).
- **Time zone.** A schedule with no prefix runs in the processor's local zone (P2), as at the pin, and the docs say
  so. `definition.go`'s text is corrected (F9).
- **The enabled-cron shortcut goes (F11).** Enabled cron rules need no input port and count as enabled in status and
  `active_rules`, so a pack of cron rules alone needs no input.
- **Message delivery skips cron rules.** A message is evaluated only by the enabled expression rules with no
  `entity.pattern`. At construction, an enabled expression rule needs an entity input when it has an
  `entity.pattern` and a message input otherwise. A cron rule needs no input port.

**D8. `$schedule.*`.** `$schedule.id`, `$schedule.spec` and `$schedule.last_fired_at` (RFC 3339 UTC, empty before
the first fire) resolve in the one substitution scan, from an unexported field of `ExecutionContext`. There is no new
exported surface.

**D9. Metrics (`metric.RegisterOrGet`).**

- `semengine_rule_cron_ticks_total{pack_id,rule_id,status}`, where status is `success`, `error`, `denied`,
  `cooldown_skipped`, `every_n_skipped`, `inflight_skipped` or `halted`.
- `semengine_rule_cron_failures_total{pack_id,reason}`, where reason is `read`, `save` or `panic`.
- `semengine_rule_cron_missed_ticks_total{pack_id,rule_id}`.
- `semengine_rule_cron_next_tick_timestamp_seconds{pack_id,rule_id}`, which `Stop` removes.

Not carried: the duration histogram, which the other paths lack too; the registered and running gauges, which
`active_rules` and Health cover; and the capped counter, which the Warn line covers.

**D10. One copy per pack with cron rules.** Every running copy has its own timer and runs the actions. The fenced
save refuses the second copy's write but cannot undo its actions. The docs state the one-copy limit, as for entity
packs.

**D11. Proofs.**

- Unit, with no NATS:
  - inside `testing/synctest` (P5): `TestCronTimerTicksOnSchedule` and `TestCronTickAdmission` (overlap and halt;
    the action is called once);
  - `TestCronStep` (cooldown, every-N, deny, `LastChecked`);
  - `TestMissedTicks`, the startup report:
    In the restart test, check the reported startup gap, then complete the first live tick and verify the missed counter
    stays at its startup value. Cover a missing record, a newer `LastChecked` than `FiredAt`, a named zone, and the cap
    with fixed expected instants. Keep the overlap and halt assertions on the admission counters.
  - `TestLoadCronRule`, `TestExpressionRuleRefusesCronFields`, `TestCronWhenPathCheck` and
    `TestScheduleSubstitution`.
- Integration:
  - `TestCronRuleFires` (`@every 1s`, ordered on the action's call).
  - `TestCronStateSurvivesRestart`: the cooldown holds, `$schedule.last_fired_at` reads the stored time, the gap
    while stopped is reported at startup, and after the first live tick the missed counter stays at its startup
    value.
  - `TestStopFinishesHeldCronFire`: the action holds; a first `Stop` under a context the test cancels returns that
    error with the run context live; once the action is released, the record reads back as saved, and a second
    `Stop` returns nil.
  - `TestCronBootReadFails` (D3), `TestRestartWithoutCronRules`, `TestCronMetrics`,
    `TestConstructionAdmitsCronOnlyPack`, and the lifecycle suite with a cron rule.
- P3 already checks robfig's callback wait, so no test of the library's `Stop` is added.
- No new generated check: the gates' laws are `fire`'s, already generated, and the tick adds only a read and a save.

**D12. ADRs and docs.**

- Port ADR-031 with a header naming D1-D3, D6, D9 and D10. It distinguishes the ephemeral timer (in memory, rebuilt
  at `Start`), the durable firing record (`RULE_STATE`), the startup estimate of missed ticks (D6) and the
  single-copy limit (D10).
- Add a one-line note under ADR-111 Question 6: the cron timer is in process and keeps its record in `RULE_STATE`;
  deadlines stay on NATS (PR 14).
- Add cron sections to `configuration.md` (local zone, prefix, one copy) and `operations.md` (the startup
  missed-tick estimate, metrics), with corrections to `README.md`, `doc.go` and `definition.go`.

**D13. Usage zeros (§ 7).** Carry `fire_every_n_events` on cron, `when` on cron actions, `$schedule.id`,
`$schedule.spec`, `@every` and the `TZ=` prefix, each at 0 uses in checked-in consumer rules. The existing parser and
firing path supply the syntax and gates. D8 supplies the schedule substitutions. The parser is the pin's own, so no
equivalence claim is made.

## Risks

- A process that dies between a tick's actions and its save loses that save. The next start counts that tick as
  missed although it ran, and a cooldown may not hold once. This is declared, as at the pin.
- Local time: a change of the host's zone moves every unprefixed schedule. This is documented.
- semteams: its integration test against `NewCronScheduler` and `RULE_SCHEDULES` changes at cutover, and the old
  bucket is left behind (`notes/consumers.md`). Its rules and `@every 1s` fixtures need no change.

## Merge order

After PR 10 (merged), independent of PR 12. If #761 lands first, merge `origin/main` before the final review.
