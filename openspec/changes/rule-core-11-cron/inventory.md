# Inventory: rule-core-11-cron

Split plan PR 11 (#790), round 2, after the owner's ruling on #790 (comment 7309254871). Pin: SemStreams `8b99efe9`,
paths under `processor/rule/` unless named. Main: base `e7a31510`, paths under `processor/rule/` unless named. Read on
a clean copy of the pin (`git archive 8b99efe9`).

## 1. Size (pin, `wc -l`)

| Pin file | Lines | Carried | Not carried |
| --- | --- | --- | --- |
| `cron_rule.go` | 199 | field checks `:135-199` into `load.go` | robfig's parser `:31-33` (a grammar check replaces it, D7); `CronRule` and its 10 accessors `:44-130` (the loaded `Rule` holds the same) |
| `cron_scheduler.go` | 665 | the overlap skip `:526-541` (the rest of the gates is `fire`'s) | the robfig timer and its own `Start`/`Stop`/fence `:123-465`, `ownerLane` use, `Register`/`Deregister` `:151-215` (PR 12), the missed-fire walk `:286-365` (late deliveries are counted instead, D6), the dispatch loop `:567-665` (`fire` owns it) |
| `cron_substitution.go` | 89 | `$schedule.*` `:74-89` | the exported `ScheduleContext` (made unexported) |
| `schedule_tracker.go` | 248 | none (D2) | all: the record moves to `RULE_STATE` |
| `cron_metrics.go` | 293 | fires (as ticks, with `missed`) and next-fire, through `metric.RegisterOrGet`; one failures counter | duration, registered, missed, capped, running (D9) |
| `owner_lane.go` | (shared) | none (D4) | the scheduler's one serial lane |
| tests | 2,994 + `test_owner_proof_test.go` 186 | rewritten: 109 tests pass at the pin (§ 4) | 11 `time.Sleep` lines; 35 direct `s.fire(...)` calls |

Estimate on main: about 750 production lines and 1,800 test lines, against a guide of 3,000, including about 150
lines for `schedule.go`, our own parser and next-instant function (D7). No new module: the timer is the NATS server's,
through nats.go v1.55.0, already in `go.mod`, and robfig/cron is not carried.

## 2. Shape sweep (pin copy; disposition basis in brackets)

| # | Finding (pin `path:line`) | Disposition |
| --- | --- | --- |
| F1 | `cron_scheduler.go:567-640`: a second action loop beside the evaluator's, with its own deny check `:610` | **required**: cron calls PR 7's `fire` with `fireCron` (`fire.go:168`, `gatesFor` `:117-130`) [#9 shape ruling item 3; split.md "Issues" #28] |
| F2 | `cron_scheduler.go:491-517`: every-N count and cooldown stamp in memory (`tickCount`, `lastFiredNanos`), hydrated from `RULE_SCHEDULES` at `Start` `:286-365` | **required**: both live in the stored `FireState` (`state_tracker.go:66-85`), which `fire` reads and writes [#9 item 3; PR 7 forward on #790] |
| F3 | `schedule_tracker.go:52-248`: a second bucket holding one timestamp per rule | **required** drop [owner ruling on #703, comment 7163514285; target shape § 4]: the rule's one `RULE_STATE` record holds it (D2) |
| F4 | `cron_scheduler.go:42-64`, `:226-465`: a second lifecycle owner (own `Start`, `Stop`, fence, `startDone`, `stopping`, `stopped`) inside the processor's | not carried with the robfig timer [owner ruling]: the timer input is a jetstream input under the processor's lifecycle (D3) |
| F5 | `owner_lane.go`, used at `cron_scheduler.go:245`, `:260-270`: one goroutine runs every rule's dispatch in turn; the robfig callback waits for it | **required** to justify or replace [#9 item 4]: replaced by the keyed pool (D4) |
| F6 | `cron_scheduler.go:478-480`: `ready func() bool` bound to the graph-state kill switch | drop: PR 10 removed the kill switch (`2026-11-30-rule-core-10-entity-input/design.md` D10) |
| F7 | `cron_metrics.go:173-179`: `RegisterCounterVec` and kin are gone from main | **required**: `metric.RegisterOrGet` (`metric/registry.go:29`) [build; split.md PR 11] |
| F8 | `cron_scheduler.go:137`: `cronlib.New()` runs in the host's local time zone (probe P2); the server runs a schedule with no zone in UTC (`cron.go:56-58`) | a behaviour change, put to the judge (D7); a `CRON_TZ=` prefix keeps a zone |
| F9 | `cron_rule.go:27-30` says descriptors are `@hourly`...`@yearly`; the parser also takes `@every <duration>` and a `TZ=`/`CRON_TZ=` prefix (probe P1); main's `definition.go:65-68` repeats the narrower text | keep what both sides accept (C2), correct the text (D7) |
| F10 | Main: an expression rule with `actions` or `schedule` loads (`load.go:146-170` loads every list for every type; `checkExpressionRule` `:178-206` checks neither), so its `actions` never run; a cron rule with `conditions` loads too | **required** [AGENTS.md: fail closed]: refused at load (D7). Fixed here, so no separate issue |
| F11 | Main: `load.go:89-94` refuses an enabled cron rule (marked `shortcut`) | removed by this change |

No context stored in a struct, no `context.Background`/`TODO` in production, no `init` registration in the carried code.

## 3. Main's API against the pin's calls

| Pin call | Main |
| --- | --- |
| `ActionExecutorInterface.Execute` per action | `actionExecutor.fire(ctx, r, fireCron, st, ec, now)` (`fire.go:168`) |
| `ScheduleTracker.LastFiredAt` / `RecordFire` | `StateTracker.read` / `save` (`state_tracker.go:127-200`), key `<pack>.<rule>.<entity key>`, any literal key token |
| `CronScheduler.Start(runCtx)` from `Processor.run` | a jetstream input bound in `bindInputs` (`input.go:79-107`) under `start` (`processor.go:357-428`); `drain` stops it with the other inputs (`delivery.go:291-330`) |
| robfig `Cron.Schedule` | `natsclient.EnsureStream` (`natsclient/stream.go:148`) and a publish with nats.go's `jetstream.WithScheduleCron`, `WithScheduleEvery`, `WithScheduleTarget`, `WithScheduleTimeZone` (`jetstream_options.go:764-856`, v1.55.0) |
| `ExecutionContext.Schedule` (exported) | no field; `resolve` (`execution_context.go:216-229`) handles `$now`, `$entity.`, `$state.`, `$message.` |
| `metric.RegisterCounterVec` | `metric.RegisterOrGet` |
| `errs.WrapTransient` | same |
| `NewCronRule` in `config_validation.go:142-145` | `Load` (`load.go:69`) |

## 4. Pin probe and library probes

Go 1.26.4, darwin/arm64. Pin: `go test -count=1 -race -run 'Cron|Schedule|OwnerProof|TestOwner' ./processor/rule/`: ok,
109 tests pass, none skipped.

**The owner's comparison (C1, C2; `notes/probe-nats-cron.md`, source and raw output).** The server's parser
(`server/cron.go` at nats-server v2.15.3, copied verbatim, sha256 recorded) against the pin's robfig parser:

- C1, firing instants from 2026-01-01 to 2028-01-01, in UTC, America/New_York, Europe/London, Asia/Tokyo and
  Australia/Lord_Howe: 65 of 65 equal, 0 different. The schedules: semteams' `0 9 * * *` (731 instants in UTC); the
  pin's `0 9 * * MON`, `0 * * * *`, `* * * * *` (200,000 steps), `@hourly`, `@daily`, `@weekly`, `@monthly`,
  `@yearly`; and the stress cases `30 2 * * *` (skipped in New York's spring change), `30 1 * * *` (repeated in its
  autumn change), `0 0 1-7 * MON` (day-of-month or day-of-week) and `*/15 * * * *`. Translation: a rule's five fields
  gain a leading `0`; a descriptor passes through; a zone is a header.
- C2, accepted forms: both accept names (`mon`), `?`, `@annually`, `@midnight` and `@every 1h`; both refuse `7` for
  Sunday, `L`, `1#2`, `@reboot` and six fields. They differ only on `@every` under 1 s and a zone prefix, which the
  translation handles: the server refuses `@every 500ms`, and a zone travels as `Nats-Schedule-Time-Zone`. (Six
  fields are refused here as a rule's form translated to seven; sent untranslated they are the server's native form,
  which P6 uses.)
- C1 covers matching zones given to both parsers. With no zone the server uses UTC (`cron.go:56-58`) and robfig used
  the host's zone (P2), so an unprefixed schedule on a non-UTC host fires at other instants. The owner ruled this an
  accepted change (#790 comment 7309643473); it is not a comparison failure.
- Missed ticks: the pin fires none and logs a count capped at 100 (`cron_scheduler.go:286-365`); the server fires
  one catch-up after its own outage (#703 answer 5) and, with the processor away, keeps storing ticks (P6). Under the
  rulings a tick runs only when delivered within the grace window of an instant: a catch-up inside a later instant's
  window runs as that instant's tick, and any other late tick is counted (D5, D6).

**A processor outage with the server up (P6-P8).** The judge asked for this case; #703 covered a server outage only.
Single node, nats-server v2.15.3 in process, file storage.

- P6: a `* * * * * *` schedule on a limits stream with `MaxMsgsPerSubject` 3. Live ticks are read 1-3 ms after they
  are stored. After 6 s with no reader, the oldest ticks are gone, the newest 3 wait, and they are read 2 s, 1 s and
  0 s after they were stored. Each tick carries `Nats-Scheduler` (the schedule's subject) and `Nats-Schedule-Next`
  (its successor's instant). The schedule subject keeps its one message, and the first fire after publishing was
  stored 161 ms after its whole second.
- P7: a clean server restart keeps the unacknowledged ticks and the durable consumer, and the schedule keeps firing.
- P8: publishing the same schedule twice leaves one schedule message and the same cadence. Purging the subject, then
  publishing a new schedule, switches the cadence.
- P9: a tick read and not acknowledged, whose connection is then closed (the crash between the action and the
  acknowledgement), comes back on a new connection only once the acknowledgement wait has passed: with a 4 s wait,
  the second delivery came 4.002 s after the first, `num_delivered` 2.
- P10: the server stopped 19 s before a `*/20 * * * * *` schedule's first instant (11:30:20Z, no tick yet handled)
  and restarted 15 s after it. The catch-up tick was stored 249 ms after the restart, 15.261 s after the missed
  instant, with `Nats-Schedule-Next` 11:30:40Z, the following instant. No instant of the schedule lies within 10 s
  before its stored time, so D5 judges it late without any record.
- The server's `@every` next fire is the stored time rounded plus the interval, or now rounded plus the interval when
  that is past (`scheduler.go:334-350`), so a catch-up carries the same chain as an on-time tick (D5, D7).
- Not probed: a hard kill with ticks pending, a clustered stream, a leader change, power loss. The headers and
  timings above are observed, not promised (ADR-112).

Robfig probes P1-P5 (`notes/probe-robfig.md`) stay as the comparison's evidence for the pin's side.

## 5. Open issues and PRs

- `gh issue list --state open --search cron`: #790 (this), #703 (deadline timer, PR 14), #196 (lifecycleguard
  adoption; names `cron_scheduler.go:54`), #704, #9. `--search schedule`: also #484 and #821, which do not touch this
  code. This change closes #790. #196 stays open: D3 leaves no cron state machine to adopt it, which a comment records.
- `gh pr list --state open`: #826 (this claim) and Dependabot #760-#764. #761 bumps nats.go to 1.56.0, the client this
  change's scheduled messages go through; whichever merges second merges `origin/main` and reruns the probes' cases
  as integration tests.

## 6. ADRs

| ADR | Decides here | Disposition |
| --- | --- | --- |
| 031 (pin; not in `docs/adr`) | cron rules in the rule processor; last-fired records; missed fires log-only; POSIX 5-field; "no global cron daemon ... ride on JetStream / KV" | ported, with a header naming the changes (D12); the JetStream constraint is now met |
| 094 | rule definitions are the one live exception | cron rules join the boot set; live changes are PR 12's |
| 108, 113 | processor shell; `Start` context bounds `Start`; one run context ended in `Stop` | setup under `Start`'s context, cleanup on failure, ticks joined through acknowledgement before the run context ends (D3) |
| 110 | the write seam: caller-fenced `Update` | the tick's save is fenced like an evaluation's (`evaluation.go:197-222`) |
| 111 | durable execution; Question 6 calls `RULE_SCHEDULES` a tier-0 durable timer that ports | a one-line note under Question 6 (D12) |
| 112 | natsclient contract | new calls pass nats.go through (stream ensure, scheduled publish, subject purge, last message); every timing statement cites P6-P8 or #703, or says not promised |

## 7. Consumers and usage (#9 item 9)

Checked-in rule JSON, semteams `c8571b34`, semboids `37dbdb08`:

- Cron rules: 1, semteams `configs/rules/research/10-scheduled-program-pulse.json`, disabled on disk and enabled live
  through hot reload (PR 12). It uses `schedule` `0 9 * * *`, `cooldown` `20h` (described there as persisted across
  restarts), `$schedule.last_fired_at` (twice), `metadata`, and one `publish_agent` action (semteams' family).
- Zero: `fire_every_n_events` on a cron rule, `when` on a cron action, `$schedule.id`, `$schedule.spec`, `@every`, a
  `TZ=` prefix, a 6-field spec. The pin refused six fields; this change accepts them and refuses `@every` (D13).
- Go readers: semteams `cmd/semteams/research_loop_budget_integration_test.go:180-302` builds `NewCronScheduler`
  and reads `RULE_SCHEDULES`; it changes at semteams' cutover. The same file uses `@every 1s` at lines 203, 270 and
  382, which move to `* * * * * *` (`notes/consumers.md`). semboids: none.

## 8. Guidance that returns with the code

The pin's rule docs say nothing about cron (`grep -c cron` is 0 in all ten). ADR-031 is the guidance; the
docs gain a cron section in `processor/rule/docs/configuration.md` and `operations.md`.
