# Design: rule-core-11-cron

Split plan PR 11 (#790), round 4: design question 1.2 settled by the owner. Pin paths are SemStreams `8b99efe9`,
`processor/rule/`; main paths are at base `e7a31510`. Evidence: `inventory.md` (§ n, F n); probes C1-C2 and P6-P10 in
`notes/probe-nats-cron.md`, and P1-P5 in `notes/probe-robfig.md`.

## Context

- **Rulings.**
  - Round 1 (robfig in the processor) got "cannot decide" (PR #826 comment 7302079607). The owner then ruled (#790
    comment 7309254871): cron runs on NATS scheduled messages (#703 comment 7163514285; target shape "A timer is a
    message"), and a late tick is logged and counted as missed and never fires (ADR-031's log-only recovery).
  - Round 2 got "cannot decide" (comment 7309610682) because the UTC default changes when an unprefixed rule fires on
    a non-UTC host. The owner ruled (#790 comment 7309643473): a schedule with no zone runs in UTC; a rule names its
    zone when it wants local time, and the docs say so with an example; this is an accepted behaviour change.
  - Round 3 got "cannot decide" (comment 7309965550): may a catch-up delivery that lands inside a later instant's
    grace window run? The owner ruled (#790 comment 7310038103): a tick runs only when it is delivered within the grace
    window of a scheduled instant, and any later tick is counted as missed. A catch-up that lands inside a later
    instant's window is that instant's on-time tick, and it runs. Nothing promises that every catch-up is suppressed.
  - These three rulings settle design question 1.2.
- **What the comparison proves (§ 4).**
  - C1: with the same zone given to both parsers, the server's `parseCron` (v2.15.3, copied verbatim) and the pin's
    robfig parser agree on every instant to 2028. That covers 13 schedules in 5 zones (65 of 65): semteams'
    `0 9 * * *`, the pin's schedules, all descriptors, and daylight-saving gaps and repeats.
  - C1 does not cover an unprefixed schedule on a non-UTC host. The two defaults differ there (P2; `cron.go:56-58`),
    and that is the ruled behaviour change. Example: on a New York host on 2027-01-15, the pin fires semteams' rule at
    14:00 UTC; this design fires it at 09:00 UTC unless the rule says `CRON_TZ=America/New_York 0 9 * * *`.
  - C2: both sides refuse the same malformed forms. The server refuses `@every` under 1 s, which robfig accepted.
- **Earlier open points, now answered:**
  - a catch-up delivery after a server outage: D5 and D6 state the ruled observed-time rule, with both placements
    tested;
  - a tick stored before the first consumer exists: D1;
  - a stale `NextTick` after a backlog: there is no such field;
  - the at-most-once claim: narrowed in D5 and D10 to an unsettled delivery, with P9, and the timer consumer's timing
    fixed in D3.
- Unchanged from main: PR 7's `fire` with `fireCron` (`fire.go:117-199`); PR 9's jetstream delivery helper (heartbeat,
  settlement, live limit, halt, drain; `input.go:114-318`, `delivery.go:291-330`); the stored record
  (`state_tracker.go:23-85`).

## Goals / Non-Goals

Goals: an enabled cron rule's actions fire at its schedule's instants from NATS scheduled messages, through `fire`,
with its firing state in its one `RULE_STATE` record. A tick runs only when it is delivered within the grace window
of a scheduled instant; any later tick is logged and counted as missed.

Non-goals: changing a cron rule while the processor runs (PR 12, #791); deadlines on the same stream (PR 14, #703);
`for_each` and the other ADR-031 deferred extensions.

## Decisions

**D1. The timer stream, the consumer, then the schedules.**

- `Start`, under its context, ensures the stream `RULE_TIMERS` through `natsclient.EnsureStream`. Its subjects are
  `rule.timer.schedule.>` and `rule.timer.tick.>`. It allows message schedules, uses limits retention, keeps at most
  100 messages per subject, and has no age limit (target shape, "Costs").
- Next it binds the timer input: the durable consumer `rule-<pack>-timer` on `rule.timer.tick.<pack>.>`, with explicit
  acknowledgement and deliver-new. A consumer that already exists keeps its place, so pending ticks come back (P7).
- Only then does it reconcile the pack's schedules:
  - an unchanged schedule is left alone (P8);
  - a changed one is purged and published again;
  - a schedule for a rule that is not enabled is purged, with its tick subject.

  Purging is the only reliable cancel (#703 answer 3).
- Because the consumer exists before any schedule is published, no tick is stored ahead of it. If `Start` fails after
  that, the durable keeps the ticks for the next `Start`, where they arrive late (D5).
- Schedules outlive `Stop`, so ticks keep arriving while the processor is down. Each tick subject keeps at most 100,
  which caps the missed count, as the pin's cap of 100 did.
- Not promised: if an operator deletes the consumer or the stream, ticks stored before the processor recreates it are
  lost, and not counted.
- (b) Deliver-all on first creation: it would replay old ticks only to count them missed.

**D2. One firing record per rule, apart from the deliveries.** `RULE_STATE` at `<pack>.<rule>.schedule` holds
`FiredAt` (cooldown, `$schedule.last_fired_at`), `MatchCount` (every-N) and `LastChecked`. There is no new field. The
stream is the only source of deliveries, and nothing in it is the record. There is no `ScheduleTracker` and no
`RULE_SCHEDULES`.

**D3. Lifecycle (ADR-113).** The timer input runs on PR 9's delivery helper and is bound in `input.go`, the allowlisted
file.

- `Start`'s context bounds the ensure, the bind and the reconcile. A failure fails `Start`, and the existing cleanup
  stops and joins what was bound (`processor.go:350-352`).
- `Stop` drains the timer input with the other inputs. It joins each admitted tick through its actions, its save and
  its acknowledgement before the run context ends. When `Stop`'s context ends first, it returns that error and keeps
  everything, and a later `Stop` resumes the same waits.
- The timer consumer's settings are fixed in code and read from no port: explicit acknowledgement, deliver-new, an ack
  wait of 30 s, and no backoff list. The `ack_wait` and other settings of the pack's jetstream input ports do not
  reach it.
  `TestTimerConsumerPrecedesSchedules` reads the durable's configuration back from the server and checks each.
- The timer path settles a delivery only by acknowledging it, or leaves it unsettled on halt. It never naks, so the
  retry policy of the message inputs is not used. An explicit nak can make the server redeliver sooner than the ack
  wait, which D5's redelivery argument does not cover.
- There is no separate scheduler type or lifecycle owner.

**D4. Admission, all at delivery, in order.**

1. A late tick (D5) is acknowledged, logged at Warn and counted `missed`.
2. A tick for a rule that is not enabled is acknowledged and counted under `unknown_rule`.
3. A tick that arrives while the same rule's previous tick is queued or running is acknowledged and counted
   `inflight_skipped`.
4. Any other tick goes to the keyed pool under `timer:<rule>`.

A delivery after the processor stopped taking input follows the existing halt path: it stays unsettled, and after the
restart it is late. The keyed pool replaces the pin's single lane (F5).

**D5. When a tick runs: the observed-time rule (owner ruling 7310038103).**

- At delivery, each tick is judged on its own stored time `T` (server clock), its delivery time `R` (processor clock)
  and its rule's schedule. No stored state is read.
- Its instant `D` is the latest instant of the schedule at or before `T`. Its grace `g` is the smaller of 10 s and half
  the gap from `D` to the schedule's next instant.
- **A tick runs only when it is delivered within the grace window of its instant: `R - D <= g`.** Any later tick is
  counted as missed and runs no action.
- What this decides:
  - On time, `T - D` was at most 250 ms in every probe run (P6, P7 and #703), and delivery is within milliseconds.
  - **A catch-up after a server outage is judged like any other delivery. It is not always suppressed.** The server
    stores one catch-up shortly after it returns (P10: 249 ms after the restart), and its header names the following
    instant.
    - When it is stored outside every instant's window, it is missed. P10: schedule `*/20 * * * * *`, instant
      11:30:20Z missed, catch-up stored at 11:30:35.261Z. `D` is 11:30:20Z and `R - D` is over 15 s, more than
      `g` (10 s).
    - When it is stored inside a later instant's window, it is that instant's on-time tick and runs. The judge's
      example: the server down from before 11:30:20Z through 11:30:40Z, catch-up stored at 11:30:41Z. `D` is 11:30:40Z
      and `R - D` is about 1 s, so it runs as 11:30:40Z's tick. The missed 11:30:20Z is not counted (D6).
  - After a processor outage, every queued tick whose instant is more than `g` old on delivery is missed (P6). A
    queued tick younger than `g` when the processor returns runs, as the owner's rule says. Each tick is judged alone,
    so the first live tick after a backlog runs, and no stored state can go stale.
  - A redelivery after a crash comes back only after the ack wait (P9). The timer's ack wait is 30 s (D3), more than
    any `g`, so a redelivered tick is late and its actions do not run again.
- `@every` is refused (D7): its next fire is `now` rounded plus the interval (`scheduler.go:334-350`), so its instants
  are not fixed by the schedule and `D` could not be computed.
- The instants come from `schedule.go` (D7), our own code.
- **What "at most once" means, and where it stops.** On one stream and its durable consumer, an admitted tick's
  actions run at most once for an **unsettled** delivery. That covers a crash between the actions and the
  acknowledgement, a restart, and copies, because the server redelivers an unsettled tick only after the ack wait. P9
  shows this on a second connection, the stand-in for another process. The actions run in order, so a crash part-way
  leaves the rest unrun.
- **Not promised.**
  - Suppressing every catch-up: one that lands inside a later instant's window runs.
  - Redelivery timing after an explicit nak, which can be sooner; the timer path never naks (D3).
  - The ack wait's redelivery timing is observed on one node (P9), not on a clustered stream or across a leader
    change.
  - A processor clock more than `g` ahead of the server's turns on-time ticks into missed ones. That fails closed and
    is counted, and the Warn line names `R - D`.
  - A processor clock behind the server's by more than the ack wait less `g` (20 s at least) can make a redelivery
    look on time, so its actions could run again.
  - Two stored ticks for one instant would both run; the server was not seen to do this.
  - A save that fails after the actions (counted under `save`) leaves `FiredAt` unset, so a cooldown may not hold once.
  - A redelivery of a tick that did fire is counted missed again.

**D6. Missed ticks are counted as they arrive.** A tick that misses its window is logged at Warn with `T`, `R` and its
instant `D`, counted `missed`, and acknowledged. What the count covers:

- A processor outage yields at most 100 per rule, the stream's cap per subject.
- A server outage yields at most one, its catch-up, and none when the catch-up runs as a later instant's tick.
- Instants the server skipped while it was down are not counted (declared undercount).

There is no scan at `Start`, and nothing promises that every catch-up is suppressed.

**D7. Schedules: syntax, zone and instants (owner ruling 7309643473).**

- `schedule.go`, unexported and our own code (not robfig), parses a schedule into field sets and computes the next
  instant. `Load` uses it with no I/O, and D5 uses it for lateness.
- Accepted forms:
  - the five POSIX fields;
  - the server's native six fields, seconds first;
  - the descriptors `@yearly`, `@annually`, `@monthly`, `@weekly`, `@daily`, `@midnight`, `@hourly`;
  - a `CRON_TZ=`/`TZ=` prefix naming a zone that `time.LoadLocation` knows.

  Five fields are published with a leading `0`, and the zone is sent as `Nats-Schedule-Time-Zone`.
- Refused: `@every` in any form (D5), which the server itself accepts at 1 s or more, `@reboot`, `L`, `#`, `7` for
  Sunday, and any other field count.
- **With no zone, a schedule runs in UTC.** The docs show `CRON_TZ=America/New_York 0 9 * * *`.
- The six-field form, with no product use, is accepted because it is the server's native form and the only sub-minute
  form left once `@every` goes. The integration tests use it (`*/10 * * * * *`, so `g` is 5 s).
- Field refusals, the `when` path check, and refusing `schedule` and `actions` on expression rules are unchanged from
  round 1 (F10). The enabled-cron shortcut goes (F11). A cron-only pack needs no input port.
- (b) Keep `@every` and declare that its catch-up may fire: against the ruling.

**D8. `$schedule.*`**: `id`, `spec` and `last_fired_at` (RFC 3339 UTC, empty before the first fire), resolved from an
unexported field. There is no new exported surface.

**D9. Metrics (`metric.RegisterOrGet`).**

- `semengine_rule_cron_ticks_total{pack_id,rule_id,status}`, where status is `success`, `error`, `denied`,
  `cooldown_skipped`, `every_n_skipped`, `inflight_skipped` or `missed`.
- `semengine_rule_cron_failures_total{pack_id,reason}`, where reason is `read`, `save`, `panic` or `unknown_rule`.
- `semengine_rule_cron_next_tick_timestamp_seconds{pack_id,rule_id}`, which `Stop` removes.

**D10. Copies of a pack.**

- Copies share the durable consumer, so each tick is delivered to one copy at a time. D5's at-most-once holds across
  copies.
- The overlap skip holds within one copy only. Two consecutive ticks may run at once on two copies; the second save
  is then refused (fenced), so its cooldown and every-N count are not kept.
- One copy is recommended, and the docs say why.

**D11. Proofs.**

- Unit:
  - `TestScheduleParse` and `TestScheduleNext`, against hand-computed instants: semteams' rule in UTC and in New York,
    and New York's 2027 spring gap and autumn repeat.
  - `TestScheduleHeaders`.
  - `TestTickLateness`: on time; late delivery; both catch-up placements from the judge's example (stored at
    11:30:35.261Z, missed; stored at 11:30:41Z, runs as 11:30:40Z); a backlog followed by a live tick; a queued tick
    younger than `g`.
  - `TestTickStep`.
  - The load and substitution tests of round 1.
- Integration:
  - `TestScheduleCheckMatchesServer`: accept and refuse parity, with one expected divergence: the server accepts
    `@every 1h` and `Load` refuses it. Each fired tick's `Nats-Schedule-Next` equals our next instant.
  - `TestCronRuleFires`.
  - `TestTimerConsumerPrecedesSchedules`: the consumer is created before the first schedule message is stored, and its
    configuration read back has explicit acknowledgement, deliver-new, an ack wait of 30 s and no backoff, with a
    jetstream input port declaring another `ack_wait` in the same pack.
  - `TestTimerReconcile`.
  - `TestCronRestartWithPendingTick`: the backlog is counted missed and its actions are not called; the first live
    tick fires, and the record's `FiredAt` is that tick's time.
  - The two restart placements (own server, restarted, each judged on the catch-up's stored time as read back):
    - `TestCronCatchUpOutsideWindowMissed`: restarted more than `g` after the missed instant and before the next; the
      catch-up is counted missed and the action is not called (P10).
    - `TestCronCatchUpInLaterWindowRuns`: down through a later instant and restarted inside its window; the catch-up
      runs as that instant's tick, and the record's `FiredAt` is its time.
  - `TestCronRedeliveryNotRun`: the action is held, the connection is cut before the acknowledgement so the delivery
    stays unsettled, and the action is called once.
  - `TestCronStateSurvivesRestart`, `TestCronTickSaveFails`, `TestStopFinishesHeldCronFire`,
    `TestStartFailsOnForeignTimerStream`, `TestCronTickAdmission` (overlap, unknown rule, halt), `TestCronMetrics`,
    and the lifecycle suite with a cron rule.
- No new generated check: the gates' laws are `fire`'s, already generated.

**D12. ADRs and docs.**

- Port ADR-031 with a header:
  - the timer is a NATS scheduled message;
  - the firing record lives in `RULE_STATE`, apart from the deliveries;
  - with no zone, a schedule runs in UTC;
  - a tick runs only when delivered within the grace window of an instant, so a catch-up may run as a later
    instant's tick, and any later tick is counted missed;
  - `@every` is refused and seconds are accepted.
- Add a one-line note to ADR-111 Question 6.
- Add cron sections to `configuration.md` (zones, with the example) and `operations.md`.

**D13. Usage zeros.** Carried: `fire_every_n_events` and `when` on cron, `$schedule.id`/`spec`, the zone prefix. Not
carried: `@every` (D5). Added: the seconds field (D7).

## Risks

- Not probed: a hard kill with ticks pending, a clustered stream, a leader change, power loss. Clock skew beyond `g`
  between the processor host and the server makes ticks missed (D5).
- semteams: its integration test against `NewCronScheduler` and `RULE_SCHEDULES` changes at cutover; the old bucket is
  left behind. Its fixtures with `@every 1s` move to `* * * * * *` (`notes/consumers.md`). A rule that meant
  host-local time on a non-UTC host must name its zone.

## Merge order

After PR 10 (merged), independent of PR 12. PR 14 adds deadlines to `RULE_TIMERS`. If #761 lands first, merge
`origin/main` before the final review.
