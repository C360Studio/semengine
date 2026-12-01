# Inventory: rule-core-11-cron

Split plan PR 11 (#790). Pin: SemStreams `8b99efe9`, paths under `processor/rule/` unless named. Main: base
`e7a31510`, paths under `processor/rule/` unless named. Read on a clean copy of the pin (`git archive 8b99efe9`).
Round 5: written for the round-1 design and kept for robfig by the owner's ruling (#790 comment 7310413370).

## 1. Size (pin, `wc -l`)

| Pin file | Lines | Carried | Not carried |
| --- | --- | --- | --- |
| `cron_rule.go` | 199 | parser `:31-33`; checks `:135-199` into `load.go` | `CronRule` and its 10 accessors `:44-130` (the loaded `Rule` holds the same) |
| `cron_scheduler.go` | 665 | tick gates `:477-551` (inflight only; the rest is `fire`); missed-fire walk `:336-363` | own `Start`/`Stop`/fence `:226-465`, `ownerLane` use, `Register`/`Deregister` `:151-215` (PR 12), the dispatch loop `:567-665` (`fire` owns it) |
| `cron_substitution.go` | 89 | `$schedule.*` `:74-89` | the exported `ScheduleContext` (made unexported) |
| `schedule_tracker.go` | 248 | none (D2) | all: the record moves to `RULE_STATE` |
| `cron_metrics.go` | 293 | three of seven collectors, through `metric.RegisterOrGet` | duration, registered, capped, running (D9) |
| `owner_lane.go` | (shared) | none (D4) | the scheduler's one serial lane |
| tests | 2,994 + `test_owner_proof_test.go` 186 | rewritten: 109 tests pass at the pin (§ 4) | 11 `time.Sleep` lines; 35 direct `s.fire(...)` calls |

Estimate on main: about 550 production lines and 1,400 test lines, against a guide of 3,000.

## 2. Shape sweep (pin copy; disposition basis in brackets)

| # | Finding (pin `path:line`) | Disposition |
| --- | --- | --- |
| F1 | `cron_scheduler.go:567-640`: a second action loop beside the evaluator's, with its own deny check `:610` | **required**: cron calls PR 7's `fire` with `fireCron` (`fire.go:168`, `gatesFor` `:117-130`) [#9 shape ruling item 3; split.md "Issues" #28] |
| F2 | `cron_scheduler.go:496-517`: every-N count and cooldown stamp in memory (`tickCount`, `lastFiredNanos`), hydrated from `RULE_SCHEDULES` at `Start` `:286-365` | **required**: both live in the stored `FireState` (`state_tracker.go:66-85`), which `fire` reads and writes [#9 item 3; PR 7 forward on #790] |
| F3 | `schedule_tracker.go:52-248`: a second bucket holding one timestamp per rule | optional; recommended drop (D2): `FireState.FiredAt` and `MatchState.LastChecked` hold the same facts in the one record (target shape: one stored state record) |
| F4 | `cron_scheduler.go:42-64`, `:226-465`: a second lifecycle owner (own `Start`, `Stop`, fence, `startDone`, `stopping`, `stopped`) inside the processor's | optional; recommended fold into the run state (D3); otherwise `internal/lifecycleguard` [split.md PR 11 correction] |
| F5 | `owner_lane.go`, used at `cron_scheduler.go:245`, `:260-270`: one goroutine runs every rule's dispatch in turn; the robfig callback waits for it | **required** to justify or replace [#9 item 4]: replaced by the keyed pool (D4) |
| F6 | `cron_scheduler.go:478-480`: `ready func() bool` bound to the graph-state kill switch | drop: PR 10 removed the kill switch (`2026-11-30-rule-core-10-entity-input/design.md` D10) |
| F7 | `cron_metrics.go:173-179`: `RegisterCounterVec` and kin are gone from main | **required**: `metric.RegisterOrGet` (`metric/registry.go:29`) [build; split.md PR 11] |
| F8 | `cron_scheduler.go:137`: `cronlib.New()` runs in the host's local time zone (probe P2) | keep, documented (D7) |
| F9 | `cron_rule.go:27-30` says descriptors are `@hourly`...`@yearly`; the parser also takes `@every <duration>` and a `TZ=`/`CRON_TZ=` prefix (probe P1); main's `definition.go:65-68` repeats the narrower text | keep the parser, correct the text (D7) |
| F10 | Main: an expression rule with `actions` or `schedule` loads (`load.go:146-170` loads every list for every type; `checkExpressionRule` `:178-206` checks neither), so its `actions` never run; a cron rule with `conditions` loads too | **required** [AGENTS.md: fail closed]: refused at load (D7). Fixed here, so no separate issue |
| F11 | Main: `load.go:89-94` refuses an enabled cron rule (marked `shortcut`) | removed by this change |

No context stored in a struct, no `context.Background`/`TODO` in production, no `init` registration in the carried code.

## 3. Main's API against the pin's calls

| Pin call | Main |
| --- | --- |
| `ActionExecutorInterface.Execute` per action | `actionExecutor.fire(ctx, r, fireCron, st, ec, now)` (`fire.go:168`) |
| `ScheduleTracker.LastFiredAt` / `RecordFire` | `StateTracker.read` / `save` (`state_tracker.go:127-200`), key `<pack>.<rule>.<entity key>`, any literal key token |
| `CronScheduler.Start(runCtx)` from `Processor.run` | `start` builds the run state (`processor.go:357-428`); `drain` stops it (`delivery.go:291-330`) |
| `ExecutionContext.Schedule` (exported) | no field; `resolve` (`execution_context.go:216-229`) handles `$now`, `$entity.`, `$state.`, `$message.` |
| `metric.RegisterCounterVec` | `metric.RegisterOrGet` |
| `errs.WrapTransient` | same |
| `NewCronRule` in `config_validation.go:142-145` | `Load` (`load.go:69`) |

## 4. Pin probe and library probes

Go 1.26.4, darwin/arm64. Pin: `go test -count=1 -race -run 'Cron|Schedule|OwnerProof|TestOwner' ./processor/rule/`: ok,
109 tests pass, none skipped. Library probes P1-P5 against `robfig/cron/v3` v3.0.1 (the pin's `go.mod:16`): source and
raw output in `notes/probe-robfig.md`.

- P1: the pin's parser accepts `0 9 * * *`, `@daily`, `@every 1s`, `@every 90m`, `0 9 * * MON-FRI`,
  `TZ=UTC 0 9 * * *`, `CRON_TZ=Asia/Tokyo 0 9 * * *`; refuses a 6-field spec, `@reboot`, `*/0 * * * *` and `""`.
- P2: `cronlib.New()` uses `time.Local`; `Schedule.Next` keeps the location of the time it is given.
- P3: `Cron.Stop()` returns a context that ends only once a running job has returned.
- P4: a job still running at its next tick is started again: robfig does not skip an overlap.
- P5: robfig's ticker runs on `testing/synctest`'s fake clock (three hourly ticks in three fake hours, 0 s real).

The NATS probes of rounds 2-4 (C1, C2, P6-P10 in `notes/probe-nats-cron.md`) are kept as history. The design relies
on none of them, and no other library timing is relied on. One robfig statement is read from source, not probed:
`Stop` on a stopped timer only waits for its callbacks again (`cron.go:323-336`, v3.0.1).

## 5. Open issues and PRs

- `gh issue list --state open --search cron`: #790 (this), #703 (deadline timer, PR 14), #196 (lifecycleguard
  adoption; names `cron_scheduler.go:54`), #704, #9. `--search schedule`: also #484 and #821, which do not touch this
  code. This change closes #790. #196 stays open: D3 leaves no cron state machine to adopt it, which a comment records.
- `gh pr list --state open`: #826 (this claim) and Dependabot #760-#764. #761 (nats.go 1.56.0) touches `go.mod`, as
  this change does; whichever merges second merges `origin/main`.

## 6. ADRs

| ADR | Decides here | Disposition |
| --- | --- | --- |
| 031 (pin; not in `docs/adr`) | cron rules in the rule processor; last-fired records; missed fires log-only; POSIX 5-field | ported, with a header naming the changes (D2, D3, D12) |
| 094 | rule definitions are the one live exception | cron rules join the boot set; live changes are PR 12's |
| 108, 113 | processor shell; `Start` context bounds `Start`; one run context ended in `Stop` | the timer runs under the run context and is joined before it ends (D3) |
| 110 | the write seam: caller-fenced `Update` | the tick's save is fenced like an evaluation's (`evaluation.go:197-222`) |
| 111 | durable execution; Question 6 calls `RULE_SCHEDULES` a tier-0 durable timer that ports | a one-line note under Question 6: the timer is in process, its record in `RULE_STATE`; deadlines stay on NATS (D12) |
| 112 | natsclient contract | no new NATS call |

## 7. Consumers and usage (#9 item 9)

Checked-in rule JSON, semteams `c8571b34`, semboids `37dbdb08`:

- Cron rules: 1, semteams `configs/rules/research/10-scheduled-program-pulse.json`, disabled on disk and enabled live
  through hot reload (PR 12). It uses `schedule` `0 9 * * *`, `cooldown` `20h` (described there as persisted across
  restarts), `$schedule.last_fired_at` (twice), `metadata`, and one `publish_agent` action (semteams' family).
- Zero: `fire_every_n_events` on a cron rule, `when` on a cron action, `$schedule.id`, `$schedule.spec`, `@every`, a
  `TZ=` prefix, a 6-field spec.
- Go readers: semteams `cmd/semteams/research_loop_budget_integration_test.go:180-302` builds `NewCronScheduler`
  and reads `RULE_SCHEDULES`; it changes at semteams' cutover. Its `@every 1s` fixtures (lines 203, 270, 382) keep
  loading (`notes/consumers.md`). semboids: none.

## 8. Guidance that returns with the code

The pin's rule docs say nothing about cron (`grep -c cron` is 0 in all ten). ADR-031 is the guidance; the
docs gain a cron section in `processor/rule/docs/configuration.md` and `operations.md`.
