# Proposal: rule-core-11-cron

Approved-by:

Track: `design`. Split plan PR 11. Changes `rule-definitions`, `rule-processor`, `rule-state` and
`rule-substitution`. Closes #790. Addresses #9.

## Why

The rule processor refuses enabled cron rules because it has no timer. semteams has one cron rule, its scheduled
Program Pulse. SemStreams fires cron rules from an in-process timer. That timer has a second action loop with its own
gates in memory, a second bucket for last-fired times, a second lifecycle owner and one serial lane. The owner ruled
that a timer is a message: cron runs on NATS scheduled messages (#703, #790).

## What changes

Each enabled cron rule keeps one repeating NATS schedule in the `RULE_TIMERS` stream. Each time it comes due, the
server stores a tick, which the processor reads like any other message and runs through the same `fire` function.
The rule's cooldown, every-N count and `$schedule.last_fired_at` live in its one `RULE_STATE` record. A tick runs only
when it is delivered within the grace window of a scheduled instant; any later tick is logged and counted as missed.
A catch-up after an outage that lands inside a later instant's window runs as that instant's tick. The comparison the
owner asked for passed: given the same zone, the NATS server and robfig give the same firing instants for every
schedule the products and the pin use, in five zones, to 2028. With no zone, a schedule now runs in UTC rather than
the host's zone, a change the owner accepted.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A cross-provider judge rules on the design before code, as allowed by the owner's 2026-11-29 ruling.
- Create the `RULE_TIMERS` stream with message schedules on and limits retention. It keeps at most 100 messages per
  subject and has no age limit. Each enabled cron rule owns one repeating schedule there. `Start` binds the pack's
  timer consumer first, then keeps an unchanged schedule, purges and republishes a changed one, and purges the
  schedule of a rule that is no longer enabled, so no tick is stored before the consumer exists. Schedules stay while
  the processor is stopped (D1).
- Keep each cron rule's firing state in its one `RULE_STATE` record, with no new field, apart from the stream that
  delivers ticks. Do not carry `ScheduleTracker`, `RULE_SCHEDULES` or robfig/cron (D2).
- Read ticks through a durable consumer per pack on PR 9's delivery helper, with its own fixed settings: a 30 s ack
  wait, no backoff, and nothing taken from the pack's input ports. `Start` bounds the setup, and a failed `Start` is
  cleaned up. `Stop` joins each admitted tick through its actions, save and acknowledgement, and can be
  retried (D3).
- Admit ticks in this order: late ticks are counted missed; ticks for rules that are not enabled are counted; ticks
  that overlap the rule's previous one are skipped. The rest go to the rule's lane. A halted processor leaves ticks
  unsettled (D4).
- Run a tick only when it is delivered within the grace window of a scheduled instant, as the owner ruled (#790):
  the latest instant at or before its stored time, and a grace of the smaller of 10 s and half the period. Count any
  later tick as missed. A catch-up after a server outage that lands inside a later instant's window runs as that
  instant's tick; nothing promises that every catch-up is suppressed. Judge each tick alone, with no stored state
  (D5, D6).
- Promise that a tick's actions run at most once for an unsettled delivery on one stream and its consumer, across a
  crash before the acknowledgement, restarts and copies; the timer never naks. Do not promise it on a clustered
  stream, with the processor's clock off from the server's by more than the grace, or after an operator deletes the
  consumer or stream (D3, D5, D10).
- Count missed ticks as they arrive: up to 100 per rule after a processor outage, and at most one after a server
  outage.
  Nothing is replayed, and nothing scans at `Start` (D6, ADR-031).
- Run a schedule with no zone in UTC, as the owner ruled (#790). SemStreams used the host's zone; a rule that wants
  local time names it, as in `CRON_TZ=America/New_York 0 9 * * *`. Parse schedules and compute their instants in our
  own small code, checked against a real server. Accept the server's six-field form with seconds; refuse `@every`,
  whose instants the server sets from when it fires, so they cannot be computed (D7). The server accepts
  `@every 1h`; this is an intended difference. semteams' integration tests move from `@every 1s` to `* * * * * *`
  (`notes/consumers.md`).
- At load, refuse fields that do not apply to the rule's type, as in round 1, and resolve `$schedule.*` without new
  exported surface (D7, D8).
- Register three cron collectors (D9).
- Let copies of a pack share the consumer, so each tick reaches one copy. Recommend one copy, but do not require it
  (D10).
- Port ADR-031 with a header naming these changes, and add a one-line note to ADR-111 Question 6 (D12).
- Carry the cron features that no checked-in rule uses except `@every`, because none adds a mechanism (D13).

## Impact

`processor/rule`: load, the schedule check, the timer input, the tick, substitution, metrics, and processor and drain
wiring. Also the rule docs, two ADRs and the ledger. There is no new module. Estimate: about 750 production and
1,800 test lines. semteams changes one integration test at cutover and needs PR 12 to enable its rule live. semboids
needs no change. PR 14 adds deadlines to the same stream. Merge `origin/main` first if #761 lands.
