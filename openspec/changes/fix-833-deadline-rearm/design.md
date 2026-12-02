# Design: fix-833-deadline-rearm

Base `506709d5`. Paths are `processor/rule/` unless named. Every line cited was opened at the base.

## Context

- **Where the timer is lost.** `deadlineVerdict` settles a firing stale when the rule is absent or disabled
  (`deadline.go:219-221`); `runDeadlineJob` returns stale before reading anything when the live set has no enabled
  rule of that ID (`deadline.go:303-305`, `liveEntityRule` at `:352-361`). `deadlineWork` acknowledges a stale
  firing and counts it, with no log (`deadline.go:386-390`). The record is left as it was: matching, with its pending
  deadline.
- **Where a timer is armed.** Only on entry (`evaluation.go:140-148`). While-true and recovery keep the pending pair
  and arm nothing; a restart's bootstrap evaluates each matching entity once (`rule-processor` spec, "A restart
  recovers each entity once") and arms nothing either.
- **What a reload may do.** `ApplyRules` "does no I/O" (`apply.go:95-96`); `activate` swaps the set and the cron entries
  under `applyMu` (`apply.go:129-152`). The spec says an apply reads, writes and deletes no `RULE_STATE` record and
  replays no entity ("Saved records outlive a reload"; "Work in flight keeps its rule set").
- **What can be reused.** Records are keyed `<pack>.<rule>.<entity>` (`state_tracker.go:143-155`), and
  `KeysByFilter` already lists them by pattern (`state_tracker.go:248`). `natsDeadlines.arm` publishes a timer on the
  rule and entity's arm subject, replacing a pending one, and counts `armed` (`deadline.go:173-193`). Entity work
  runs one job at a time per entity on the keyed pool (`entity_input.go:192`, `deadline.go:378`). Background helpers
  join at `Stop` through `runState.helpers` (`delivery.go:59-64`, `:340`). `startRules` is Start's last step
  (`apply.go:172-178`).

## Goals / Non-Goals

Goal: a pending deadline whose firing was dropped because its rule was not live runs `on_deadline` once after the rule
is live again, if the entity still matches; at a restart too. Non-goals: arming entities that already match but never
had a pending deadline (a deadline added to a rule still arms only later entries); moving a pending timer when the
deadline's length changes (it keeps its old due time, as documented); any new stream, subject, metric status or
record field.

## Decisions

**D1. Recover, rather than document the loss.** *Recommended:* re-arm (the issue's first direction). *Rejected:*
the issue's second direction, a `deadlines.md` line and a Warn log per dropped firing. It is ten lines, but a rule
switched off for a reload silently strands every workflow waiting on it, which is the loss the deadline exists to
prevent.

**D2. A background sweep of the rule's records, after the switch.** When a rule becomes live, a helper on
`runState.helpers` lists `<pack>.<rule>.*` and submits one job per key to that entity's lane. The job reads the
record; if it matches, has a pending deadline and the entity ID is inside the rule's pattern, it calls `arm` with
the record's own pair. A rule becomes live when it is an enabled entity rule with a deadline in the new set and was
not one in the old set. The switch itself stays I/O-free; the sweep reads records and writes none. Because the job
runs on the lane, it cannot interleave with an entry or exit of the same entity, and re-publishing on the arm subject
replaces only a timer for the pair the record holds. *Rejected:* (a) **parking** a firing for a rule that is not
live, as a new schedule on another subject an hour or so later, until it is live again: no record reads, but a
removed rule's firings cycle for up to 31 days, and a parked copy landing on the due subject could replace a newer
undelivered firing there. (b) **Not acknowledging** such firings: they count against the consumer's 1,000 pending
acknowledgements (`input.go:20-26`) and would stall every deadline of the pack. (c) **Reading records inside
`ApplyRules`**: it would make the apply do I/O and block the caller.

The reload requirement is amended for this alone (judge ruling, PR #852 comment 7348136708): an apply writes and
deletes no record, fires no exits and replays no entities, and reads records only through this sweep, after the switch;
the synchronous switch stays I/O-free. The sweep only restores the delivery of a pending pair already recorded. It
evaluates no rule, creates no entry, writes no record, resets no cooldown or firing cap and runs no action; the normal
firing path decides the firing, runs `on_deadline` and saves the cleared pair, with its stale and catch-up checks
unchanged.

**D3. The sweep runs at every `Start` too.** A rule disabled before a restart and enabled after it lost its firings
the same way, and `Start` cannot tell. `startRules` starts a sweep for every enabled deadline rule. *Cost (declared):*
one key listing per deadline rule and one record read per record it has, per start; records include entities that no
longer match. *Rejected:* arming in the bootstrap evaluation instead: no extra reads, but it changes the record step
that `TestDeadlineHistories` models, and the apply case still needs the sweep, so there would be two mechanisms.

**D4. An overdue deadline is armed one second from now.** The timer is published at `max(scheduleTime(due),
now+1s)`, with the body's due time unchanged, so the firing check matches the record's pair as today. *Rejected:*
running `on_deadline` inside the sweep: a second path to the actions that would duplicate the verdict, the catch-up
wait and the save. Publishing straight to the due subject: it could replace an undelivered firing there.

**D5. Failures.** A failed listing, record read or publish is classified as the store gives it; a transient one is
retried with the entity path's three attempts, one then two seconds apart; then it is logged at Error naming the rule
and entity and counted in `semengine_rule_message_failures_total` under the deadline input. The sweep goes on to the
next key. A sweep ends at `Stop` without finishing; the next start sweeps again. *Rejected:* failing `Start`: the
pack would stop taking entity updates because one old timer could not be re-armed.

Adopter seam: nothing to do. A product that disables a deadline rule gets its pending deadlines back on re-enable.

## Risks / Trade-offs

- A timer re-armed while its original is still pending replaces it with the same content; a firing already on the
  due subject and the re-armed one both arrive, and the second is stale after the first runs
  (`TestDeadlineDuplicateFiring`).
- A rule disabled for longer than the stream's 744-hour age keeps its records; re-enabling it fires their overdue
  deadlines one second later. That is the promise D1 makes, not a defect.
- The sweep's cost at `Start` grows with a deadline rule's record count (D3).

## Testing

Integration tests on a real server, each seen to fail at the base: re-enable after a firing was dropped (fires once;
runs nothing when the entity left meanwhile); restart with the rule re-enabled (fires once); a still-future pending
deadline swept at `Start` fires once at its own due time. Unit: the "becomes live" set difference. The history model
(`TestDeadlineHistories`) is unchanged, since the record step is unchanged; examples suffice for the sweep because it
calls only `arm` with the record's own pair.

## Migration Plan

None. Firings dropped before this change are recovered at the first start after it.

## Open Questions

None open. Q1 (may the sweep read records after an apply?) was ruled (a) by the judge on PR #852 (comment
7348136708) and is folded into D2. D1 and D3-D5 carry recommendations for the proposal ruling.
