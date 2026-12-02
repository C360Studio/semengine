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
  runs one job at a time per entity on the keyed pool (`entity_input.go:192`, `deadline.go:378`). `startRules` is
  Start's last step (`apply.go:172-178`).
- **How a run stops.** `drain` closes `inputStopped` first (`endInput`), then stops the entity follower and the
  consumers, waits for the delivery helpers and the cron callbacks, shuts the keyed pool, and only then cancels the run
  context (`delivery.go:298-365`). Each wait is bounded by `Stop`'s context, and a later `Stop` takes it up again.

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

**D2. A background sweep of the rule's records, after the switch.** For each rule to sweep, the sweeper lists
`<pack>.<rule>.>` and submits one job per key to that entity's lane. The job reads the record; if it matches, has a
pending deadline and the entity ID is inside the rule's pattern, it calls `arm` with the record's own pair. A rule
becomes live when it is an enabled entity rule with a deadline in the new set and was not one in the old set. Because
the job runs on the lane, it cannot interleave with an entry or exit of the same entity, and re-publishing on the arm
subject replaces only a timer for the pair the record holds. *Rejected:* (a) **parking** a firing for a rule that is
not live, as a new schedule on another subject, until it is live again: no record reads, but a removed rule's firings
cycle for up to 31 days, and a parked copy landing on the due subject could replace a newer undelivered firing there.
(b) **Not acknowledging** such firings: they count against the consumer's 1,000 pending acknowledgements
(`input.go:20-26`) and would stall every deadline of the pack. (c) **Reading records inside `ApplyRules`**: it would
make the apply do I/O and block the caller.

