# Design: rule-core-11-cron

Split plan PR 11 (#790). Pin paths are SemStreams `8b99efe9`, `processor/rule/`; main paths are at base `e7a31510`.
Evidence: `inventory.md`; § n and F n are its sections and findings; P n are the probes in `notes/probe-robfig.md`.

## Context

- Main refuses an enabled cron rule (`load.go:89-94`). A disabled one loads with the checks every rule gets, so a cron
  rule may carry conditions, and an expression rule may carry `actions` that never run (F10).
- PR 7 left one firing function for every kind: `fire(ctx, r, fireCron, st, ec, now)` applies cooldown and every-N
  from the stored `FireState`, runs each action's `when`, stops on a deny, has no cap for cron, and sets `FiredAt`
  (`fire.go:117-130`, `:168-199`). Its generated check already covers `fireCron` (`fire_prop_test.go:101`).
- PR 8-10's run state owns the keyed pool, the inputs and the follower, and `drain` stops them in order before the
  run context ends (`delivery.go:47-89`, `:291-330`).
- The pin's scheduler keeps a second action loop, its own gates in memory, a second bucket, a second lifecycle owner
  and one serial lane for every rule (F1-F5).
- Owner rulings that bind (PR #752 comment 7162146299): item 3 (one fire path, cron keeps no copy), item 4 (justify
  or replace the lane), item 8 (say why robfig and `RULE_SCHEDULES` are still needed, after the #703 probe), item 9
  (usage counts, § 7). Forwards on #790: cron through `fire`; the owner lane answers item 4 here; cron needs its own
  `when` path check.

## Goals / Non-Goals

Goals: an enabled cron rule fires its actions on its schedule through `fire`, from boot until `Stop`, with its
cooldown, every-N count and `$schedule.last_fired_at` surviving a restart, and missed ticks reported.

Non-goals: adding, changing or removing a cron rule while running (PR 12, #791); NATS scheduled messages (PR 14, issue
703); replicas of one pack (D10); `for_each` fan-out and the other ADR-031 deferred extensions.

## Decisions

**D1. The timer (item 8).**

- (a, recommended) robfig/cron v3.0.1 in the processor, as at the pin.
  - Rules are written in the POSIX 5-field form (§ 7). NATS's cron needs 6 fields, seconds first, with its own
    parser; the probe did not compare the two (§ 4). A translation layer would be new surface with no probe.
  - After an outage NATS fires each schedule once. ADR-031 rules missed fires log-only, and the one cron rule in use
    sets a 20 h cooldown so that a restart does not storm (§ 7). Changing that policy is the owner's, not a port's.
  - The schedule stream and its consumer are PR 14's new surface (own design, Fable first, ADR-111 Decision 4).
    Building them here first decides PR 14's shape inside a port. A later move needs no change to rules or records:
    the tick would still call D5's step.
  - Cost: one dependency (MIT, no transitive modules, last release 2020) with a ledger line and a clean `task vuln`.
- (b) NATS scheduled messages now: one durable schedule per rule, ticks consumed like a jetstream input. Gains:
  ticks survive a restart and replicas share one consumer. Costs: a syntax probe and translation, a stream owner,
  the missed-fire policy change, and PR 14's design taken early.

**D2. Where the last-fired facts live: `RULE_STATE`, no `RULE_SCHEDULES`.**

- (a, recommended) A cron rule keeps one record in `RULE_STATE` at `<pack>.<rule>.schedule`. `FiredAt` is the last
  tick that attempted an action (cooldown, `$schedule.last_fired_at`). `MatchCount` is the every-N count.
  `LastChecked` is the last tick handled (missed ticks, D6). `ScheduleTracker`, `LastFireRecord` and the bucket are
  not carried. This changes #790's "Carries" and the split plan, so it is put to the judge.
  - Why: the pin needed the bucket because its gates lived in memory (F2). PR 7 moved them into the stored record, so
    a second bucket would hold a copy of `FiredAt` that can disagree with it.
- (b) Carry `RULE_SCHEDULES` beside `RULE_STATE`: two writes per tick, two sources for one timestamp.

**D3. Who owns the timer's lifecycle.**

- (a, recommended) The processor. The run state holds the timer: `start` starts it last, after the inputs, and
  `drain` stops it first: robfig's `Stop`, then its callbacks are joined (P3). Then come the follower, the consumers,
  the helpers and the keyed pool, so an admitted tick finishes its actions and save before the run context ends. No
  `CronScheduler` type, no second `Start`/`Stop`, no `internal/lifecycleguard` copy. This replaces split.md's PR 11
  correction ("lifecycle state in `internal/lifecycleguard`; proved through the scheduler's own `Start` and `Stop`")
  with the processor's `Start` and `Stop`, and drops #790's "its own lifecycle owner". #196 gets a comment.
- (b) Carry `CronScheduler` as its own owner on `internal/lifecycleguard`, nested inside the processor's: two state
  machines and two Stop contracts for one run.
- Proof: `TestStopFinishesHeldCronFire` (D11).

**D4. The lane (item 4): the keyed pool replaces `ownerLane`.**

- (a, recommended) Each tick is submitted to the keyed pool under the lane key `schedule:<rule ID>`. The pin's lane
  ran every rule's actions on one goroutine, so one slow rule delayed every other rule's tick (F5). The keyed pool
  already gives one-at-a-time per key and a joined shutdown. What a user would see without any lane: two ticks of
  one rule running at once and racing on its record; the pool prevents that.
- Overlap, kept from the pin: a tick that arrives while the rule's previous tick is still queued or running is
  skipped, logged at Warn and counted `inflight_skipped` (robfig does not skip, P4).
- Halt: a processor that stopped taking input (`haltReason`, `delivery.go:139`) runs no new tick, counted `halted`,
  so a degraded processor starts no new work until it is restarted.

**D5. One tick.** On its lane a tick reads the rule's record, then builds a context with no entity and with
`$schedule.*` (D8). It calls `fire(fireCron)` with the record's `FireState`, sets `LastChecked`, and saves once,
fenced at the revision read (`evaluation.go:197-222`, ADR-110). A save failure is logged at Error and counted; the
actions are not run again, and the next tick reads the old record, so a cooldown may not hold once. A read failure
runs nothing and is counted. A panic outside the handlers is recovered and counted. Every-N skips and cooldown holds
are saved too: one write per tick. The step is a pure function beside the read and save, as `recordStep` is.

**D6. Missed ticks: log-only (ADR-031).** At `Start`, before the timer starts, each enabled cron rule's record is
read. The schedule is walked from `LastChecked` to now, capped at 100. Missed ticks are logged at Warn and counted.
Nothing is replayed. A failed read is logged and does not fail `Start`, because only the report is lost. A rule with
no record reports nothing.

**D7. Load.**

- Cron: `schedule` required and parsed with the pin's parser: 5 fields, the descriptors including `@every`, and a
  `TZ=`/`CRON_TZ=` prefix (P1). At least one action. Refused: `conditions`, `on_enter`, `on_exit`, `while_true`,
  `on_recovery`, `rerun_on_recovery`, `max_iterations`, `entity.pattern`, and a `logic` of `or`. A cron action's
  `when` may not read `$entity.`, `$message.`, `$prev.` or `$state.`, which nothing fills on a tick.
- Expression: `schedule` and `actions` refused (F10).
- Time zone: the host's (P2), or the spec's prefix; documented. `definition.go`'s text is corrected (F9).
- The enabled-cron shortcut goes (F11). Enabled cron rules need no input port, join the enabled count in status and
  `active_rules`, and a pack of cron rules alone needs no input.

**D8. `$schedule.*`.** `$schedule.id`, `$schedule.spec` and `$schedule.last_fired_at` (RFC 3339 UTC, empty before
the first fire) resolve in the one substitution scan from an unexported field of `ExecutionContext`. There is no new
exported surface; families read them through `SubstituteVariables`. In an expression rule they stay unresolved and
warned, as today (`rule-substitution` spec).

**D9. Metrics (through `metric.RegisterOrGet`).** `semengine_rule_cron_ticks_total{pack_id,rule_id,status}`, where
status is one of `success`, `error`, `denied`, `cooldown_skipped`, `every_n_skipped`, `inflight_skipped`, `halted`.
`semengine_rule_cron_failures_total{pack_id,reason}`, where reason is `read`, `save` or `panic`.
`semengine_rule_cron_missed_ticks_total{pack_id,rule_id}`. `semengine_rule_cron_next_tick_timestamp_seconds{pack_id,rule_id}`,
removed at `Stop`. Not carried: the duration histogram, which the message and entity paths lack too; the registered
and running gauges, which `active_rules` and Health cover; and the capped counter, which the Warn line carries.

**D10. One copy per pack with cron rules.** Every copy ticks and runs the actions; the fenced save refuses the second
copy's record but not its actions. Documented, as for entity packs.

**D11. Proofs.** Unit, inside `testing/synctest` (P5), with no NATS: `TestCronTimerTicksOnSchedule`,
`TestCronTickSkipsOverlap`, `TestCronTimerStopJoinsCallbacks`. Pure: `TestCronStep` (cooldown, every-N, deny,
`LastChecked`), `TestMissedTicks`, `TestLoadCronRule`, `TestExpressionRuleRefusesCronFields`, `TestCronWhenPathCheck`,
`TestScheduleSubstitution`. Integration: `TestCronRuleFires` (`@every 1s`, ordered on the action's call),
`TestCronStateSurvivesRestart` (cooldown holds and `$schedule.last_fired_at` reads the stored time),
`TestStopFinishesHeldCronFire` (the action holds, `Stop` waits, the run context is live when the action returns, the
record is saved, then `Stop` returns nil), `TestCronMetrics`, and the lifecycle suite with a cron rule. Generated
check: none new. The gates' laws are `fire`'s, already generated; the tick adds a read and a save, and examples
cover it.

**D12. ADRs and docs.** Port ADR-031 with a header naming D1-D3, D9 and D10. Add a one-line note under ADR-111
Question 6: the timer keeps its record in `RULE_STATE`. Docs gain a cron section in `configuration.md` and
`operations.md`, and corrections to `README.md`, `doc.go` and `definition.go`.

**D13. Usage zeros (item 9).** Carry `fire_every_n_events` on cron, `when` on cron actions, `$schedule.id`,
`$schedule.spec`, `@every` and the `TZ=` prefix, each at 0 uses. None costs code beyond the parser and `fire`, and
refusing them would add checks.

## Risks

- A process that dies between a tick's actions and its save loses that save: the next start reports one missed tick
  that ran, and a cooldown may not hold once. This is declared, as at the pin.
- Host-local time: a change of the host's zone moves every unprefixed schedule. This is documented.
- semteams: its integration test against `NewCronScheduler` and `RULE_SCHEDULES` changes at cutover; the old bucket
  is left behind (no migration). Its rule needs no change; enabling it live waits for PR 12.

## Merge order

After PR 10 (merged). It is independent of PR 12. If #761 lands first, merge `origin/main` before the final review.
