# Proposal: fix-833-deadline-rearm

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:3fcf138413d8

Track: `design`. Adds a `rule-processor` requirement and changes "Saved records outlive a reload". Closes #833.

## Why

A deadline timer that comes due while its rule is disabled, or missing from the live set, is acknowledged as stale
and gone. The rule's record for that entity still says matching, with a pending deadline, and nothing arms the timer
again: entry is the only place that arms one, and neither a later matching write nor a restart does. So when the rule
is switched back on, `on_deadline` never runs for that entity until it leaves the condition and enters it again.
semteams' clarification-timeout rule, switched off by a hot reload for ten minutes, leaves every run whose timer fell
due in that window waiting in `awaiting_approval` for ever.

## What changes

When a rule with a deadline becomes live (at `Start`, or when an apply enables it, adds it, or gives it back its
deadline), the processor walks that rule's saved records in the background. For each one that still matches with a
pending deadline, it publishes the timer again on the entity's lane: at its due time, or one second from now when the
due time has passed. The firing is then decided exactly as today, so a deadline whose entity has meanwhile left the
condition runs nothing, and a duplicate of a timer still pending is stale.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- Pending deadlines are recovered rather than only documented as lost: switching a deadline rule back on brings back
  the deadlines of entities that still match (D1).
- A rule switched back on, or a pack starting, checks that rule's saved records in the background and arms again the
  timers of those still pending. The check changes no saved record and runs no action; the rule-set switch itself
  still does no reading or writing, and nothing else about a reload changes (D2; judge ruling on PR #852).
- This check also runs at every start, for every deadline rule, because a rule switched off before a restart and on
  after it lost its timers the same way. A start does one listing and one record read for each record a deadline rule
  has (D3).
- A deadline already past is armed to fire one second from now; the normal firing check then runs it, or drops it if
  the entity has left the condition. Nothing runs `on_deadline` outside that check (D4).
- A listing, record read or timer publish the check cannot do gets at most three attempts in total. Then a record's
  failure is logged and counted and the check goes on; a failed listing ends that rule's check only. The deadline
  stays lost until the entity enters again or the next start checks again (D5).
- The check runs in one background worker per running pack, which stops as soon as the pack stops taking input and
  which `Stop` waits for, within `Stop`'s own time limit and with no fixed timeout of its own (D6).

- If the check makes no progress for a minute while the pack runs (for example, stuck behind an entity whose actions
  are blocked), the pack's health shows degraded, naming the rule and where it is stuck, until it moves again.
  Nothing is retried or cancelled because of it (D7).

## Impact

`processor/rule` (`apply.go`, `deadline.go`, `delivery.go`, a background sweeper joined at `Stop`),
`docs/deadlines.md`, and the `rule-processor` spec. Estimate: about 180 production lines and 400 test lines. No new
stream, subject, metric status or record field; re-armed timers count as `armed`. semteams needs no change.
