# Entity Watching

How the rule processor follows the stored graph and runs **entity rules**: enabled rules with an `entity.pattern`. For
the configuration keys see [configuration.md](configuration.md); for metrics, health and logs see
[operations.md](operations.md).

## What it does

graph-ingest stores every entity in the `ENTITY_STATES` bucket, one key per entity ID. A processor with an **entity
input** watches that bucket from the moment it starts. For each write or delete of an entity whose ID an enabled entity
rule's pattern matches, it evaluates those rules, in load order, and runs the actions they call for.

- The watch carries keys only. The processor reads the entity when its rules are evaluated, so the rules always see
  the value stored now, and a watch over a large graph holds no copies of values in memory.
- A write evaluates only the value it delivered. If the entity has been written again or deleted by the time it is
  read, nothing is evaluated for the older write: the later write or the delete does the work.
- Each entity's updates are evaluated one at a time, in the order they were delivered, on the same queue as messages
  keyed by that entity, so an entity and the messages about it never race.
- Nothing else in the processor watches `ENTITY_STATES`. A stored value no rule can decode is reported for that one
  entity, and every other entity keeps being evaluated (see [Damaged entities](#damaged-entities)).

## Configure it

Give the processor one input port of kind `kv-watch` on `ENTITY_STATES`, with no key filter and no history:

```json
{
  "pack_id": "drone-operations",
  "ports": {
    "inputs": [{"name": "entities", "config": {"kind": "kv-watch", "bucket": "ENTITY_STATES"}}]
  },
  "inline_rules": [
    {
      "id": "battery-low",
      "type": "expression",
      "entity": {"pattern": "*.*.robotics.*.drone.*"},
      "conditions": [{"field": "robotics.battery.level", "operator": "lt", "value": 20}],
      "on_enter": [{"type": "publish", "subject": "alerts.battery.low"}]
    }
  ]
}
```

The rules' patterns are the only list of what the processor reacts to: there is no separate list of patterns to keep
in step with them. A pattern has six positions, each a literal segment or `*` (see [syntax.md](syntax.md)). A write of
an entity no enabled entity rule matches is passed over at once.

The watch is fixed when the processor starts. A pack whose entity rules are all disabled still watches the bucket, so
enabling one later needs no change to the watch. The same holds for a rule applied while the processor runs (see
[examples.md](examples.md)): it is evaluated for entities written from then on, and entities already stored are not
replayed for it.

Three keys apply to the entity input only, and are refused without one:

| Key | Default | Meaning |
| --- | --- | --- |
| `debounce_delay_ms` | 0 | Above 0, an entity's writes within this many milliseconds are evaluated once (see [Folding quick writes](#folding-quick-writes)) |
| `startup_attempts` | 30 | How many times `Start` looks for `ENTITY_STATES` before it fails |
| `startup_interval_ms` | 500 | Milliseconds between those looks |

The two `startup_*` keys multiplied are also how long `Start` then asks graph-ingest for an answer, and how long a rule's
graph write waits when graph-ingest goes away later
([operations.md](operations.md#when-graph-ingest-goes-away-while-the-rules-run)).

`entity_watch_buckets`, a list of patterns older configurations carried, is refused, naming the key: delete it. The
boot also stops for an enabled entity rule with no entity input, an entity input when no rule has a pattern, a
`kv-watch` input on another bucket, with a key filter or with history, and a second `kv-watch` input. Each message
names the port, the rule or the key.

## Starting and stopping

`Start` waits for `ENTITY_STATES`, which graph-ingest creates, for up to `startup_attempts` × `startup_interval_ms`.
If the bucket has not appeared, `Start` fails with a transient error and holds nothing. A processor starts at most
once, so a second `Start` on the same processor is refused even after a failed one: once graph-ingest is up, build a
new processor from the same configuration, or restart the process.

A pack that can write the graph then waits until graph-ingest answers requests, and only then starts the watch. After
the same time again it stops asking, logs a warning and starts anyway
([operations.md](operations.md#which-packs-wait-for-graph-ingest)).

`Stop` first stops the watch, so nothing new arrives, then lets every entity update already accepted finish its rules,
actions and saves, then stops the rest. Work that had not started when the processor stopped, and writes still being
folded, are not lost: the next start replays the bucket and evaluates them.

## Startup replay and recovery

When the watch starts, it first delivers every entity already stored (the **replay**), then a marker saying the replay
is over, then each new write as it happens. Where nats.go places a write made while the replay is running, before or
after the marker, is not promised.

The first replayed delivery of an entity a rule watches is evaluated as a **bootstrap snapshot**. A rule whose saved
record says the entity matched, and that still matches, runs its `on_recovery` list, so work a crash interrupted can be
resumed (see [state-tracking.md](state-tracking.md)). Every later delivery of that entity is evaluated as a live
update. If the replayed value has already been replaced when it is read, the recovery waits for the entity's next
value it can evaluate, or ends at the entity's delete.

The processor does not rely on the watch delivering each entity once during the replay; if one arrives twice, the
recovery still runs once.

## Retries

Nothing redelivers an entity update, so the processor retries what can still succeed, first inside the update's own turn:

- A failed read of the entity, other than finding it gone, is tried again before any rule runs.
- A rule whose evaluation failed with an error classified transient, before any action was attempted (a lifecycle
  lookup during a server restart, for example), is evaluated again on its own, over the same value. The other rules
  are not run again.

A lifecycle lookup that graph-ingest does not take first waits for it, as a graph write does
([operations.md](operations.md#when-graph-ingest-goes-away-while-the-rules-run)), inside its attempt.

Each gets at most three attempts, one second and then two seconds apart. A rule that attempted an action is never
evaluated again for that update, even when saving its record failed, because actions are not undone. A failure that is
not transient (a value that cannot be decoded, an invalid rule, a record another writer changed) is not retried. A retry
holds the entity's queue for up to about three seconds, not counting a wait for graph-ingest, and the messages and
entities queued behind it wait.

When the three attempts all fail, the update **waits**: it is not marked done, it frees the entity's queue, and it is
logged at Error and counted `exhausted` once. Every five seconds each waiting update is queued again on its entity's
queue, behind whatever is already there, so a busy processor retries it later than that; each turn makes the three
attempts again, and a failure on a later turn is logged at Debug only. A turn evaluates only what the update still
owes: the rules that failed, or every rule when the entity itself could not be read. A waiting update ends when it
succeeds, when a later write or delete of the same entity is handled (its turn then does the work over the current
value, and a turn already queued for the waiting update does nothing), or when the processor stops; the next start's
replay then evaluates it, as for any update not finished. There is no limit on the turns: a failure that never clears
keeps the update waiting until the dependency is repaired or the pack is restarted.

A delete waits the same way, keeping the entity's records so the rule's `on_exit` can still read them. When a delete's
exits ran but deleting the entity's records failed, only that deletion is tried again, never the exits. While a delete
of an entity waits, the later writes of that entity wait behind it, so a recreated entity never reads the deleted
one's records: a delete whose failure never clears holds that one entity until it is repaired.

After a restart, a rule whose recovery failed keeps owing it: it recovers on the entity's next value it can evaluate,
even when a newer write arrives first, and the rules that already recovered do not recover again. The replay is not
finished until every owed recovery has run, or the entity was deleted.

No retry starts once the processor has stopped taking input or `Stop` has begun. The failure is counted `exhausted`,
nothing is saved for it, and the update stays unfinished, so the next start's replay evaluates it again. A delete cut
short this way also leaves the entity's records in place, so the replayed delete can still run the rule's `on_exit`.

## Deletes

A delete or purge of an entity is applied as delivered; the deleted value is never read. Each matching rule whose
record says the entity matched is evaluated as no longer matching, so its `on_exit` runs. Then every record of the pack
for that entity is deleted from `RULE_STATE`: when a rule held a record, and always when the pack also has a message
input, since its message rules may keep records keyed by the entity. A pack with no message input lists nothing for a
deleted entity none of its rules held a record for, so restarting over many deleted entities costs no listing of
`RULE_STATE`.

A delete is applied before a later recreation of the same entity is evaluated, so a recreated entity starts from no
record and enters afresh.

## Folding quick writes

With `debounce_delay_ms` above 0, the live writes of one entity that arrive within the window are **folded**: the rules
are evaluated once, over the entity's value when the window ends, and the update counts for every write it folded. The
replay is never folded, and a delete is never held: it drops the entity's folded write, even one a window's end has
already taken, and is applied at once. Folding drops the intermediate values, so a rule never sees a value that was
replaced within the window. At 0 nothing is folded, but a rule is still evaluated only over the value it was delivered
for while that value is current: a write already replaced by the time its turn comes evaluates nothing.

## Readiness

Each pack with an entity input publishes its readiness to the `GRAPH_STATUS` bucket under the key `rule.<pack_id>`,
so two packs never overwrite each other. The envelope reports `bootstrap_complete` once every entity in the replay has
been dealt with: evaluated, passed over, or failed and counted. A failure that is not transient is counted where it
happens and not held back, so `bootstrap_complete` means "replayed and dealt with", not "every rule succeeded"; an
update waiting after its attempts ran out (see [Retries](#retries)) is not dealt with yet, and holds it back. Each
waiting update is reported in the envelope as an unresolved failure, reason `exhausted`, which keeps the envelope
degraded while any waits. While the
pack is behind, the envelope turns degraded after 30 seconds with no update finished, as when an action holds an
entity's queue that long. When the processor stops taking input, the watch and the heartbeat that rewrites the envelope
stop with it: the envelope keeps its last state and goes stale, and `Health` names the stop.

A replayed entity whose recovery is still owed keeps the replay unfinished until a later delivery of that entity
settles it. If that later delivery were lost, the replay would never finish and the envelope would stay short of
`bootstrap_complete`: the stall is visible, not hidden. nats.go does not promise that a watch loses no delivery; how
far it buffers a watch whose reader is busy, and what it drops, is not promised either.

Rule packs register **no readiness gauges** and no counter of failed status publishes. The envelope on `GRAPH_STATUS`
and the component's Health are the only readiness signals for a rule pack: read the envelope with
`nats kv get GRAPH_STATUS rule.<pack_id>`, and watch Health for the states below. The readiness collectors the other
graph readers register carry no pack label, so a pack label for rule would change them for every reader.

## Health

Health is degraded, naming the cause, while any of these holds:

- the processor has stopped taking input (see [operations.md](operations.md#when-the-processor-stops-taking-input));
- the watch was lost (`ENTITY_STATES feed lost; restart the process`); only a restart brings it back;
- one or more entities are damaged (below);
- the state of `ENTITY_STATES` could not be read (`ENTITY_STATES status read failed`), as during a NATS outage, until
  a read succeeds again;
- one or more entity updates wait after their attempts ran out (`N unresolved failures: exhausted N`, see
  [Retries](#retries)), until each completes.

## Damaged entities

A stored value that does not decode as an entity is **damaged**. Its rules are not evaluated, it is counted `damaged`,
the first report of it is logged at Error, and Health names it. Every other entity keeps being evaluated. A later valid
write of the entity, or its delete, clears it, with no restart. A read of the entity that fails, or finds a newer value
or none, does not clear it: only a newer value that decodes, or the delete, is evidence the damage is gone.

## A rule sees its own writes

A rule whose action writes the entity it watches (through `add_triple`, for example) sees that write as a later update
of the entity, like any other. A `while_true` list that writes its own entity runs again on each write until its firing
cap stops it; the default cap is three. An action that sets `max_iterations: 0` has no cap and loops on its own writes,
as any rule loop does; give such an action a condition that stops matching.

## Deadlines

An entity rule with a `deadline` runs `on_deadline` once its condition has held for an entity that long. A pack with an
entity input starts a second input for it at `Start`, a durable consumer of the `RULE_DEADLINES` stream, whether or not
a rule has a deadline yet. [deadlines.md](deadlines.md) describes the timer, what a firing comes to and what is
promised.

## Run one copy of a pack

Run each pack that has an entity input as **one copy**. Every running copy watches every entity and evaluates its rules
for it: a watch is not shared or split between copies the way a `jetstream` consumer is, so two copies can publish one
alert twice and write one triple twice. Nothing in the processor stops a second copy; the deployment must. [How many
copies of a pack to run](configuration.md#how-many-copies-of-a-pack-to-run) has the rule for every kind of pack.

## Metrics and logs

| Metric | Labels | Meaning |
| --- | --- | --- |
| `semengine_rule_entity_updates_total` | `pack_id` | Entity updates whose evaluation ran, counted once its rules, actions and saves have finished, whatever the outcome |
| `semengine_rule_entity_failures_total` | `pack_id`, `reason` | Entity updates not fully handled: `exhausted`, `invalid`, `conflict`, `save`, `panic`, `damaged`, `notification` |
| `semengine_rule_firings_total` | `pack_id`, `rule_id` | Evaluations that attempted an action, entity and message rules alike |

| Message | Level | When |
| --- | --- | --- |
| `rule processor: entity update not fully handled; no entity write is delivered again` | Error | A rule, read or delete failed for an entity update, with its reason; for a transient failure that ran out of attempts, once, as the update starts to wait |
| `rule processor: entity update still fails; it waits to be evaluated again` | Debug | A waiting update's later turn failed again |
| `rule processor: stored entity is damaged; its rules are not evaluated until a valid write or a delete` | Error | The first report of a damaged entity |
| `rule processor: the ENTITY_STATES watch did not stop cleanly` | Warn | `Stop` stopped the watch and nats.go reported an error |

## Not available

- Changing which entities a pack watches while it runs: the watch is fixed at `Start`.