The reload requirement is amended for this alone (judge ruling, PR #852 comment 7348136708): an apply writes and
deletes no record, fires no exits and replays no entities, and reads records only through this sweep, after the switch;
the synchronous switch stays I/O-free. The sweep only restores the delivery of a pending pair already recorded. It
evaluates no rule, creates no entry, writes no record, resets no cooldown or firing cap and runs no action; the normal
firing path decides the firing, runs `on_deadline` and saves the cleared pair, with its stale and catch-up checks
unchanged.

**D3. The sweep runs at every `Start` too.** A rule disabled before a restart and enabled after it lost its firings
the same way, and `Start` cannot tell. `Start` asks for a sweep of every enabled deadline rule. *Cost (declared):*
one key listing per deadline rule and one record read per record it has, per start; records include entities that no
longer match. *Rejected:* arming in the bootstrap evaluation instead: no extra reads, but it changes the record step
that `TestDeadlineHistories` models, and the apply case still needs the sweep, so there would be two mechanisms.

**D4. An overdue deadline is armed one second from now.** The timer is published at `max(scheduleTime(due),
now+1s)`, with the body's due time unchanged, so the firing check matches the record's pair as today. *Rejected:*
running `on_deadline` inside the sweep: a second path to the actions that would duplicate the verdict, the catch-up
wait and the save. Publishing straight to the due subject: it could replace an undelivered firing there.

**D5. Failures.** Each listing, record read and publish gets at most three attempts in total, waiting one then two
seconds between them through `runState.waitRetry` (`entity_input.go:488-503`), which returns at once when input stops
or the context ends. A failure not classified transient gets one attempt. Then:

- *A record read or publish exhausted:* that record's re-arm ends; it is logged at Error naming the rule and entity
  and counted in `semengine_rule_message_failures_total` under the deadline input; the sweep goes on with the next key.
- *A listing exhausted:* no key or entity is known, so that rule's sweep ends; it is logged at Error naming the rule
  and counted once; the sweeps of other rules go on.

The lost deadline stays lost until the entity enters again or a later `Start` sweeps the rule again (D3).
*Rejected:* failing `Start`: the pack would stop taking entity updates because one old timer could not be re-armed.

**D6. One sweeper per run, in the `Run(ctx)` shape** (`background-work` spec). `deadlineSweeper.Run(ctx) error`
refuses a nil context with an error before it starts anything, then loops: take the pending rule IDs, sweep each in
turn under `ctx`, wait for more or for `ctx` to end, and return `ctx.Err()`. Requests are a mutex-guarded set of rule
IDs and a one-slot wake channel; `request(ids)` adds to the set and never blocks or does I/O, so `activate` calls it
under `applyMu` after the switch, and `Start` calls it with every enabled deadline rule before starting `Run`. A rule
asked for twice before its sweep starts is swept once; a rule no longer live when its turn comes is skipped.

- *Which context.* `Start` derives the sweep context from its run context with `context.WithCancel` and keeps only the
  cancel function in `runState`. `endInput` (`delivery.go:128-131`), which `drain` calls first (`delivery.go:311`) and
  a halted intake calls too (`delivery.go:201`), now also calls it. So the sweep stops when input stops, before
  `drain` waits for helpers or shuts the pool, not at the run cancel that comes last (`delivery.go:298-365`).
- *Where cancellation reaches.* The listing, `SubmitBlocking`, each record read, each publish and each retry wait all
  take the sweep context; a job already queued on a lane checks it first and returns without I/O.
- *Join.* `Start` runs `Run` on a goroutine it starts and records its done channel. `drain`, after `endInput` and
  before waiting for helpers, waits on that channel or its own `ctx`, returning `ctx.Err()` with everything kept as it
  does today, so a later `Stop` takes up the same wait. No fixed timeout. After a rule's last submission, `Run` waits
  for that rule's jobs to end, or for its context to end, before the next rule. Jobs submitted before the cancel are
  joined by the existing `pool.Shutdown(ctx)`; `Run` does not wait for them once its context ends.
- *Admission.* `closeRules` sets `closed` under `applyMu` before `drain` (`processor.go:465-470`), and `activate`
  refuses an apply once `closed` is set, so no request comes after `Stop` begins. A request after a halted intake
  finds `Run` returned; it is kept unread and the next `Start` sweeps every deadline rule anyway.

**D7. A stalled sweep degrades Health.** The sweeper keeps, under its mutex, the rule it is sweeping, its step
(`listing`, `submitting`, or `waiting for records`), the counts of keys listed, submitted and completed (a job
completes when its record's re-arm has ended in any way of D5's or Supervision 4's), and the time of its last
progress: the listing returning, a key submitted, a job completing, or a retry attempt starting. Submitting the last
key is not completion; the rule sweep is finished only when every submitted job has completed, and only then is its
Info line logged, with the counts.

- *Observer:* `runState.stuck()` (`entity_input.go:646-655`), which `Health` reads (`processor.go:303-313`), asks the
  sweeper for a stuck state. While a rule sweep is in progress and its last progress is more than one minute old, it
  returns `deadline re-arm sweep of rule <id> made no progress for <age>: <step>, <listed>/<submitted>/<completed>`.
- *Signal and action:* `Health` reports the processor degraded with that text, as it does for a lost entity feed. The
  operator reads it in the service's health report and finds the blocked lane or dependency. Nothing is cancelled,
  retried or sent again; the state clears at the next progress, and `Stop` still ends the sweep as D6 says.
- The one-minute progress deadline is not a shutdown timeout: it waits on nothing, only compares two times when `Health`
  is read. Retry waits (one and two seconds) and a JetStream call normally answer well inside it; a lane busy with a
  product action longer than a minute degrades Health while it lasts, which is the point.

*Rejected:* a watchdog goroutine that logs a stall: more background work to stop, for what `Health` already carries.

*Rejected:* a goroutine per apply counted in `runState.helpers`: `drain` waits for helpers before anything cancels
them, and each apply would start one.

## Supervision (the six loop-supervision questions)

The sweep is a finite recovery pass inside the processor, not a product loop, so it is not a `pkg/lifecycle`
workflow: ADR-111 Decision 1 keeps execution attempts apart from entity phases, and Q1 forbids the sweep from writing
records.

1. **Goal:** the delivery of each recorded pending pair is restored: the record's pair is published on its arm subject.
   The goal is the record itself, which the sweep reads and never writes.
2. **Measure:** the stream's publish acknowledgement, counted `armed`. The firing that follows is measured apart, by
   the existing `fired`, `stale` and `waiting` counts.
3. **Bound:** at most three attempts per listing, read and publish (D5). It is held in the process, not stored: a
   stopped sweep leaves nothing to resume, and the next `Start` sweeps again.
4. **Endings:** re-armed (counted `armed`); skipped (record not matching, no pending deadline, or outside the pattern;
   nothing counted); exhausted (D5, logged and counted); stopped (the sweep context ended: one Info line per rule
   sweep cut short, naming the rule, not a failure).
5. **No progress:** D7. A rule sweep with no progress for a minute (listing, submitting into a full lane, or waiting
   for a held record job) degrades `Health`, naming the rule, its step and its listed, submitted and completed counts,
   until it progresses. Submitted is not completed: the finished line waits for every job.
6. **Readers:** operators and alerts read the failure counter, the Error lines and degraded `Health`;
   `TestDeadlineSweepFailure` and `TestDeadlineSweeperStall` read them; the re-armed timer is read by the deadline
   consumer, which fires it.

## Risks / Trade-offs

- A timer re-armed while its original is still pending replaces it with the same content; a firing already on the
  due subject and the re-armed one both arrive, and the second is stale after the first runs
  (`TestDeadlineDuplicateFiring`).
- A rule disabled for longer than the stream's 744-hour age keeps its records; re-enabling it fires their overdue
  deadlines one second later. That is the promise D1 makes, not a defect.
- The sweep's cost at `Start` grows with a deadline rule's record count (D3).
- A sweep stopped by `Stop` leaves the rest of its rule unswept until the next `Start` (D6).

## Testing

Integration tests on a real server, each seen to fail at the base: re-enable after a firing was dropped (fires once;
runs nothing when the entity left meanwhile); restart with the rule re-enabled (fires once); a still-future pending
deadline swept at `Start` fires once at its own due time. Unit: the "becomes live" set difference; exhausted read and
exhausted listing (D5). Unit, inside `synctest.Test`, the sweeper driven by blocking fakes for listing, submission and
re-arm: start, sweep, stop; cancel while listing, while `SubmitBlocking` waits on a full lane, and during a retry wait,
each returning `ctx.Err()` with no goroutine left; nil context refused; an apply's request after `closeRules` refused,
and the keyed pool's shutdown returning only after every submitted job has ended. Unit, inside `synctest.Test`,
with the pack still running (`TestDeadlineSweeperStall`): a fake submission held past one minute of the bubble's
clock makes `stuck()` name the rule and `submitting`; held record jobs after the last submission make it name
`waiting for records` with submitted above completed; releasing either clears it with no `Stop`, and the finished
line comes only after the last job completes. The bubble's clock moves only when every goroutine in it is blocked,
so the hold is exact and no test sleeps. The history model
(`TestDeadlineHistories`) is unchanged, since the record step is unchanged; examples suffice for the sweep because it
calls only `arm` with the record's own pair.

## Migration Plan

None. Firings dropped before this change are recovered at the first start after it.

## Open Questions

None open. Q1 (may the sweep read records after an apply?) was ruled (a) by the judge on PR #852 (comment
7348136708) and is folded into D2. The proposal ruling (comment 7348254434) accepted D1-D4 and D5 in principle and
asked for D5's bound, D6 and the supervision section; the second (comment 7348451010) asked for a no-progress
check, which D7 adds.
