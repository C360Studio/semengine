# Proposal: rule-core-11-cron

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:675346e91a72

Track: `design`. Split plan PR 11. Changes `rule-definitions`, `rule-processor`, `rule-state` and
`rule-substitution`. Closes #790. Addresses #9.

## Why

The rule processor refuses enabled cron rules because it has no timer. semteams has one cron rule, its scheduled
Program Pulse. SemStreams fires cron rules from a second action loop with its gates in memory, a second bucket, a
second lifecycle owner and one serial lane. The owner ruled that cron runs on robfig/cron in the processor, with
missed ticks logged and counted from the rule's firing record and never replayed (#790 comment 7310413370).

## What changes

An enabled cron rule fires on its schedule from `Start` to `Stop`. Each admitted tick runs on the rule's keyed lane through
the same `fire` function as every other rule. Its cooldown, every-N count and `$schedule.last_fired_at` come from its
one `RULE_STATE` record, so they survive a restart. Missed ticks are reported once, at startup. Load refuses
fields that do not apply to the rule's type.

## Decisions you are making by approving

Approving accepts each decision as written unless you name another.

- A cross-provider judge rules on the design before code, as allowed by the owner's 2026-11-29 ruling.
- Use robfig/cron v3.0.1 in the processor, as the pin did; add it to `go.mod` (D1). No `RULE_TIMERS` stream.
- Keep a cron rule's firing state in its one `RULE_STATE` record, with no new field. Do not carry `ScheduleTracker`
  or `RULE_SCHEDULES` (D2).
- Let the processor own the timer: `Start` starts it last, `Stop` stops it first and joins each admitted tick through
  its actions and save, and a failed `Stop` can be retried on the first `Stop`'s completion signal (D3, ADR-113).
- Treat a missing record as a first start; any other startup read or decode error fails `Start`, naming the rule (D3).
- Admit ticks in order: a halted processor runs none; a tick that overlaps the rule's previous one is skipped; the
  rest go to the keyed pool, one lane per rule. A deleted or disabled rule has no timer entry (D4).
- For an admitted tick, read its record, treating absence as first use. On any other read error count the failure
  and run nothing. Otherwise call `fire(fireCron)` and save once with a revision fence, including cooldown and
  every-N outcomes. A failed save cannot undo an action (D5).
- Report missed ticks once, at startup: the scheduled instants after the record's `LastChecked` through the report
  time, up to 100, in a Warn line and a counter. A running timer does no gap scan; nothing is replayed (D6,
  ADR-031).
- Keep the pin's parser, `@every` and the time-zone prefix; a schedule with no zone runs in the processor's local
  zone. Refuse fields that do not apply to the rule's type (D7).
- Resolve `$schedule.id`, `$schedule.spec` and `$schedule.last_fired_at` without new exported surface (D8).
- Carry the tick, missed-tick and next-tick collectors, add a failure counter, and drop the pin's duration,
  registered, running and capped collectors (D9).
- Run one copy of each pack with cron rules, because every copy runs the actions (D10).
- Port ADR-031 with a header naming these changes, and add a note to ADR-111 Question 6 (D12).

## Impact

`processor/rule` (load, the timer, the tick, substitution, metrics, processor and drain wiring), `go.mod`, the rule
docs, two ADRs and the ledger. Estimate: about 550 production and 1,400 test lines. semteams changes one integration
test at cutover and needs PR 12 to enable its rule live (`notes/consumers.md`). semboids needs no change. Merge
`origin/main` first if #761 lands.
