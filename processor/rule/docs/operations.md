# Operations

How to run the rule processor, see what it is doing and find out why it refused to start. For its configuration, see
[configuration.md](configuration.md).

The processor reads messages from its `nats` and `jetstream` input ports and evaluates every message rule for each
one. With an entity input it also follows `ENTITY_STATES` and evaluates its entity rules for each entity written or
deleted; [entity-watching.md](entity-watching.md) describes that path, its readiness and its health in full. A cron
rule is fired by a timer inside the processor instead; see [Cron rules](#cron-rules).

## What a start does

The component manager builds the processor from its configuration, then calls `Initialize` and `Start`.

Building reads every rules file once and checks every rule, so a bad rule, an enabled rule no input feeds or an input
port the processor cannot read stops the boot there. See "What stops the boot" in [configuration.md](configuration.md#what-stops-the-boot).

`Start` then:

1. Refuses, before touching NATS, a pack that has projection contracts and no predicate reconciler, naming the pack.
   The composition root fixes this by calling `service.ConfigureRulePackMutations` before it starts the components.
2. Opens the `RULE_STATE` bucket as its owner, creating it when it is missing. A bucket that cannot be opened (for
   example, the NATS connection is gone) fails `Start`, and the processor holds nothing.
3. Builds what the actions send through: the publisher, the KV writer, the triple writer when
   `enable_graph_integration` is true, and the action executor.
4. With an entity input, opens the follower of `ENTITY_STATES`, waiting for the bucket up to `startup_attempts` ×
   `startup_interval_ms` (30 × 500 ms by default). A bucket that never appears fails `Start`, classified transient,
   and the processor holds nothing.
5. When an enabled rule can write the graph, waits until graph-ingest answers a request. An action whose write fails is
   not run again, so a rule that fired earlier could lose its write. After `startup_attempts` × `startup_interval_ms`
   more (15 s by default, and always 15 s without an entity input), `Start` stops asking, logs a warning, counts the
   start in `semengine_rule_starts_without_graph_ingest_total` and goes on, and graph writes fail until graph-ingest
   answers. If the context given to `Start` ends first, `Start` fails, classified transient, and the processor holds
   nothing. See [Which packs wait for graph-ingest](#which-packs-wait-for-graph-ingest).
6. Binds every message input: a core NATS subscription for each `nats` input, and for each `jetstream` input the
   pack's durable consumer, once its stream exists. With an entity input, it then binds the deadline input: it
   ensures the `RULE_DEADLINES` stream, checks a stream that already exists, and starts the pack's durable consumer
   `rule-<pack ID>-deadline` (see [deadlines.md](deadlines.md)). A failure here fails `Start`, and what was already
   bound is stopped.
7. With an entity input, starts the watch, which replays every stored entity and then follows new writes, and, with
   `debounce_delay_ms` above 0, the folding of quick writes. Nothing is evaluated for an entity before this step.
8. With enabled cron rules, reads each one's record and reports the ticks it missed while the processor was not
   running (see [Cron rules](#cron-rules)). A record that cannot be read or decoded fails `Start`, naming the rule.
9. Starts the cron timer, last, so no tick can arrive before the inputs and the executor exist.
10. Sets the pack's `semengine_rule_active_rules` series to the number of enabled rules, cron rules included.

### Which packs wait for graph-ingest

A pack waits when one of its enabled rules holds, in any action list:

- an `add_triple`, `remove_triple`, `update_triple`, `reconcile_predicates` or `lifecycle_*` action;
- with `enable_graph_integration` on, an action type the product registered;
- with `enable_graph_integration` on, in a rule other than a cron rule, any action with a firing cap, `publish` and
  `update_kv` included, because the first skip at the cap writes the `rule.action.capped` statement. An action that
  leaves `max_iterations` out has a cap of 3.

So a pack that only publishes, in a program without graph-ingest, can start 15 s late. To avoid that, turn
`enable_graph_integration` off, or set `max_iterations: 0` on each action.

While `Start` waits, the pack takes no input. It does not receive core NATS messages sent then, nor, before the pack's
durable consumer first exists, `jetstream` messages sent then under `deliver_policy: new`, the default. A cron tick
due then does not run; `Start` reports it as missed when the rule has a saved check time, which a new rule has not
(see [Cron rules](#cron-rules)).

The time is a limit on asking. When the NATS server stops reading the program's connection, a request already on its way
can hold `Start` longer, until the NATS client's write timeout ends it (one minute by default).

### When graph-ingest goes away while the rules run

A graph write that graph-ingest did not take **waits** where it stands in its action list and is sent again every
100 ms. The actions before it do not run again; those after it run once it is done. So a restart of graph-ingest costs
time and not writes. The same holds when a running pack gets its first rule that can write the graph (`ApplyRules`, or
a stored rule) before graph-ingest answers.

- **What waits:** the triple, `reconcile_predicates` and `lifecycle_*` actions, a product action's `Outputs.AddTriple`,
  the `rule.action.capped` statement, and the read of an entity's lifecycle state for a rule's conditions. A request a
  product action makes over its own connection, or by calling the lifecycle manager it is given, does not.
- **What is sent again:** only a request that certainly did nothing, because the client was not connected, nothing was
  subscribed to take it, or graph-ingest answered that it has not started. One that got no reply may have been carried
  out, and is sent once.
- **For how long:** `startup_attempts` × `startup_interval_ms`, 15 s by default and always without an entity input. It
  counts from the first refused request, for all requests of the pack together. After it, each request is sent once
  until graph-ingest replies to one. A pack whose `Start` gave up waiting begins there.
- **What it holds up:** the action keeps its place in the queue of its message or entity, and other keys can share that
  queue, so rules that only publish wait too. A `jetstream` message stays in progress and is not delivered again. A
  cron tick that comes due while the rule's last one waits is skipped.

Two things to know when the wait is long or often reached:

- A `nats` input's messages wait in the NATS client, which drops what comes after its buffer is full, with a
  `slow consumer` line in the log. The processor counts nothing for them. The buffer is the client's default for each
  subscription: 500,000 messages or 64 MiB, measured with nats.go v1.56.0, and another version can have another. Over
  15 s that is about 33,000 messages or 4.3 MiB a second. Use a `jetstream` input when more can arrive.
- Rules that write the same named `subject` for different entities can land their waiting writes in any order.

### When a graph write is still lost

`semengine_rule_action_failures_total` and an Error line report each one. Nothing runs it again.

- graph-ingest stays away longer than the wait, or answers only after `Start` has stopped asking.
- graph-ingest was killed or hung with the request in flight: the write may or may not have been made.
- The processor stops while graph-ingest is away: a write that waits then fails, and none begins to wait, so `Stop` does
  not wait for graph-ingest. In a program that runs both, graph-ingest stops after the rules, so the writes of the work
  they finish while stopping are taken.

### After the start

The inputs' work runs under a context of the processor's own, which only `Stop` ends, so ending the context passed to
`Start` stops nothing. The processor starts once: a second `Start` is refused.

`Stop` first stops the cron timer, so no further tick is admitted, then stops the entity watch and every input taking
messages. It lets each cron tick, message and entity update already accepted finish its rules, actions, save and
settlement, waits for all of that work, then removes the pack's active-rules and next-tick series. If the context
given to `Stop`
ends first, `Stop` returns that context's error and keeps everything; a later `Stop` waits again. An action that never
returns therefore keeps `Stop` waiting until its context ends. A second `Stop` after one that returned nil does
nothing.

## Settling a message

**Settling** a `jetstream` message means telling the server what became of it: acknowledged (done, never delivered
again), retried after a delay, or terminated (never delivered again). The processor settles each message once, after
every message rule has been evaluated for it, by what the rules did. While it works, it tells the server the
message is still in progress, every `heartbeat_interval`, so a message waiting behind a slow one for the same key is
not delivered again meanwhile.

| What happened | Settlement | Counted as `reason` |
| --- | --- | --- |
| Every rule was evaluated; failed actions were logged, counted and saved | Acknowledged | none |
| The payload declares no fields a rule can read and offers no refused `RuleEntityID()`, so no rule was evaluated | Acknowledged | none (`semengine_rule_unreadable_payloads_total`) |
| Every failure was a transient one before any action, no action was attempted, and another delivery is allowed | Delivered again after 5 s | `transient` |
| The same, on the last delivery `max_deliver` allows | Terminated | `exhausted` |
| The message did not decode, or failed validation | Terminated | `decode` |
| A save met a record another writer changed | Terminated | `conflict` |
| A rule failed before any action, not transiently (an `entity_id` or `RuleEntityID()` that is not an entity ID, a condition value that cannot be filled) | Terminated | `invalid` |
| A save failed after the rule's actions ran | Terminated | `save` |
| A rule's evaluation panicked | Terminated | `panic` |
| A rule failed transiently, and an action was attempted for the message | Terminated | `partial` |

A terminal outcome wins over a retry, whatever the rule order. Once any action was attempted for a message, the
processor never asks for it to be delivered again, because actions are not undone. A publish action whose stream is
missing counts as an attempted action that failed: the message is acknowledged when the rest completes.

Every row but the first two logs one Error line naming the pack, port, rule, key and reason, counts the reason in
`semengine_rule_message_failures_total`, and counts one error on the component's health.

A core NATS message is evaluated the same way and logged and counted the same way, but it has nothing to settle: core
NATS delivers it once.

**What is not promised.** A settlement the server never receives (the connection breaks under it) leaves the message
unsettled, and the server delivers it again when another delivery is allowed, even after its actions ran or after
the acknowledgement call reported success. A failed settlement call is logged and counted once as `settle` and not
tried again. So a product action can now and then run twice for one message. Stopping work on one copy of the
processor does not stop another replica from receiving the message.

## When the processor stops taking input

Some deliveries cannot be worked on safely: a message that arrives when `max_live_deliveries` messages are already
held, or one the delivery machinery reports it must stop (its metadata cannot be read, for example). For each, the
processor leaves the message **unsettled**, for the server to deliver again, logs it at Error, counts it as
`interrupted`, and then stops taking input on every input:

- every `jetstream` consumer stops asking for messages, so messages not yet delivered stay on their streams;
- work already running finishes and settles; work waiting for its turn on a key starts no action and is left
  unsettled too;
- core NATS messages arriving afterwards are dropped and counted as `interrupted` (the first one per input is logged;
  core NATS does not deliver them again);
- the entity watch stops, so no entity rule is evaluated for a later write; entity updates waiting for their turn start
  nothing and are evaluated by the next start's replay;
- Health reports the processor degraded, naming the input, until it is restarted. Nothing restarts it on its own.

Nothing is retried or terminated because of the stop, so no message is ended `exhausted` by it. Restart the
processor (or its process) to take input again; the server then delivers the unsettled messages again.

`RULE_STATE` keeps every record until something deletes it: it has no expiry, and the processor sets none. A bucket
that already exists with an expiry or a size limit is corrected or refused when `Start` opens it, as for every bucket
the framework owns. Nothing else may write the bucket: a rule's `update_kv` action refuses it, so a rule cannot
rewrite a cap or a cooldown. Records of a rule that is removed stay; removing them is not done by the processor.

## Metrics

The processor registers its collectors on the metrics registry the component manager hands it, never on Prometheus'
global registry. With no registry it registers nothing, and the collectors still count.

| Metric | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `semengine_rule_active_rules` | gauge | `pack_id` | Enabled rules of a running pack; set by `Start`, changed by each accepted rule change, removed by `Stop` |
| `semengine_rule_starts_without_graph_ingest_total` | counter | `pack_id` | Starts of a pack that can write the graph that went on although graph-ingest had not answered; see [Which packs wait for graph-ingest](#which-packs-wait-for-graph-ingest) |
| `semengine_rule_reloads_total` | counter | `pack_id`, `outcome` | Attempted activations of a rule set, `outcome` `applied` or `refused`; see [Changing rules while the processor runs](#changing-rules-while-the-processor-runs) |
| `semengine_rule_messages_total` | counter | `pack_id`, `port`, `keyed` | Messages read and decoded, by input port and whether an `entity_id` or `RuleEntityID()` keyed them |
| `semengine_rule_firings_total` | counter | `pack_id`, `rule_id` | Rule evaluations that attempted an action, one that then panicked included |
| `semengine_rule_message_failures_total` | counter | `pack_id`, `reason` | Messages not taken to an acknowledgement, by the reasons in "Settling a message", plus `interrupted`, `settle`, and `notification` (a rule-event notification not sent, which changes no message's settlement) |
| `semengine_rule_unreadable_payloads_total` | counter | `pack_id`, `rule_id`, `payload_type` | For each message rule, messages whose payload declares no fields a rule can read |
| `semengine_rule_entity_updates_total` | counter | `pack_id` | Entity updates whose evaluation ran, counted once its work has finished |
| `semengine_rule_entity_failures_total` | counter | `pack_id`, `reason` | Entity updates not fully handled: `exhausted`, `invalid`, `conflict`, `save`, `panic`, `damaged`, `notification` |
| `semengine_rule_events_published_total` | counter | `pack_id`, `event_type` | Messages the processor sent: `action_publish`, a publish action's message, and `rule_event`, a rule-event notification. A failed send counts nothing |
| `semengine_rule_action_capped_total` | counter | `pack_id`, `rule_id`, `action_type` | Actions skipped because their firing count reached the cap |
| `semengine_rule_action_failures_total` | counter | `pack_id`, `action_type`, `class` | Actions that failed, `when` guards that could not be evaluated, and failed `rule.action.capped` writes (`action_type` is `cap_fact`) |
| `semengine_rule_cron_ticks_total` | counter | `pack_id`, `rule_id`, `status` | Cron ticks by what became of them: `success`, `error` (an action failed or its guard could not be evaluated), `denied`, `cooldown_skipped`, `every_n_skipped`, `inflight_skipped` (the rule's previous tick was still queued or running) and `halted` (the processor had stopped taking input) |
| `semengine_rule_cron_failures_total` | counter | `pack_id`, `reason` | Cron ticks not fully handled: `read` (the record could not be read, so the tick ran nothing; a failed read at start counts here too), `save` (the actions ran and the record was not saved) and `panic` |
| `semengine_rule_cron_missed_ticks_total` | counter | `pack_id`, `rule_id` | Ticks the startup report counted as missed, summed over starts |
| `semengine_rule_cron_next_tick_timestamp_seconds` | gauge | `pack_id`, `rule_id` | A running cron rule's next scheduled tick, in Unix seconds; removed by `Stop` |
| `semengine_rule_deadlines_total` | counter | `pack_id`, `status` | Deadline timers by what became of them: `armed`, `fired`, `stale` and `waiting`; see [deadlines.md](deadlines.md#metrics) |

Two processors on one registry share the collectors, and `pack_id`, which every one carries, tells their series apart.
A rule ID is unique inside one pack only, so a query by `rule_id` names the `pack_id` too, or it returns one series for
each pack that has a rule with that ID.

A pack's two `events_published_total` series exist from the moment its processor is built, so a scrape reads 0 rather
than no answer.

Not present: counters for evaluations, state transitions and evaluation latency, and, for a pack with an entity input,
readiness gauges and a counter of failed status publishes. Such a pack's readiness is its envelope in `GRAPH_STATUS`,
under `rule.<pack_id>`, and its Health (see [entity-watching.md](entity-watching.md#readiness)).

## Cron rules

A cron rule's schedule is kept by a timer in the processor's memory, rebuilt at each `Start`. What survives a restart
is the rule's one record in `RULE_STATE`, at `<pack ID>.<rule ID>.schedule` (see "Reading a record"). It holds when
the rule last ran its actions, its every-N count and the last tick the processor handled, which is stored even when a
cooldown or the count held the actions back. [configuration.md](configuration.md#cron-rules) says how to write one.

Each tick runs on the keyed pool's lane for the rule, so one rule's ticks run one at a time. The pool has eight lanes
shared by every rule and message key, so rules whose keys share a lane can delay one another. A tick that comes while
the rule's previous tick is still queued or running is skipped, logged and counted `inflight_skipped`; the timer does
not skip it. A tick that comes after the processor stopped taking input runs nothing and counts `halted`.

### Missed ticks

A tick the processor was not running for is never run afterwards. At `Start`, before the timer starts, the processor
estimates how many there were, once for each enabled cron rule that has a record:

1. It takes one report time for the pack.
2. It counts the instants the rule's schedule names strictly after the record's last handled tick and through the
   report time, stopping at 100.
3. For a count above 0 it logs one warning naming the rule, the count and the interval counted, and adds the count to
   `semengine_rule_cron_missed_ticks_total`. At the cap the count is reported as "at least 100".

A rule with no record, which is a first start, reports nothing. The report runs no action and writes nothing. These are
the limits of the estimate:

- It is a count of scheduled instants since the last saved tick, not a list of ticks that failed to run.
- The counter sums what each start observed. Starting again before another tick is saved reports the same gap again.
- A tick whose actions ran but whose save failed or was lost can show up in the gap.
- For `@every`, the last saved tick is the origin of the interval, so the count follows from that time.
- A running timer does no such count. The processor makes no promise to reconstruct ticks that did not happen while
  the host slept or its clock changed.

### Start fails on a damaged record

A missing record is a normal first start. Any other failure reading or decoding a rule's record at start counts a
`read` failure and fails `Start`, naming the rule and the cause, so a timer never starts over a record it could not
read. Nothing is run and the stored bytes are left as they were. Fix or delete the record (see "Reading a record"),
then start again. If the context passed to `Start` ends during the check, `Start` returns that context's error.

A failed read during a running tick is different: that tick runs nothing, is counted under `read` and logged at
Error, and the next tick tries again. A save that fails or finds the record changed is logged and counted under
`save`; the actions already ran, and the next tick reads whatever record is stored, so a cooldown may fail to hold for
one tick.

### One copy

Run one copy of a pack with an enabled cron rule. A second copy schedules the rule on its own timer, so its actions can
run again, at the same time or at another. A save refused because the record changed since that copy read it does not
undo them. [How many copies of a pack to run](configuration.md#how-many-copies-of-a-pack-to-run) has the rule for every
kind of pack.

## Status

A component manager started with debug on reports the processor's status. The route is `status/<instance name>`
under the manager's prefix, with `?debug=true`:

```json
{"rules_loaded": 2, "rules_enabled": 0}
```

`rules_loaded` counts every rule the live set holds, disabled ones included; `rules_enabled` counts the enabled ones.
Both change only when a new rule set is accepted, so the status answers the same before `Start`, after it and after
`Stop`, until a change is applied. A refused change leaves them as they were.

Health and data flow are the component shell's. Data flow counts every message the processor reads, and its bytes,
and every entity it reads; each message or entity update not fully handled counts one error. Health is degraded,
naming the input, once the processor has stopped taking input (see above), until it is restarted, and, with an entity
input, while the watch is lost, an entity is damaged, the state of `ENTITY_STATES` cannot be read, or an entity
update waits after its attempts ran out (see [entity-watching.md](entity-watching.md#health)).

## Reading a record

The evaluation stores one JSON record per rule and key in `RULE_STATE`, under `<pack ID>.<rule ID>.<entity key>`. With
the `nats` command, for a pack `drone-operations`:

```bash
nats kv ls RULE_STATE
nats kv get RULE_STATE "drone-operations.battery-low.acme.logistics.robotics.fleet.drone.drone-007"
```

A cron rule's record is `<pack ID>.<rule ID>.schedule`, for example `nats kv get RULE_STATE "drone-operations.nightly-report.schedule"`.

[state-tracking.md](state-tracking.md) lists the record's fields. Entity rules and keyed messages store records; an
unkeyed message stores none. Deleting an entity deletes the pack's records for it.

## Logs

The processor logs through `slog`, on the default logger:

| Message | Level | When |
| --- | --- | --- |
| `rule action failed` | Error | An action returned an error; the list went on |
| `rule action skipped at its firing cap` | Warn | An action's count reached its cap |
| `rule could not write that an action is capped` | Error | The `rule.action.capped` statement could not be written |
| `rule processor: graph-ingest does not answer; the rules start without it ...` | Warn | `Start` waited for graph-ingest in vain; the line gives `pack_id`, how long it `waited`, the `limit` and the last `error`. Graph writes fail, and are not run again, until graph-ingest answers |
| `rule processor: graph-ingest does not take the rules' requests; they wait and are sent again` | Warn | Once for each outage, at the first refused request; the line gives `pack_id`, the `limit` and the `error`. Any reply ends an outage, and a stopping graph-ingest still answers the requests it holds, so one restart under load can log a few of these lines within milliseconds. See [When graph-ingest goes away while the rules run](#when-graph-ingest-goes-away-while-the-rules-run) |
| `rule processor: graph-ingest still does not take the rules' requests ...` | Warn | Once for each outage that lasts longer than the `limit`. Until graph-ingest answers, each graph write is sent once, and is lost when it fails |
| `rule processor: message terminated (<reason>) ...` | Error | A `jetstream` message was terminated, by a reason in "Settling a message" |
| `rule processor: message failed transiently before any action ...` | Error | A `jetstream` message will be delivered again after the retry delay |
| `rule processor: core NATS message not fully handled ...` | Error | A core NATS message's rules failed; it is not delivered again |
| `rule processor: settling a message failed ...` | Error | The settlement call failed (`settle`) |
| `rule processor: delivery left unsettled ...` | Error | A delivery was interrupted and the processor stopped taking input |
| `rule processor: core NATS message not evaluated ...` | Error | A core message's evaluation could not start or ended outside its rules; the processor stopped taking input |
| `rule processor: core NATS message dropped ...` | Error | The first core message an input dropped after the stop; later ones are counted only |
| `rule processor: rule-event notification not sent ...` | Error | The first notification that failed since the processor started; later ones are counted (`notification`), not logged. The message is settled by its rules |
| `rule processor: cron rule missed ticks while the processor was not running; they are not run` | Warn | At start, a rule's schedule named ticks after its last handled tick; the line gives `missed_ticks`, `counted_after` and `counted_through` |
| `Stored rules not applied; the last accepted rule set stays active` | Error | The `ConfigManager` built a rule set the processor, or a stored rule's decode, refused; the line gives `pack_id`, the `error` and a `remedy`. Logged by the config manager's own logger, not the processor's |
| `rule processor: cron tick skipped: the rule's previous tick is still queued or running` | Warn | A tick came while the rule's last tick had not finished |
| `rule processor: cron tick not fully handled` | Error | A tick's record could not be read or saved, or the tick panicked; the line gives the `reason` |
| `rule processor: cron tick not run: it did not reach its lane` | Error | A tick was admitted and could not be queued |
| `rule cannot read this payload type ...` | Warn | Once per rule and payload type: the payload declares no rule-readable fields |
| `rule evaluated a message with no entity_id ...` | Warn | Once per rule: it evaluated an unkeyed message, which keeps no record (the line names the JSON type when `entity_id` is there but not a string; the remedy names both ways to key a message) |
| `rule processor: entity update not fully handled ...` | Error | An entity update's rule, read or record deletion failed, with its reason |
| `rule processor: stored entity is damaged ...` | Error | The first report of an entity whose stored value does not decode |
| `rule processor: the ENTITY_STATES watch did not stop cleanly` | Warn | `Stop` stopped the watch and nats.go reported an error |

The action lines name the rule, and the key where there is one. The `rule processor:` lines name the pack, the port
where there is one, and the reason.

## When something is wrong

| Symptom | Cause and fix |
| --- | --- |
| The boot stops with `no input feeds it` | An enabled entity rule has no entity input, or an enabled message rule has no message input. Add a `kv-watch` input of `ENTITY_STATES` or a `nats` or `jetstream` input, or disable the rule |
| The boot stops naming `entity_watch_buckets` | The key is gone: the rules' patterns decide what the entity input watches. Delete it |
| `Start` fails waiting for `ENTITY_STATES` | graph-ingest has not created the bucket. Start graph-ingest first, or raise `startup_attempts` |
| `Start` takes 15 s and logs `graph-ingest does not answer` | The pack can write the graph and nothing answered as graph-ingest. Start graph-ingest, or raise `startup_attempts` when it needs longer. A pack that only publishes can turn `enable_graph_integration` off |
| Health names a damaged entity | Its stored value does not decode, so its rules are skipped. Write a valid value or delete the entity |
| The `rule.<pack_id>` envelope never reports `bootstrap_complete` | An entity update still holds its turn (an action that does not return), or the processor stopped taking input. Check Health and the Error lines |
| Health names `unresolved failures: exhausted` | Entity updates wait after a transient failure (a NATS outage, the lifecycle store, the deadline stream) ran out of attempts; they are tried every five seconds. Read the Error lines for the failure and repair it, or restart the pack |
| The boot stops naming an input port | The port's kind, subject count, name, `ack_policy` or `max_ack_pending` cannot be read from; the message says which. See [configuration.md](configuration.md#inputs) |
| The boot stops naming the payload registry | The processor has an input and the component was given no payload registry to decode messages |
| `Start` fails naming a stream | A `jetstream` input's stream was not found. `storage unavailable: retry failed after 30 attempts` means every lookup failed, and the message ends with what the last one got. `retry cancelled` means the context your program gave to `Start` ended first, perhaps before the first answer; `last lookup:`, when it is there, is what the last lookup got before that. `stream not found`: create the stream, or start what creates it first. `context deadline exceeded` from a lookup: it got no answer. The connection may be down, or the user may lack permission to look up the stream, which the server does not answer; a `NATS error` log line saying `Permissions Violation` shows the second |
| Health is degraded, naming an input | The processor stopped taking input after an interrupted delivery. Read the `delivery left unsettled` line for the cause, then restart it |
| `semengine_rule_unreadable_payloads_total` rises | A payload type declares no rule-readable fields, so no rule can match it. Implement `message.RuleReadable` on it |
| A rule's cooldown or cap never applies | Its messages are unkeyed. Send a `core.json.v1` payload with a string `entity_id`, or implement `message.RuleKeyed` on the typed payload |
| The boot stops naming a key | The key is not a processor setting, is repeated, or has the wrong capitals |
| The boot stops naming a rule, a source and a position | `Load` refused the rule. The message gives the cause; the rule's source is the file and element, or `inline_rules[<index>]` |
| `Start` fails naming a pack with projection contracts | No predicate reconciler was given. Call `service.ConfigureRulePackMutations` before starting the components |
| `Start` fails acquiring `RULE_STATE` | The bucket could not be created or opened, for example because NATS is unreachable. The error names the cause |
| `Start` fails naming `RULE_DEADLINES` and a setting | The stream exists with a setting that cannot keep the deadline contract. Delete the stream, or fix that setting, so `Start` can create it as [deadlines.md](deadlines.md#the-stream-and-the-consumer) lists |
| A rule using a `lifecycle_*` action is refused | Register the processor with `rule.RegisterWith` and a lifecycle manager |
| A triple action is refused | Set `enable_graph_integration` to `true` |
| `Start` fails naming a cron rule and its record | The record could not be read or decoded. Fix or delete it, then start again |
| A cron rule logs `skipped` and counts `inflight_skipped` | Its actions take longer than its schedule. Lengthen the schedule or make the actions faster |
| A cron rule's ticks stop and `cron_failures_total{reason="read"}` rises | `RULE_STATE` could not be read; each tick runs nothing until it can |
| A cron rule runs more often than its schedule says | Two copies of the pack may be running. Stop one |
| A cron rule fires at the wrong hour | Its schedule has no zone, so it follows the host's local zone. Add a `CRON_TZ=` prefix |

## Changing rules while the processor runs

Rules change without a restart, either directly (`Processor.ApplyRules`) or through stored rules (`ConfigManager`);
[examples.md](examples.md) has code and [configuration.md](configuration.md#changing-rules-while-the-processor-runs)
the full rules of a change. What to know when running it:

- A change is the whole rule set or nothing. A refused one leaves the rules, the cron timer, the status and the
  active-rules gauge as they were.
- Work already accepted finishes with the rules it started with: a message being evaluated, an entity update and a
  cron tick take the live set once. A change does not wait for them.
- A change touches no `RULE_STATE` record and replays no entity. A rule's cooldown, counts and cron schedule record
  carry over under its ID through an edit, a removal and a re-add; a removed rule's records stay (see "Reading a
  record").
- Nothing runs for the change itself: no exit actions for a removed rule, no recovery, no missed-tick report for a
  cron rule added while running.
- The first enabled cron rule applied to a running pack starts the timer. A cron rule whose schedule did not change
  keeps its place; one whose schedule changed gets a new next tick. A tick that finds the rule's previous tick still
  queued or running is skipped and counted `inflight_skipped`, across an edit or a removal and re-add too.
- Once `Stop` has begun, a new rule set is refused.
- When a pack's first rule that can write the graph is added before graph-ingest answers, its writes wait: see
  [When graph-ingest goes away while the rules run](#when-graph-ingest-goes-away-while-the-rules-run).

**Telling whether a change took effect.** `semengine_rule_reloads_total{pack_id,outcome}` goes up by one for each
attempt: every `ApplyRules` call, and every set the `ConfigManager` builds, including one refused before the processor
sees it because a stored rule's JSON does not decode. A `SaveRule` or `DeleteRule` that returns nil only says the
change is stored; it does not say the set was accepted. `semengine_rule_active_rules`, the status and
`Processor.Rules` show what is live.

**A refused stored change.** The `ConfigManager` logs `Stored rules not applied; the last accepted rule set stays
active` at Error, with the cause and, when one stored rule is at fault, its name, and the last accepted set keeps
running. The next change to any stored rule tries the current whole set again, so a still-invalid rule keeps the set
refused until it is corrected or deleted. A stored rule that is refused at boot fails `Start` instead.

**One config manager per pack.** Each `ConfigManager` serves one pack, whose stored rules live under
`rules.<pack_id>.<id>`. A stored rule for another pack never reaches it, and rules for a pack with no config manager stay
in the bucket unused, with no log line.

**Rules stored without a pack.** `ConfigManager.Start` fails, before applying anything, if the bucket holds a key
`rules.<id>`. The error lists each one with the key it would have in this config manager's pack; if another
pack owns the rule, use that pack's ID. Move them as [MIGRATION.md](../MIGRATION.md#from-an-earlier-semengine-release)
shows, then start again.

**The first read of stored rules.** `ConfigManager.Start` fails, before applying anything, if a write to the pack's
stored rules landed while the configuration manager was first reading them. The error names two sequence numbers; start
the process again to read a fresh snapshot. See [config/README.md](../../../config/README.md#key-families).

## Not available yet

- Changing which entities a pack watches while it runs: the watch is fixed at `Start`.
- Changing configuration while the processor runs: ports, the entity watch and the pack's other keys take effect at the
  next boot. Rules are the exception; see below.
