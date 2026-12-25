# State Tracking

A rule remembers, for each key it is evaluated for, whether it matched last time, and acts on the change. A **key** is
what the rule is evaluated for: an entity ID, or a message's key on the message path. The memory is one stored record
per rule and key. It also holds what the rule's cooldown, `fire_every_n_events` and action caps need, so they survive a
restart.

This page describes the evaluation as the code in this package runs it. The rule processor opens the bucket the
records live in, `RULE_STATE`. It writes a record for each entity its entity rules watch and each keyed message, and
one for each cron rule, keyed `<pack ID>.<rule ID>.schedule`; a cron rule's record uses `fired_at`, `match_count` and
`last_checked`, the last tick it handled. See [syntax.md](syntax.md) for the rule JSON and
[actions.md](actions.md) for what each action does.

## Why track state

Without a record, a rule would fire on every evaluation:

```text
battery = 15%  ->  15 < 20 is true  ->  fire
battery = 14%  ->  14 < 20 is true  ->  fire again
battery = 13%  ->  13 < 20 is true  ->  fire again
```

With a record, the rule fires on the change and says what it saw:

```text
battery = 15%  ->  true, no record      ->  entered  ->  on_enter
battery = 14%  ->  true, was matching   ->  no change ->  while_true
battery = 25%  ->  false, was matching  ->  exited   ->  on_exit
```

| Was matching | Matches now | Change | List run |
| --- | --- | --- | --- |
| no | yes | `entered` | `on_enter` |
| yes | no | `exited` | `on_exit` |
| yes | yes | none | `while_true` |
| no | no | none | none |

A key with no record counts as not matching. A new rule, and a new entity, therefore enter on their first match.

A fifth case exists only at bootstrap, the first evaluation of a key after a restart: a key whose record says matching
and which still matches runs `on_recovery`. See [Recovery](#recovery-at-bootstrap).

## The record

One JSON record per rule and key, stored in the `RULE_STATE` bucket under the KV key
`<pack ID>.<rule ID>.<key>`. The **pack ID** is the `pack_id` of the rule pack's configuration, so two packs on one
server never share a record, even when their rule IDs match. The pack ID and the rule ID are each one KV literal
token (no `.`), and the whole key must be a literal KV key, so no wildcard reaches the bucket. The code reads and
writes records through `StateTracker`, built for one pack.

Only the rule processor writes `RULE_STATE`: the bucket is owned, so a rule's `update_kv` action refuses it, and a
rule cannot rewrite a cap or a cooldown. There is no per-record expiry: nothing in this package ages a record out. A
record is removed only when `DeleteAllForEntity` deletes the pack's records for an entity, and it never deletes
another pack's. Removing the records of a rule that no longer exists is not done by anything yet.

| Field | Meaning |
| --- | --- |
| `rule_id`, `entity_key` | The rule and the key |
| `is_matching` | Whether the rule matched at its last evaluation |
| `last_transition`, `transition_at` | The last `entered` or `exited` and when; later evaluations with no change keep them |
| `source_revision` | The revision of the entity or message last evaluated; `0` when it had none |
| `last_checked` | When the rule was last evaluated |
| `iteration` | How many times the rule has entered matching for this key; an exit keeps it. Read as `$state.iteration` |
| `max_iterations` | A copy of the rule's `max_iterations`, read as `$state.max_iterations`. It is not a limit |
| `field_values` | The values of the fields a `transition` condition names, for the next evaluation to compare against |
| `fired_at` | When a call last attempted one of the rule's actions for this key, an exit and a deadline excepted; the cooldown runs from it |
| `match_count` | The matches `fire_every_n_events` has counted for this key |
| `action_iterations` | How many times each action was attempted for this key, by the action's cap key |
| `reported_caps` | The cap keys whose first skip was written to the entity as a statement |
| `pending_deadline` | For a rule with a `deadline`: the entity revision that entered and the due time of the timer the entry armed. An exit and a run of `on_deadline` clear it; a new entry replaces it; see [deadlines.md](deadlines.md) |

`field_values` is filled on every evaluation for each field a `transition` operator names, in the rule's conditions or
in any action's `when`. A `transition` condition is therefore false on a key's first evaluation: there is no history
to compare against. The value kept is the first value the entity holds for the predicate, as text.

A handler never sees the stored record itself. Each firing hands its actions a copy, so a handler that writes to it
changes neither what is saved nor what a later guard reads.

## The three action lists

`on_enter` runs once when the rule starts to match. `on_exit` runs once when it stops. `while_true` runs on each later
evaluation that still matches, so it runs often: pair it with a `cooldown` or `fire_every_n_events`.

```json
{
  "on_enter": [
    {"type": "add_triple", "predicate": "alert.battery.status", "object": "active"},
    {"type": "publish", "subject": "alerts.battery.low"}
  ],
  "on_exit": [
    {"type": "remove_triple", "predicate": "alert.battery.status"}
  ]
}
```

## Stale and repeated revisions

An evaluation whose revision is at or below the saved `source_revision` changes nothing: it is a redelivery or an
older update. This holds only when both revisions are above 0; an evaluation with revision `0` is never refused for
being old, and is saved as `source_revision` 0. The one exception is the admitted bootstrap snapshot below.

## The gates in front of the actions

Before a list runs, two gates can stop it, and then each action has its own guard and cap. They apply in this order.

| Step | What it does |
| --- | --- |
| Cooldown | A call inside the rule's `cooldown` since `fired_at` runs nothing and changes nothing |
| Every-N | With `fire_every_n_events` above 1, the call adds one to `match_count` and runs its list only when the count is a multiple of N |
| `when` | An action whose `when` guard does not hold is skipped |
| Cap | An action whose count has reached its cap is skipped |
| Run | The action runs |

Which gates bind depends on the list:

| List | Cooldown holds it | Counted by every-N | Cap binds | Sets `fired_at` |
| --- | --- | --- | --- | --- |
| `on_enter`, `while_true` | yes | yes | yes | yes |
| `on_recovery` | never | no | yes | yes |
| `on_exit`, `on_deadline` | never | no | yes | no |

Leaving a match and the restart re-run are never held back: an exit always runs its list, and a recovery always does.

### Cooldown

The cooldown is per rule and key, read from the stored `fired_at`, so two entities do not share a window and a restart
or a reload of the rule does not reopen it. `fired_at` becomes the evaluation's time when a call attempted at least one
action, whatever the outcome. A call is held while its time is before `fired_at` plus the cooldown: held a nanosecond
before the window ends, fired at its end.

A held call saves nothing, not even the revision. A held entry is not lost, but nothing re-checks the key when its
window ends: it fires only when a later update, a message or a replay of that revision evaluates the key and finds it
still matching and not yet entered. Until then the saved record still says the key is not matching.

A cooldown holds back what a match fires. It never holds an exit or a recovery, so a rule that matches, exits and
matches again inside its window runs `on_exit` at once and waits to run `on_enter` again.

### Every N events

`fire_every_n_events` above 1 gates the entries and `while_true` matches of one rule for one key. The count lives in
`match_count`, is kept across restarts and reloads, and never resets. Exits and recoveries are not counted. With N at 0
or 1 the count is not kept and every call runs.

An entry the count stops is not recorded: `is_matching`, `last_transition`, `iteration` and `field_values` stay as they
were, so the next matching evaluation is an entry again. What is saved is the check's time, the revision and the count,
so a replay of that revision is not counted twice. A `while_true` the count stops is recorded as usual.

Because the count runs across a key's entries and steady matches, with N of 3 a key that entered at its third match,
matched on to its fifth and exited enters again at its next match, the sixth.

### The firing cap

An action's `max_iterations` is the most times it may be attempted for one rule and key. Absent means 3, and `0` means
no cap. The count, `action_iterations`, is kept by the action's cap key (its `id`, or a hash of the rule ID, type and
body):

