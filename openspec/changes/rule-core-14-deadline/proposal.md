# Proposal: rule-core-14-deadline

Approved-by:

Track: `design`. Split plan PR 14. Changes `rule-definitions`, `rule-state`, `rule-firing` and `rule-processor`.
Closes #703. Addresses #9.

## Why

A rule can react when an entity enters or leaves a condition, but it cannot react when an entity stays in one. semteams
leaves a run parked in `awaiting_approval` forever when nobody answers a clarification. Its rules README defers the
timeout to the engine, and its issue 298 rules out writing its own ticker. semboids counts a "lingered" grace period by
hand. The owner ruled that deadlines use NATS one-shot scheduled messages, and that a firing is re-checked against the
stored state, never cancelled by deleting a timer (#703, 2026-11-21 ruling; comment 7310413991).

## What changes

An entity rule may carry `deadline: "10m"` and an `on_deadline` action list. When the rule records an entity's entry,
the processor publishes one scheduled message, naming the entry, that falls due at the entry time plus the deadline.
Leaving the condition, or entering again, makes the pending message stale without deleting it. When the message
arrives, the processor runs `on_deadline` once if the stored record still holds that entry and has not already fired.
The stream, its consumer and one pending-deadline value in the stored record are the only new state.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A judge rules on the design before any code, as allowed by the owner's 2026-11-29 ruling.
- Only entity rules can carry a deadline. A deadline runs from 1 second to 30 days, needs an `on_deadline` list, and
  is refused with a cooldown or an every-N count, because both of those can leave an entry unrecorded (D1).
- The record stores one pending deadline: the entity revision that entered and the exact due time, both also
  carried by the timer. An entry sets it, and leaving the condition clears it. Running `on_deadline` also clears it,
  so a second copy of the same firing is dropped. A firing must match both values, so two entries that happen to
  share a due time cannot be confused (D2).
- The timer is armed before the entry's `on_enter` actions run. If arming fails, no action runs and nothing is
  saved, and the entity is evaluated again like any other transient failure. Leaving the condition sends nothing (D3).
- One `RULE_DEADLINES` stream on the server holds the pending timers, with a 31-day age limit, a 1 GiB size limit
  shared by all packs, and one message per rule and entity. Each pack with an entity input starts its deadline reader
  at start, even with no deadline rule yet, so a deadline rule added later works. Start checks an existing stream's
  settings and fails, naming the setting, if they conflict (D4).
- A firing is decided against one rule and runs on its entity's lane. If the entity has moved past the stored record,
  the firing runs nothing, frees the lane, and is delivered again after 5 seconds, until the entity path catches up.
  It is dropped as stale if the rule, the entity or the record has gone, or if the pending deadline differs (D5).
- A restart keeps a pending deadline while its timer is still in the stream. Nothing is promised once the age or size
  limit has removed it, and no timing is promised across differing clocks (Risks).
- `on_deadline` gets no cooldown and no every-N count, but each action's cap and `when` still apply. The firing
  saves its record behind a revision check and is settled like a message (D6).
- After a hot reload, a firing is checked against the live rules. Changing a deadline's length leaves pending timers
  at their old due time, and adding a deadline to a rule does not arm entities that already match (D7).
- `on_deadline` may run any action that `on_enter` may. The engine never re-runs work on a timer by itself, which
  satisfies ADR-111 Decision 4 (D8).
- One counter, `semengine_rule_deadlines_total`, counts timers by what became of them: armed, fired, stale or
  waiting (D9).

## Impact

`processor/rule` (definition, load, record step, the deadline input, metrics, processor wiring), its docs, and the
rule specs. Estimate: about 500 production lines and 1,300 test lines. semteams can add its clarification timeout as
one rule. semboids needs no change. No `go.mod` change. Merge `origin/main` first if #761 (nats.go 1.56.0) lands, and
re-run the deadline integration tests on that version.
