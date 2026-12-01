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
The rule's cooldown, every-N count and `$schedule.last_fired_at` live in its one `RULE_STATE` record. A tick that
arrives late, for example after an outage, is logged and counted as missed, and never fires. The comparison the
owner asked for passed: the NATS server and robfig give the same firing instants for every schedule the products and
the pin use, in five zones, to 2028.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A cross-provider judge rules on the design before code, as allowed by the owner's 2026-11-29 ruling.
- Create the `RULE_TIMERS` stream with message schedules on and limits retention. It keeps at most 100 messages per
  subject and has no age limit. Each enabled cron rule owns one repeating schedule there. `Start` keeps an unchanged
  schedule, purges and republishes a changed one, and purges the schedule of a rule that is no longer enabled.
  Schedules stay while the processor is stopped (D1).
- Keep each cron rule's firing state in its one `RULE_STATE` record, with one new field, `NextTick`, apart from the
  stream that delivers ticks. Do not carry `ScheduleTracker`, `RULE_SCHEDULES` or robfig/cron (D2).
- Read ticks through a durable consumer per pack on PR 9's delivery helper. `Start` bounds the setup, and a failed
  `Start` is cleaned up. `Stop` joins each admitted tick through its actions, save and acknowledgement, and can be
  retried (D3).
- Admit ticks in this order: late ticks are counted missed; ticks for rules that are not enabled are counted; ticks
  that overlap the rule's previous one are skipped. The rest go to the rule's lane. A halted processor leaves ticks
  unsettled (D4).
- Call a tick late when it is delivered more than the smaller of 10 s and half its period after it was due. A tick is
  due at the earlier of its stored time and the instant the previous tick said would come next. An admitted tick runs
  at most once: a failed save, or a crash before the acknowledgement, does not run its actions again (D5).
- Count missed ticks as they arrive: up to 100 per rule after a processor outage, and one after a server outage.
  Nothing is replayed, and nothing scans at `Start` (D6, ADR-031).
- Run a schedule with no zone in UTC, as the server does. SemStreams used the host's zone. A `CRON_TZ=` prefix names
  a zone. Check schedules at load with a small check that matches the server's grammar, proved against a real server
  (D7).
- At load, refuse fields that do not apply to the rule's type, as in round 1, and resolve `$schedule.*` without new
  exported surface (D7, D8).
- Register three cron collectors (D9).
- Let copies of a pack share the consumer, so each tick reaches one copy. Recommend one copy, but do not require it
  (D10).
- Port ADR-031 with a header naming these changes, and add a one-line note to ADR-111 Question 6 (D12).
- Carry the cron features that no checked-in rule uses, because none adds a mechanism (D13).

## Impact

`processor/rule`: load, the schedule check, the timer input, the tick, substitution, metrics, and processor and drain
wiring. Also the rule docs, two ADRs and the ledger. There is no new module. Estimate: about 650 production and
1,600 test lines. semteams changes one integration test at cutover and needs PR 12 to enable its rule live. semboids
needs no change. PR 14 adds deadlines to the same stream. Merge `origin/main` first if #761 lands.
