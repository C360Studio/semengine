# Deadlines

A rule on entities can run actions when its condition has held for an entity for a set time:

```json
{
  "id": "clarification-timeout",
  "type": "expression",
  "entity": {"pattern": "c360.*.agent.run.*.*"},
  "conditions": [{"field": "$entity.lifecycle.phase", "operator": "eq", "value": "awaiting_approval"}],
  "deadline": "30m",
  "on_deadline": [
    {"type": "lifecycle_fail", "workflow": "agent-run", "reason": "no answer to the clarification"}
  ]
}
```

- `deadline` is a Go duration from `1s` to `720h`. It is measured in wall-clock time from the entry the rule recorded:
  the evaluation that found the entity matching when it did not before.
- `on_deadline` runs once, when the deadline has passed, if the entity still matches.
- Leaving the condition before then cancels it. Entering again starts a fresh deadline.

A rule has both fields or neither. Only a rule with an `entity.pattern` can have them: a cron rule has no entry to
count from, and a message rule's record follows messages rather than an entity's state. A deadline cannot be combined
with a `cooldown` or with `fire_every_n_events` above 1, because either of those can leave an entry unrecorded.
`on_deadline` actions are checked like `on_enter` actions and may be any action `on_enter` may run. The engine runs
the list once; it never starts work again on a timer by itself.

## Checking an entity again and again

A fired deadline does not repeat while the entity stays matched, so a check that looks again needs a new entry each
time. Give the entity two phases, one for waiting and one for checking:

```json
{
  "id": "stall-check",
  "type": "expression",
  "entity": {"pattern": "c360.*.agent.run.*.*"},
  "conditions": [{"field": "$entity.lifecycle.phase", "operator": "eq", "value": "waiting"}],
  "deadline": "30s",
  "on_deadline": [
    {"type": "lifecycle_transition", "workflow": "agent-run", "phase": "checking", "max_iterations": 0}
  ],
  "on_exit": [
    {"type": "publish", "subject": "checks.stall", "max_iterations": 0}
  ]
}
```

1. The rule matches the waiting phase. Its `on_deadline` moves the entity to the checking phase.
2. When the rule evaluates that exit, its `on_exit` publishes the message that starts the product's own check.
3. The check reads the entity's phase, because `on_exit` also runs when the entity left the waiting phase for another
   reason. If the entity is still in the checking phase and nothing has changed, the check moves it back to the waiting
   phase. When the rule evaluates that write it records a new entry with a fresh deadline.

