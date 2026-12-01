# Design: rule-core-11-cron

Split plan PR 11 (#790), round 5: robfig in the processor, by the owner's ruling. Pin paths are SemStreams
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

- `Start` reports missed ticks (D6) under its own context, then starts the timer last, after the inputs. If that
  context ends during the reads, `Start` fails. A `Start` that fails before the timer starts never starts it, and the
  existing cleanup stops what was started (`processor.go:350-352`).
- `Stop` stops the timer first, so no new tick is admitted. It then drains the inputs and the keyed pool as today,
  joining each admitted tick through its actions and its save before the run context ends.
- When `Stop`'s context ends first, `Stop` returns that error and keeps everything. A later `Stop` resumes the same
  waits. robfig's `Stop` context ends only once a running callback returns (P3). Calling `Stop` again on a stopped
  timer only waits for the callbacks again (`cron.go:323-336` at v3.0.1, read, not probed). The callback only admits,
  so this join is short; the keyed pool's join is the one that covers actions and saves.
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

**D5. One tick.** On its lane, a tick:

1. reads the rule's record;
2. counts any ticks missed since `LastChecked` (D6);
3. builds a context with no entity and no message, and with `$schedule.*` (D8);
4. calls `fire(fireCron)` with the record's `FireState`;
5. sets `LastChecked` to the tick's time;
6. saves once, fenced at the revision read (`evaluation.go:197-222`, ADR-110).

A cooldown hold or every-N skip is saved too, so there is one write per tick. The step is a pure function beside the
read and the save, as `recordStep` is.

Failures:

- A failed read runs nothing and is counted.
- A failed save is logged at Error and counted. The fence only refuses a write from a stale revision. It cannot undo
  an action that already ran, and the actions are not run again. After a failed or unconfirmed save, the next tick
  reads whatever record is stored, so a cooldown may not hold once.
- A panic outside the handlers is recovered and counted.

**D6. Missed ticks, counted from the firing record (ADR-031).** A missed tick is a scheduled instant after the
record's `LastChecked` that no tick handled. Each schedule's instants come from its robfig schedule (`Next`), in its
zone. Missed ticks are counted at two points:

- **On boot,** for each enabled cron rule: the instants in (`LastChecked`, now], stopping at 100.
- **On a tick:** the instants after `LastChecked` and before this tick's own instant, stopping at 100. These are
  ticks that never ran this process, such as those skipped while the host slept or its clock jumped.

Each non-zero count is logged at Warn with the rule and the first and last instants missed, and added to
`semengine_rule_cron_missed_ticks_total`. Nothing is replayed.

- `LastChecked`, not `FiredAt`, is the base. A tick held by its cooldown or skipped by every-N was handled, not
  missed.
- A rule with no record reports nothing.
- A failed read at boot is logged and does not fail `Start`, because only the report is lost.
- A tick skipped for overlap or halt is never handled, so the next count includes it as well as its
  `inflight_skipped` or `halted` count.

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

- Unit, inside `testing/synctest` (P5), with no NATS:
  - `TestCronTimerTicksOnSchedule`;
  - `TestCronTickAdmission` (overlap and halt; the action is called once);
  - `TestCronTimerStopJoinsCallbacks`.
- Pure functions:
  - `TestCronStep` (cooldown, every-N, deny, `LastChecked`);
  - `TestMissedTicks` (on boot and on a tick, in UTC and a named zone, the cap, no record, and `LastChecked` rather
    than `FiredAt` as the base);
  - `TestLoadCronRule`, `TestExpressionRuleRefusesCronFields`, `TestCronWhenPathCheck` and
    `TestScheduleSubstitution`.
- Integration:
  - `TestCronRuleFires` (`@every 1s`, ordered on the action's call).
  - `TestCronStateSurvivesRestart`: the cooldown holds, `$schedule.last_fired_at` reads the stored time, and a gap
    while stopped is counted missed at boot.
  - `TestStopFinishesHeldCronFire`: the action holds; a first `Stop` under a context the test cancels returns that
    error with the run context live; once the action is released, the record reads back as saved, and a second
    `Stop` returns nil.
  - `TestRestartWithoutCronRules`, `TestCronBootReadFails`, `TestCronMetrics`, `TestConstructionAdmitsCronOnlyPack`,
    and the lifecycle suite with a cron rule.
- No new generated check: the gates' laws are `fire`'s, already generated, and the tick adds only a read and a save.

**D12. ADRs and docs.**

- Port ADR-031 with a header naming D1-D3, D6, D9 and D10. The timer is in memory and rebuilt at `Start`; the
  persisted firing record is in `RULE_STATE`.
- Add a one-line note under ADR-111 Question 6: the cron timer is in process and keeps its record in `RULE_STATE`;
  deadlines stay on NATS (PR 14).
- Add cron sections to `configuration.md` (local zone, prefix, one copy) and `operations.md` (missed ticks,
  metrics), with corrections to `README.md`, `doc.go` and `definition.go`.

**D13. Usage zeros (§ 7).** Carry `fire_every_n_events` on cron, `when` on cron actions, `$schedule.id`,
`$schedule.spec`, `@every` and the `TZ=` prefix, each at 0 uses in checked-in consumer rules. None costs code beyond
the parser and `fire`. The parser is the pin's own, so no equivalence claim is made.

## Risks

- A process that dies between a tick's actions and its save loses that save. The next start counts that tick as
  missed although it ran, and a cooldown may not hold once. This is declared, as at the pin.
- Local time: a change of the host's zone moves every unprefixed schedule. This is documented.
- semteams: its integration test against `NewCronScheduler` and `RULE_SCHEDULES` changes at cutover, and the old
  bucket is left behind (`notes/consumers.md`). Its rules and `@every 1s` fixtures need no change.

## Merge order

After PR 10 (merged), independent of PR 12. If #761 lands first, merge `origin/main` before the final review.
