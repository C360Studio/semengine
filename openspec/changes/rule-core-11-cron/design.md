# Design: rule-core-11-cron

Split plan PR 11 (#790), round 2. Pin paths are SemStreams `8b99efe9`, `processor/rule/`; main paths are at base
`e7a31510`. Evidence: `inventory.md` (§ n, F n); probes C1-C2 and P6-P8 in `notes/probe-nats-cron.md`, and P1-P5 in
`notes/probe-robfig.md`.

## Context

- Round 1 proposed robfig/cron in the processor. The design judge answered "cannot decide" (PR #826 comment
  7302079607). The owner then ruled (#790 comment 7309254871): cron runs on NATS scheduled messages, as ruled on #703
  (comment 7163514285) and in the target shape ("A timer is a message"), with no robfig/cron and no in-process
  exception. A late tick does not fire; it is logged and counted as missed, which keeps ADR-031's log-only recovery.
  The syntax and missed-tick comparison comes first.
- **The comparison passes** (§ 4).
  - C1: nats-server v2.15.3's own parser (`cron.go`, copied verbatim) gives the same instants as the pin's robfig
    parser to 2028. That holds for 13 schedules in 5 zones (65 of 65 equal): semteams' `0 9 * * *`, every schedule in
    the pin's docs and tests, all five descriptors, and daylight-saving gaps and repeats. The rule's five fields gain a
    leading `0`, the descriptors pass through, and a zone becomes the `Nats-Schedule-Time-Zone` header.
  - C2: both sides refuse the same malformed forms. They differ only in what the translation handles: `@every` under
    1 s and a zone prefix. **One behaviour changes**: with no zone, NATS uses UTC (`cron.go:56-58`) and robfig used the
    host's local zone (P2). The product's rule is identical on a UTC host.
  - Missed ticks: the pin fired nothing for a missed tick and logged a count capped at 100. Under the ruling every
    late delivery is logged and counted, and none fires. The server sends late deliveries in two cases:
    - processor outage, server up: the schedule keeps firing, and each tick waits in the stream and arrives late with
      its stored time (P6);
    - server outage: the server sends one catch-up tick when it returns (#703 answer 5).
- The rest of main does not change: PR 7's `fire` with `fireCron` (`fire.go:117-199`), PR 9's jetstream delivery
  helper (heartbeat, settlement, live limit, halt, drain; `input.go:114-318`, `delivery.go:291-330`), and the stored
  record (`state_tracker.go:23-85`).

## Goals / Non-Goals

Goals: an enabled cron rule's actions fire at the instants its schedule names, from NATS scheduled messages, through
`fire`, with its firing state in its one `RULE_STATE` record. A late tick is reported and never run.

Non-goals: changing a cron rule while the processor runs (PR 12, #791); deadlines on the same stream (PR 14, #703);
`for_each` and the other ADR-031 deferred extensions.

## Decisions

**D1. The timer stream and its schedules.** The processor ensures the stream `RULE_TIMERS` at `Start`, through
`natsclient.EnsureStream`. Its subjects are `rule.timer.schedule.>` and `rule.timer.tick.>`. It allows message
schedules, uses limits retention, and has `MaxMsgsPerSubject` 100 and no age limit (target shape, "Costs").

- Each enabled cron rule owns one repeating schedule on `rule.timer.schedule.<pack>.<rule>`, targeting
  `rule.timer.tick.<pack>.<rule>`. Each tick subject keeps at most 100 ticks, which bounds how many missed ticks a
  rule can report, as the pin's cap of 100 did.
- At `Start`, before the inputs bind, the processor reconciles the pack's schedule subjects:
  - an unchanged schedule is left alone, so its pending tick and timing survive (P8);
  - a changed schedule is purged, then republished;
  - a schedule for a rule that is not enabled is purged, with its tick subject.

  Purging is the only way to cancel. An ordinary message on the subject comes back after a crash (#703 answer 3). A
  pack with no cron rule skips the reconcile when the stream is absent.
- The schedules are the pack's persistent desired state, not run resources. `Stop` and a failed `Start` leave them,
  so the server keeps ticking while the processor is down, and those ticks arrive late (D5).
- (b) A one-shot per tick, republished after each fire: more writes, and a gap whenever the processor is down.

**D2. One firing record per rule; the deliveries come from the stream.** The record lives in `RULE_STATE` at
`<pack>.<rule>.schedule`:

- `FiredAt` (cooldown, `$schedule.last_fired_at`) and `MatchCount` (every-N);
- `LastChecked` (the last tick handled);
- one new field, `NextTick`: the previous handled tick's `Nats-Schedule-Next` header, the instant the next tick is
  due (P6).

The stream is the only source of deliveries, and nothing in the stream is the record. There is no `ScheduleTracker`
and no `RULE_SCHEDULES` (target shape § 4).

**D3. The timer input and its lifecycle (ADR-113).** It is a jetstream input of its own kind on PR 9's delivery
helper. The durable consumer is `rule-<pack>-timer` on `rule.timer.tick.<pack>.>`, with explicit acknowledgement and
new ticks only on first creation. It is bound in `input.go`, the allowlisted file.

- `Start`'s context bounds the stream ensure, the reconcile and the bind. A failure there fails `Start`, and the
  existing cleanup stops and joins what was bound (`processor.go:350-352`, `lifecycle.Start` with `cleanup`).
- `Stop` uses the existing drain. The timer consumer drains with the other inputs. The join waits for each admitted
  tick through its actions, its save and its acknowledgement, and only then ends the run context. If `Stop`'s
  context ends first, it returns that error and keeps everything; a later `Stop` resumes the same waits.
- No separate scheduler type, lifecycle owner or `internal/lifecycleguard` copy.

**D4. Admission (item 4).** A delivery is checked in this order. A late tick is acknowledged and counted `missed`
(D5). A tick for a rule that is not enabled is acknowledged and counted. A tick that comes while the rule's previous
tick is still queued or running is acknowledged, logged at Warn and counted `inflight_skipped`. Anything else is
admitted to the keyed pool under `timer:<rule>`. A delivery that arrives after the processor stopped taking input
follows the existing halt path: it is left unsettled and reported interrupted, and after the restart it is late. The
keyed pool replaces the pin's single lane, so one slow rule no longer delays another (F5).

**D5. Late ticks, and what happens to an effect.**

- A tick is late when it is delivered more than its grace after it was due. The grace is the smaller of 10 s and half
  the rule's period, where the period is the tick's `Nats-Schedule-Next` minus its due time.
- It was due at the earlier of its stored time and the record's `NextTick`:
  - in a processor outage the stored time is on time and delivery is late (P6);
  - in a server outage the stored time itself is late, and `NextTick` holds the instant that was missed.
- The delivery check uses the stored time only. The lane check reads the record and also uses `NextTick`, so a
  backlog is counted missed before the overlap check and never as overlap.
- Observed lateness on time: 0-6 ms, at most about 250 ms on a schedule's first fire, and at most 470 ms after a
  server restart (#703, P6). None of this is promised (ADR-112), so the grace is generous.
- An admitted tick runs at most once. It is one read, `fire(fireCron)`, one save of the record fenced at the
  revision read (ADR-110), then an acknowledgement.
  - The fence cannot undo an effect. A failed save is logged at Error, counted, and the tick is acknowledged anyway,
    so the record lacks that fire, and a cooldown may not hold once.
  - A crash after the actions and before the acknowledgement brings the tick back after the ack wait (30 s), which is
    more than the grace. So the redelivery is late, is counted missed, and is not run again.
  - A failed read runs nothing, and the tick is acknowledged and counted.
- A reconcile that changes or adds a schedule clears that rule's `NextTick`, so a stale value cannot make a tick
  late.

**D6. Missed ticks are counted as they arrive.** Each late delivery is logged at Warn, with its stored time and due
time, and counted. The server sends at most 100 per rule after a processor outage (D1), and one after a server
outage, so a long server outage counts as one. That undercount is declared. There is no scan at `Start`.

**D7. Load (no I/O, no parser library).**

- A small check in `processor/rule` accepts the server's grammar for a rule's five fields: `*`, `?`, numbers, month
  and day names, ranges, steps and lists, within each field's bounds.
- It also accepts the descriptors `@yearly`, `@annually`, `@monthly`, `@weekly`, `@daily`, `@midnight` and `@hourly`,
  `@every <duration>` of at least 1 s, and an optional `CRON_TZ=`/`TZ=` prefix naming a zone `time.LoadLocation`
  knows. A zone with `@every` is refused, as the server refuses it.
- `TestScheduleCheckMatchesServer` publishes a corpus to a real server and checks that load and the server accept and
  refuse the same specs. The server refuses an invalid pattern at publish (`stream.go:6930`, `:5881-5895` at
  v2.15.3, read from the source; the test proves it).
- With no zone a schedule runs in UTC.
- Field refusals as in round 1: cron refuses `conditions`, `on_enter`, `on_exit`, `while_true`, `on_recovery`,
  `rerun_on_recovery`, `max_iterations`, `entity.pattern` and a `logic` of `or`. An expression rule refuses
  `schedule` and `actions` (F10). A cron `when` may not read `$entity.`, `$message.`, `$prev.` or `$state.`.
- The enabled-cron shortcut goes (F11). A cron-only pack needs no input port.

**D8. `$schedule.*`** as in round 1: `id`, `spec` and `last_fired_at` (RFC 3339 UTC, empty before the first fire),
resolved from an unexported field. There is no new exported surface.

**D9. Metrics (`metric.RegisterOrGet`).**

- `semengine_rule_cron_ticks_total{pack_id,rule_id,status}`: `success`, `error`, `denied`, `cooldown_skipped`,
  `every_n_skipped`, `inflight_skipped` or `missed`.
- `semengine_rule_cron_failures_total{pack_id,reason}`: `read`, `save`, `panic` or `unknown_rule`.
- `semengine_rule_cron_next_tick_timestamp_seconds{pack_id,rule_id}`, from each tick's header. `Stop` removes it.

**D10. Copies of a pack.** Copies share the durable consumer, so each tick is delivered to one copy. The overlap
skip holds within one copy only, and the fenced save refuses the second of two overlapping ticks on different
copies after its actions ran. Running one copy is recommended, not required. This is documented.

**D11. Proofs.**

- Unit:
  - `TestCheckSchedule` and `TestScheduleHeaders` (translation and zone header).
  - `TestTickLateness`: due time, grace, and both outage shapes.
  - `TestTickStep`: cooldown, every-N, deny, and the record's fields.
  - `TestLoadCronRule`, `TestExpressionRuleRefusesCronFields`, `TestCronWhenPathCheck` and
    `TestScheduleSubstitution`.
- Integration:
  - `TestScheduleCheckMatchesServer`.
  - `TestCronRuleFires`.
  - `TestTimerReconcile`: unchanged schedule kept at the same sequence, changed one replaced, disabled one purged.
  - `TestCronRestartWithPendingTick`: the existing schedule kept; a tick stored while the processor was stopped is
    delivered, counted missed, and its action is not called; the next on-time tick fires.
  - `TestCronServerOutageTickMissed`: own server, restarted.
  - `TestCronStateSurvivesRestart` and `TestCronTickSaveFails`.
  - `TestStopFinishesHeldCronFire`: the action is held, a first `Stop` under a cancelled context returns its error,
    and once the action is released its context was live, the record is saved, nothing is left pending, and a second
    `Stop` returns nil.
  - `TestStartFailsOnForeignTimerStream`: a `RULE_TIMERS` without schedules fails `Start` naming the stream, and
    nothing stays bound.
  - `TestCronTickAdmission`: overlap, unknown rule, and halt.
  - `TestCronMetrics`, and the lifecycle suite with a cron rule.
- No new generated check: the gates' laws are `fire`'s, already generated.

**D12. ADRs and docs.** Port ADR-031 with a header naming the changes:

- the timer is a NATS scheduled message;
- the firing record lives in `RULE_STATE`, apart from the stream that delivers the ticks;
- with no zone, a schedule runs in UTC;
- a late tick is counted missed as it arrives.

ADR-111 Question 6 gets a one-line note. The docs get a cron section in `configuration.md` and `operations.md`.

**D13. Usage zeros.** Carry `fire_every_n_events` and `when` on cron, `$schedule.id`/`spec`, `@every` and the zone
prefix, each used by no checked-in rule. Each is checked at load or passed to the server, with no added mechanism.

## Risks

- Not probed: a clustered stream, a leader change and power loss (#703). A schedule purged from the stream by
  operator action stops silently until the next `Start` reconciles it.
- UTC by default: a deployment on a non-UTC host whose rules mean local time must add a zone prefix. semteams'
  containers run in UTC.
- semteams: its integration test against `NewCronScheduler` and `RULE_SCHEDULES` changes at cutover, and the old
  bucket is left behind. Enabling its rule live waits for PR 12.

## Merge order

After PR 10 (merged), independent of PR 12. PR 14 adds deadlines to `RULE_TIMERS`. If #761 lands first, merge
`origin/main` before the final review.