- It rises before the action runs, so a failed attempt counts.
- It never resets: not on exit, not on re-entry, not on restart. Only an edit to the action (a new cap key) or deleting
  the key's records starts a count again.
- An action at its cap is skipped, and its rule's other actions go on.

Because the record is saved after the actions run, the cap bounds the attempts the saved record has counted. If the
save of an action's last permitted attempt is lost, the next evaluation can attempt it once more (see
[Durability](#when-the-record-is-saved)).

A skip at the cap says so, three ways:

- `semengine_rule_action_capped_total{pack_id,rule_id,action_type}` rises by one at every skip.
- A warning is logged at every skip, naming the rule, the cap key, the key, the count and the cap.
- The first skip for a rule, cap key and entity adds one statement to the entity: predicate `rule.action.capped`,
  object `<rule ID>:<cap key>`, written like an `add_triple` action. Another rule can match on it. The record notes it
  in `reported_caps`, so later skips and restarts add none. The `vocabulary` package declares the predicate
  (`vocabulary.RuleActionCapped`) when it loads, so a program does nothing to enable it. No statement is written, and
  the warning says why, when triple writes are off or the key is not an entity ID. A write that fails, a refused
  one included, is logged at Error, counted in `semengine_rule_action_failures_total` under
  `action_type="cap_fact"`, and tried again at the next skip.

### When an action fails

A failed action is logged at Error, naming the rule, the action type and the key, and counted in
`semengine_rule_action_failures_total{pack_id,action_type,class}`. The list goes on to its next action, and the record is
saved as the evaluation left it, so the failed action is not run again for that transition. Nothing here retries it.

A `when` guard that cannot be evaluated is a failed action, counted the same way, and the action does not run. A guard
that simply does not hold is a skip, and a required field a guard names that the entity lacks is a plain "does not
hold". A failed guard is not an attempt: it does not raise the action's count and does not by itself set `fired_at`.

An action that returns a deny verdict stops its list: the actions after it do not run, nothing is counted as a failure,
and the record is saved.

A guard on `$state.` reads only `$state.iteration` and `$state.max_iterations`; `Load` refuses any other `$state.`
field in a `when`.

## When the record is saved

The record is saved once per evaluation, after its actions ran, so an action's effect and the record of it do not
happen together. The save runs under a context that the caller's cancellation does not end, bounded to three seconds,
so a caller that stops while an action runs still keeps the record of what ran.

If the save fails, the error is returned and nothing is kept in memory: the next evaluation reads the record as it was
before and can run the same list again. An action therefore runs at least once, never at most once. A crash between an
action and the save is the same window. A handler that cannot be repeated safely must check before it acts.

A call saves nothing when a cooldown held it, when its revision was stale, and when it failed before any action ran (a
failed read, a failed lifecycle lookup, a match that could not be answered); those return their error or their result
and leave the stored record alone.

The save is fenced by the record's revision. It writes only if the record is still as the evaluation read it: an update
at the revision read, or, when the evaluation found no record, a create. If another writer changed or created the
record in the meantime, nothing is written and the error says the record changed; the other writer's record stands. The
error is classified invalid, never transient, and does not retry: the actions have already run, so deciding again
from the newer record would save something that no longer describes what ran, and a retried delivery would run the
actions a second time. Another process evaluating the same pack, rule and key therefore fails loudly instead of
overwriting. The caller still evaluates a key one evaluation at a time within a process.

## Recovery at bootstrap

After a restart the caller replays the current state of each entity. For each key, the caller marks at most one such
snapshot as the admitted bootstrap snapshot; any later delivery for that key is handed over as live. The evaluation
cannot tell passes apart, so that rule is the caller's.

A rule opts in to recovery by having `on_recovery`, or `rerun_on_recovery` with an `on_enter`. For an opted-in rule, an
admitted bootstrap snapshot of a key whose record says matching, that still matches, runs `on_recovery` (or `on_enter`
when only `rerun_on_recovery` is set), whatever the revision:

- At a revision above the saved one, it is evaluated like any update, and the recovery list takes the place of
  `while_true`.
- At the saved revision, it is evaluated although a live delivery of that revision would change nothing. That is how a
  restart over an unchanged entity recovers. If the snapshot no longer matches at the saved revision, nothing runs and
  nothing is saved.
- A recovery counts as an entry: `iteration` rises, `last_transition` becomes `entered`, and its caps and `fired_at`
  apply. It is not held by the cooldown and not counted by every-N.

A rule that did not opt in runs nothing for a snapshot at the saved revision, and `while_true` for a newer one, as a
live delivery would. A key with no record, or one whose record says not matching, enters as usual.

If the recovery's save fails, the error is returned and the record keeps its revision and match. The rest of the pass
sees the key as live, its next matching update runs `while_true`, and the next restart recovers it again.

An evaluation that fails before any action runs, such as a failed lifecycle lookup, changes nothing and says no action
ran, so the same admitted snapshot evaluated again for that rule recovers once.

## Example

Drone 007 against a rule with `battery < 20`, `on_enter` and `on_exit` lists, a `cooldown` of `5m`:

```text
T1  battery 85%   no match, no record     no list; record saved: is_matching false
T2  battery 15%   entered                 on_enter runs; fired_at = T2; record saved
T3  battery 25%   exited                  on_exit runs (never held); record saved
T4  battery 10%   entered, T4 < T2 + 5m   held: nothing runs, nothing saved
T5  battery 10%   entered, T5 > T2 + 5m   on_enter runs; fired_at = T5
```

At T4 the record still says not matching, so the update at T5 is an entry. Had no update arrived after the window, the
held entry would never fire.

## Debugging a record

The record is JSON under `<pack ID>.<rule ID>.<key>` in `RULE_STATE`. With the `nats` command, for the pack
`drone-operations`:

```bash
nats kv get RULE_STATE "drone-operations.battery-low-alert.acme.logistics.robotics.fleet.drone.drone-007"
nats kv ls RULE_STATE | grep drone-operations.battery-low-alert
```

```json
{
  "rule_id": "battery-low-alert",
  "entity_key": "acme.logistics.robotics.fleet.drone.drone-007",
  "is_matching": true,
  "last_transition": "entered",
  "transition_at": "2026-01-15T10:30:00Z",
  "source_revision": 12,
  "last_checked": "2026-01-15T10:35:00Z",
  "iteration": 1,
  "fired_at": "2026-01-15T10:30:00Z",
  "action_iterations": {"4f0c...": 1}
}
```

## Limits

- State is per rule and key. A rule has no memory shared across keys.
- A rule cannot read another rule's record, or another pack's.
- There is no way to edit a record by hand through this package.
- The evaluation takes the key as given. A caller that keys each message by that message's own ID makes every
  evaluation a new key, so every-N above 1 never fires and the cooldown and caps never hold.
