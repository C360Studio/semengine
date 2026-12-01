# Proposal: rule-core-11-cron

Approved-by:

Track: `design`. Split plan PR 11. Changes `rule-definitions`, `rule-processor` and `rule-substitution`. Closes #790.
Addresses #9.

## Why

The rule processor refuses enabled cron rules because it has no timer. semteams has one cron rule, its scheduled
Program Pulse. SemStreams fires cron rules through a second action loop that keeps its own gates in memory, a second
bucket for last-fired times, and a second lifecycle owner inside the processor. It runs every rule's actions on one
serial lane.

## What changes

An enabled cron rule fires its actions on its schedule from `Start` to `Stop`. Each tick runs on the rule's keyed
lane and goes through the same `fire` function as every other rule. Its cooldown, every-N count and
`$schedule.last_fired_at` come from the rule's one record in `RULE_STATE`, so they survive a restart. Missed ticks
are reported at `Start`. Load refuses fields that cannot apply to the rule's type.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A cross-provider judge rules on the design before code, as allowed by the owner's 2026-11-29 ruling.
- Keep robfig/cron in the processor rather than NATS scheduled messages for now (D1). Rules use the 5-field form;
  NATS needs 6 fields with its own parser. NATS fires once after an outage, against ADR-031's log-only policy. Its
  schedule stream is PR 14's to design. Add `github.com/robfig/cron/v3` v3.0.1 to `go.mod`.
- Change #790 and the split plan: do not carry `ScheduleTracker` or the `RULE_SCHEDULES` bucket (D2). A cron rule
  keeps one record in `RULE_STATE`, which already holds its fired time and every-N count.
- Change the split plan's PR 11 correction: no separate scheduler lifecycle or `internal/lifecycleguard` copy (D3).
  The processor's run state starts the timer last and stops it first. `Stop` joins every admitted tick before the
  run context ends, proved through the processor's own `Start` and `Stop`.
- Replace the pin's single dispatch lane with the keyed pool, one lane key per cron rule (D4). Keep the pin's skip
  of a tick that overlaps the rule's previous one. A processor that stopped taking input runs no new tick.
- Run each tick as one read, `fire(fireCron)`, and one fenced save. A save failure is logged and counted, and the
  actions are not re-run (D5).
- Report missed ticks at `Start` in a log line and a counter, from the record's last handled tick, capped at 100.
  Nothing is replayed (D6, ADR-031).
- At load, refuse expression-only fields on a cron rule, `schedule` and `actions` on an expression rule, and
  `$entity.`, `$message.`, `$prev.` and `$state.` in a cron action's `when`. Keep the pin's parser, which accepts
  `@every` and a time-zone prefix, and the host's time zone (D7).
- Resolve `$schedule.id`, `$schedule.spec` and `$schedule.last_fired_at` without new exported surface (D8).
- Register four cron collectors. Drop the duration histogram and the registered, running and capped collectors (D9).
- Run one copy of each pack with cron rules. Deployment must ensure this because every copy runs the actions (D10).
- Port ADR-031 with a header naming these changes. Add a one-line note to ADR-111 Question 6 (D12).
- Carry the six cron features that no checked-in rule uses, because none costs extra code (D13).

## Impact

`processor/rule` (load, the timer, the tick, substitution, metrics, processor and drain wiring), `go.mod`, the rule
docs, two ADRs and the ledger. Estimate: about 550 production and 1,400 test lines. semteams changes one integration
test at cutover and needs PR 12 to enable its rule live. semboids needs no change. Merge `origin/main` first if #761
lands.