**Start the check from `on_exit`, not from `on_deadline`.** A rule can miss a phase that is replaced quickly: it
evaluates nothing for a write already replaced when its turn comes, and folding drops values replaced within the window
([Folding quick writes](entity-watching.md#folding-quick-writes)). If the check moves the entity back before the rule
has evaluated the exit, the rule sees no exit and no new entry. The entity then stays in the waiting phase with no
deadline pending, and no further check runs.

**Set `max_iterations` on both actions.** Without it an action is skipped once the rule's record for the entity has
counted three attempts of it ([the firing cap](state-tracking.md#the-firing-cap)). When every save succeeds, the fourth
deadline fires and counts as fired, but the entity stays in the waiting phase with no deadline pending. `0` removes the
cap; the check then has to decide when to give up, for example from a count it keeps on the entity.

**Keep the check's message if the check can be down.** With only the rule above, `checks.stall` goes out as a core NATS
message, which reaches only the programs subscribed when it is sent. If the product's check is not subscribed then,
during a redeploy for example, the publish still succeeds and the message is gone. The entity stays in the checking
phase with no deadline pending, so no further check runs, and nothing is logged or counted as a failure.

To keep the message, store it in a stream. Give the rule processor a `jetstream` output port for the subject
([Outputs](configuration.md#outputs)), and declare the stream's limits under `streams`; the port alone is refused at
boot ([Streams](../../../config/README.md#streams)). The rule itself goes in `inline_rules` or `rules_files`:

```json
{
  "components": {
    "rules": {
      "type": "processor",
      "name": "rule-processor",
      "enabled": true,
      "config": {
        "pack_id": "agent-checks",
        "ports": {
          "inputs": [
            {"name": "entities", "config": {"kind": "kv-watch", "bucket": "ENTITY_STATES"}}
          ],
          "outputs": [
            {"name": "checks", "config": {"kind": "jetstream", "stream_name": "CHECKS", "subjects": ["checks.stall"]}}
          ]
        }
      }
    }
  },
  "streams": {
    "CHECKS": {"subjects": ["checks.stall"], "max_age": "7d", "max_bytes": 67108864, "discard": "old"}
  }
}
```

Read the stream through a durable consumer with `deliver_policy` `all`: with `new`, a consumer first created after the
message was stored never gets it. Acknowledge the message only once the check is done, so that a check that dies partway
can get it again. The stream drops messages past `max_age`, and the oldest ones once it reaches `max_bytes`, so size both
for the longest time the check can be down.

A message can be delivered more than once: one not acknowledged within `ack_wait` can be delivered again. Acknowledge and
ignore a message whose `timestamp` is before the entity's latest move to the checking phase. It belongs to an earlier
check, and moving the entity back for it can come before the rule has evaluated the new exit, which stops the pattern as
described above. For the same reason, do not have the check look for entities in the checking phase when it starts: the
phase alone does not show that the rule has evaluated the exit.

`deadline` is the delay from the entry the rule recorded until the next check is due, not a fixed interval between
checks. The timer is rounded up to a whole second, and delivery, a rule that is behind, and the check itself add to it.

No test in this repository covers the pattern. It was run by hand, with the deadline shortened to a few seconds:

- Five checks in a row, each taking three times the deadline, with and without folding: no second message arrived while
  a check ran, and none after the fifth check completed the entity.
- The rule processor stopped and started again while the entity waited (before and after the deadline was due), during
  a check that moved the entity back meanwhile, and between the move to the checking phase and the exit's evaluation:
  the next check started each time.
- Nobody subscribed when the exit published: without a stream the check was lost and the pattern stopped; with the
  configuration above the message was kept and the next checks ran.
- The entity moved back before the rule had evaluated the exit, in the first round and in a later one: the
  pattern stopped both times, with nothing logged or counted.

It was not run with a failed action or save. An action that fails is not run again for that firing, so the pattern can
stop there.

## How it works

When the rule records an entry, the processor first publishes one timer, then runs `on_enter`. The timer is a NATS
scheduled message on the `RULE_DEADLINES` stream. Its body names the rule, the entity, the entity revision that
entered and the due time (entry time plus `deadline`). The entry's record stores the same revision and due time as
its **pending deadline** (`pending_deadline` in [State Tracking](state-tracking.md)).

If publishing the timer fails, no `on_enter` action runs and nothing is saved. The entity's evaluation is retried like
any other failure before an action, and the next write of the entity enters again.

When the timer comes due, the server stores its body on the pack's due subject, and the pack's consumer delivers it.
The processor decides it on the entity's lane, against the live rule set:

| What the processor finds | Outcome |
| --- | --- |
| The rule is gone, disabled, has no deadline or no longer matches the entity ID | stale |
| The entity or the rule's record is gone | stale |
| The record does not match, or its pending deadline differs from the firing's revision or due time | stale |
| Otherwise, the entity has a revision the rule has not evaluated yet | waiting |
| Otherwise | fired |

- **Stale** runs nothing and acknowledges the firing. It is the normal way a deadline is cancelled: an exit clears the
  pending deadline and a new entry replaces it, so the old firing no longer matches. Nothing deletes the old timer.
- **Waiting** runs nothing, frees the lane and asks for the firing again after five seconds. The entity path is behind:
  after a restart, for example, an exit made while the processor was down may not be evaluated yet. Each delivery
  checks again.
- **Fired** runs `on_deadline`, then saves the record with the pending deadline cleared, behind the same revision
  check as every save. A second copy of the firing then finds nothing pending and is stale.

`on_deadline` passes no cooldown and no every-N count and does not set `fired_at`. Each action's `when` and firing cap
apply, as for `on_exit`. A crash after the actions and before the save runs them again when the firing is delivered
again.

## When a rule becomes live again

A firing for a rule that is disabled, or missing from the live set, is stale, but the rule's record for the entity
keeps its pending deadline. So when a rule with a deadline becomes live, at `Start` or when an apply enables it, adds
it or gives it back its deadline, the processor runs a **re-arm sweep** of that rule in the background:

1. It lists the rule's records, then hands each entity to its lane, so it never runs at the same time as that entity's
   evaluation.
2. For each record that matches, holds a pending deadline and is inside the rule's pattern, it publishes the timer
   again with the record's own entity revision and due time, scheduled at that due time or one second from now,
   whichever is later (`TestArmTime`, `TestDeadlineRearmScheduleFloor`). An entry's timer is still scheduled at its
   due time. A timer still pending is replaced by the same one.
3. The firing is then decided like any other: it fires if the entity still matches and the rule has caught up with it.

The sweep only republishes timers: it evaluates no rule, writes no record, and runs no action. The rule-set switch
itself still reads and writes nothing. Every `Start` sweeps every enabled deadline rule, because a rule disabled
before a restart and enabled after it lost its firings the same way; that costs one listing per deadline rule and one
read per record it has (`TestDeadlineReenabled`, `TestDeadlineRestartReenabled`, `TestDeadlineSweepPending`).

Each listing, record read and publish gets at most three attempts, one then two seconds apart. A record that still
fails is logged at Error, naming the rule and entity, and counted; the sweep goes on with the next record. A listing
that still fails is logged naming the rule and counted, and ends that rule's sweep only (`TestDeadlineSweepFailure`).
Either deadline stays lost until the entity enters again or the next `Start` sweeps again.

The sweep stops as soon as the processor stops taking input, and `Stop` waits for it (`TestDeadlineSweeperStop`). A
rule sweep with no progress for a minute, for example stuck behind a lane whose actions are blocked, makes `Health`
report the processor degraded, naming the rule, its step (`listing`, `submitting` or `waiting for records`) and its
listed, submitted and completed counts, until it moves again (`TestDeadlineSweeperStall`). Nothing is cancelled or
retried because of it.

## The stream and the consumer

Every pack with an entity input starts its deadline input at `Start`, even with no deadline rule, so a rule that gets
a deadline from a hot reload works. `Start` ensures this stream, shared by every pack on the server:

| Setting | Value |
| --- | --- |
| Name, subjects | `RULE_DEADLINES`, `rule-deadline.>` |
| Storage, retention | file, limits |
| Message scheduling | allowed |
| Messages per subject | 1 |
| Age limit | 744 hours |
| Size limit | 1 GiB, shared by every pack |
| Discard | old |

A pack's timer for one rule and entity is scheduled on `rule-deadline.<pack>.arm.<rule>.<entity>` and fires to
`rule-deadline.<pack>.due.<rule>.<entity>`. With one message per subject, a new entry's timer replaces the pending one
(`TestDeadlineReentry`), and the stream holds at most two messages per rule and entity.

Do not publish on `rule-deadline.>` yourself: a message on a timer's subject replaces the timer, and the deadline does
not fire. A rule's `publish` action and a product's action handler are refused these subjects
([actions.md](actions.md#subjects-a-rule-may-not-publish-to)); a program that publishes with its own NATS client is not
checked.

If the stream already exists, `Start` checks its subjects, scheduling, messages per subject, retention, discard,
storage and limits, and fails naming the first setting that cannot keep the deadline contract (`TestDeadlineStream`).
An age or size limit below the one in the table fails it, and so does no limit at all.
Once a stream allows scheduling, NATS does not let it be turned off.

The pack reads its due subjects through its durable consumer `rule-<pack>-deadline`, with explicit acknowledgement,
every stored firing delivered (those stored while the pack was down included) and no delivery limit.

## What is and is not promised

- A timer is sent to the server rounded up to the next whole second, so it never fires before its due time
  (`TestDeadlineFires`).
- A pending deadline survives a restart while its timer or its fired message is still in the stream
  (`TestDeadlineRestart`). The age and size limits bound what can be recovered: a timer the stream removed never fires,
  and nothing reports it. The 744-hour age limit is 24 hours more than the longest deadline; that is headroom for a
  720-hour timer, not an outage threshold.
- Nothing is promised about recovery after a timer has expired, about whether a long restart fires a timer before it
  expires, or about timing across clocks that differ: the processor computes the due time and the server fires it.
- An edited deadline length leaves pending timers due at their old time. A deadline added to a rule arms only later
  entries, not entities that already match.
- A firing for a damaged entity, or one whose evaluation keeps failing, keeps waiting until a later write is evaluated
  or the stream removes it.
- A firing re-armed by the sweep for an entity that was written while its rule was disabled keeps waiting until the
  entity's next write is evaluated: enabling a rule replays no entity, so its record has not seen that write
  (`TestDeadlineReenabled`).

## Metrics

`semengine_rule_deadlines_total{pack_id,status}` counts timers by what became of them: `armed`, `fired`, `stale` and
`waiting`. A stale firing is counted, never logged. A firing that does not decode, a failed read and a failed save are
counted in `semengine_rule_message_failures_total` and logged, like a message's, as is a record or a listing the
re-arm sweep could not finish; a timer the sweep re-armed is counted `armed`. An `on_deadline` action that panics
after it was called may have had its effect, so the firing is counted as `fired` and notified; the panic is counted
and logged as a message's is, the firing is terminated, and the pending deadline is not cleared (`TestDeadlinePanic`).
