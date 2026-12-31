# Configuration

The rule processor's configuration, key by key. A processor is built from this configuration when the component
manager creates the instance, and the whole configuration is checked then: a mistake stops the boot, naming the
key, the rule or the file, rather than leaving a rule that never runs.

The processor reads messages from its input ports and evaluates its message rules for each one, and, with an entity
input, follows the stored graph and evaluates its entity rules for each entity written or deleted. See
[operations.md](operations.md) for what a running processor does with each message, and
[entity-watching.md](entity-watching.md) for the entity input.

## Example

```json
{
  "type": "processor",
  "name": "rule-processor",
  "enabled": true,
  "config": {
    "pack_id": "drone-operations",
    "enable_graph_integration": false,
    "ports": {
      "inputs": [
        {"name": "telemetry", "config": {"kind": "jetstream", "stream_name": "TELEMETRY", "subjects": ["drone.telemetry"]}}
      ],
      "outputs": [
        {"name": "alerts", "config": {"kind": "nats", "subject": "alerts.battery.low"}}
      ]
    },
    "rules_files": ["/etc/rules/alerts.json"],
    "inline_rules": [
      {
        "id": "battery-low",
        "type": "expression",
        "conditions": [
          {"field": "$message.battery", "operator": "lt", "value": 20}
        ],
        "on_enter": [
          {"type": "publish", "subject": "alerts.battery.low"}
        ]
      }
    ]
  }
}
```

The `config` object holds the keys below. `name` is the name the processor is registered under, `rule-processor`.

## Keys

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `pack_id` | string | none, required | The rule pack's name |
| `ports` | object | the `graph_mutations` output | Input ports the messages and entities come from, and output ports for the rules' actions |
| `rules_files` | array of strings | none | Paths of JSON files, each holding one rule or an array of rules |
| `inline_rules` | array of objects | none | Rules written in the configuration |
| `enable_graph_integration` | bool | `false` | Lets the pack's triple actions write to the graph |
| `projection_contracts` | array | derived from the rules | The pack's projection contracts |
| `max_live_deliveries` | whole number | twice the input's `max_ack_pending` | Most messages each `jetstream` input holds at once |
| `debounce_delay_ms` | whole number | 0 | Entity input only: folds an entity's live writes within this many milliseconds into one evaluation |
| `startup_attempts` | whole number | 30 | Entity input only: how many times `Start` looks for `ENTITY_STATES`; with the interval, also how long it then asks graph-ingest for an answer, and how long a graph write waits when graph-ingest goes away later |
| `startup_interval_ms` | whole number | 500 | Entity input only: milliseconds between those looks |

Any other key is refused, naming the key; `entity_watch_buckets`, which older configurations carried, is one of them.
The three entity input keys are refused, naming the key, when the processor has no entity input, whatever their value,
and so is a value below 0; 0 takes the default. A key repeated in the configuration, or spelled with other capitals
(`PACK_ID`), is refused as well, and so is any data after the closing brace.

### pack_id

The rule pack's name. A **rule pack** is the set of rules one processor loads. The name is the prefix of every record
the pack stores in `RULE_STATE` and the label on the pack's metrics, so two packs on one deployment need different
names. Every running copy of one pack has the same name; whether a pack may run as more than one copy is in
[How many copies of a pack to run](#how-many-copies-of-a-pack-to-run).

It must be 1 to 246 bytes of letters, digits, `_`, `=` and `-`. The check is `rulepack.ValidateID`; nothing is
trimmed or folded.

### ports

Input and output ports, in the common port shape. Absent, the processor has no input and one output,
`graph_mutations`, the request port through which `reconcile_predicates` actions write to the graph. A `ports` object
that is present replaces that default, so list `graph_mutations` again if the pack still needs it.

#### Inputs

A **message input** is of kind `nats` or `jetstream` and names exactly one subject; an input naming no subject or
several is refused. A processor with a message input needs the product's payload registry, the component dependency
that decodes messages, and refuses to build without one.

The **entity input** is one input of kind `kv-watch` on `ENTITY_STATES`, with no key filter and no history:

```json
{"name": "entities", "config": {"kind": "kv-watch", "bucket": "ENTITY_STATES"}}
```

It feeds every **entity rule**, an enabled rule with an `entity.pattern`; the rules' patterns decide which entities
they run on. A second `kv-watch` input, one on another bucket or with a key filter or history, and an entity input
when no rule has a pattern are refused. Any other kind of input is refused, naming the port and its kind. What the
entity input does is in [entity-watching.md](entity-watching.md).

Every message, from every message input, is decoded through the payload registry and evaluated by every **message
rule**: an enabled rule with no `entity.pattern`. The rules run in load order. An enabled entity rule with no entity
input is refused, and so is an enabled message rule when there is no message input.

**The message key.** A message is **keyed** when its payload is a `core.json.v1` (generic JSON) payload whose
`entity_id` is a string holding an entity ID, or a typed payload implementing `message.RuleKeyed`, whose
`RuleEntityID()` returns the entity ID. A typed and a generic message with the same key share one record. A keyed
message is evaluated against the record its rule keeps for that entity (see [state-tracking.md](state-tracking.md)), so
cooldowns, `fire_every_n_events` and firing caps apply, and messages of one key are evaluated one at a time. They take
their turn in the order they reach the key's queue, which is not promised to be the order they were published or
delivered in: each `jetstream` delivery is decoded and queued by its own goroutine, so a later delivery can be queued
first. Any other message is **unkeyed**: a typed payload without `RuleKeyed` (even one with an `entity_id` field or an
`EntityID()` method, as a `graph.Graphable` has), or a generic payload without a string `entity_id`. An unkeyed message
is evaluated against a fresh record that is neither read nor saved, so a match runs `on_enter` every time and `on_exit`
never; `fire_every_n_events` above 1 never fires, as each count starts fresh, a cooldown never holds, and no cap binds,
the default cap of three included. Each rule logs this once, at Warn. An `entity_id` string, or a `RuleEntityID()`, that
is not an entity ID, an empty one included, fails every rule before any action.

**A `nats` input** is a core NATS subscription. Core NATS delivers a message at most once: a message sent while the
processor is not subscribed, or one whose rules fail, is not delivered again. Each running copy of the processor
(each replica) receives and evaluates every message. Use a `jetstream` input for anything that must not be lost.

**A `jetstream` input** reads its stream through a durable consumer named `rule-<pack_id>-<port name>`. Copies of one
pack share that consumer and split its messages ([How many copies of a pack to run](#how-many-copies-of-a-pack-to-run)
says when a pack may have more than one); two packs on one subject each have their own and each read every message. The
port's name must fit in a consumer name: no white space, `.`, `*`, `>`, `/` or `\`, and the whole name at most 255
bytes. It must not hold `-` either, because a `pack_id` may: pack `a-b`'s port `c` and pack `a`'s port `b-c` would both
be `rule-a-b-c`, and the two packs would split each other's messages. Use `_` instead (`b_c`). The consumer settings
come from the port:

| Port key | Default | Rule |
| --- | --- | --- |
| `stream_name` | none, required | The stream must exist; `Start` waits for it (about 30 lookups, backing off to 2 s), then fails |
| `ack_policy` | `explicit` | `explicit` or left out; `none` and `all` are refused, as they cannot settle each message on its own |
| `deliver_policy` | `new` | A first boot reads only messages published after it, unless the port says otherwise |
| `max_deliver` | 3 | The most times the server delivers one message |
| `ack_wait` | 30 s | How long the server waits for a message to be settled before delivering it again |
| `heartbeat_interval` | a quarter of `ack_wait` | How often the processor tells the server a message is still being worked on; `Start` refuses one too long for the wait |
| `max_ack_pending` | the server's, 1000 | Messages the server lets the consumer hold unsettled; `-1` (no limit) is refused |

How the processor settles each message, and what happens when something fails, is in
[operations.md](operations.md#settling-a-message).

#### Outputs

A publish action sends its message to a stream when the action's subject matches the subject of an output port of
kind `jetstream`, under NATS wildcard rules: `*` stands for one token and a final `>` for one or more. The publish
then waits for the stream to acknowledge the message. It never falls back to core NATS: if the stream is missing or
refuses the message, the action fails, classified transient, and counts as an attempted action. Any other subject
goes out as a core NATS message, which nothing acknowledges.

```json
{
  "ports": {
    "outputs": [
      {"name": "tasks", "config": {"kind": "jetstream", "stream_name": "AGENT_TASKS", "subjects": ["agent.task.*"]}}
    ]
  }
}
```

With this port, a publish to `agent.task.coordinator` goes to `AGENT_TASKS`; a publish to `agent.task.coordinator.done`
does not match `agent.task.*` (one token too many) and goes out as a core NATS message.

An output port named `rule_events` receives a notification each time a rule fires; see
[actions.md](actions.md#the-rule-event-notification). It must name one subject: on a `rule_events` port naming
none or several, every notification fails and is counted, and nothing else changes.

### rules_files

Paths of JSON files. Each file is read once, when the processor is built. A file whose first non-space character is
`[` holds an array of rules, and each element's source is `<path>[<index>]`; any other file holds one rule, and its
source is the path. Files load in the order listed, then the inline rules.

An unreadable file, or a `[` file that is not an array of rules, stops the boot.

### inline_rules

Rules written in the configuration. Each element is decoded on its own, and its source is `inline_rules[<index>]`, so
a refusal names the element at fault. The rule syntax is in [syntax.md](syntax.md).

### enable_graph_integration

When true, the pack's `add_triple`, `remove_triple` and `update_triple` actions write to the graph through
graph-ingest, and a firing cap writes its `rule.action.capped` statement. When false, a rule holding a triple action
is refused when the processor is built, naming the rule and the action.

When true, `Start` waits for graph-ingest to answer, asking for 15 s by default, even for a pack that only publishes, unless
each of its actions sets `max_iterations: 0` or belongs to a cron rule: see
[Which packs wait for graph-ingest](operations.md#which-packs-wait-for-graph-ingest).

### max_live_deliveries

The most messages each `jetstream` input holds at once, its redeliveries included. Left out, it is twice the input's
`max_ack_pending`, or 2,000 when the port leaves `max_ack_pending` out or at 0. A value below 1, or `null`, is
refused. Twice, not equal: the processor frees a message's place only once it has finished with it, a moment after
the server has counted the message settled, so a limit equal to `max_ack_pending` could be reached in ordinary
operation.

A message that arrives with every place taken is not worked on: the processor leaves it for the server to deliver
again and stops taking input, as described in [operations.md](operations.md#when-the-processor-stops-taking-input).
Messages also hold their places while graph-ingest is away, for up to 15 s by default, so a value below
`max_ack_pending` can be reached during its restart.

### projection_contracts

The pack's **projection contracts** say which predicates a `reconcile_predicates` action may write, and for which
entities. Absent, they are derived from the rules' reconcile actions. An array states them, and every reconcile
action must be covered; an empty array declares none. A `null` is refused, because absent means "derive" and a null
more likely means a template left the value out.

A pack with contracts needs a predicate reconciler before `Start`: the composition root calls
`service.ConfigureRulePackMutations` after the components exist. `Start` refuses a pack with contracts and no
reconciler, naming the pack.

## Cron rules

A rule with `"type": "cron"` runs its `actions` on a schedule instead of when an entity or message matches. It needs
no input port: a pack of cron rules alone is a valid configuration. The processor starts one in-memory timer at
`Start`, with one entry for each enabled cron rule, and stops it first in `Stop`.

```json
{
  "id": "weekly-planning",
  "type": "cron",
  "schedule": "CRON_TZ=America/New_York 0 9 * * MON",
  "cooldown": "1h",
  "actions": [
    {"type": "publish", "subject": "planning.prompt", "properties": {"rule": "$schedule.id"}}
  ]
}
```

### The schedule

`schedule` is required. It is one of:

- five fields, `minute hour day-of-month month day-of-week`, such as `0 9 * * MON`;
- a descriptor: `@yearly`, `@annually`, `@monthly`, `@weekly`, `@daily`, `@midnight` or `@hourly`;
- `@every <duration>`, a Go duration such as `@every 15m`, which ticks at that interval from when the timer starts, not
  at fixed times of the day.

Any of these may start with a zone: the word `TZ=` or `CRON_TZ=` followed directly by an IANA zone name, then a space
and the schedule. With no zone a schedule runs in the processor's **local time zone**, the host's, so changing the
host's zone moves every schedule that has no prefix. To pin a schedule to one place, give it a zone:
`CRON_TZ=America/New_York 0 9 * * *` fires at 9:00 New York time whatever the host's zone. A schedule that is only a
zone, or that the parser does not accept (six fields, for example), is refused when the rule loads.

### What a cron rule holds

- `actions` is required and needs at least one action. Every tick runs the whole list, in order, as an entity rule's
  actions run, and a guard (`when`) on an action decides whether that action runs.
- `cooldown` and `fire_every_n_events` work as they do for other rules, counted over the rule's ticks. A tick they
  hold back runs nothing but still counts as handled.
- Refused, as a tick has no entity, no message and no match: `conditions`, `on_enter`, `on_exit`, `while_true`,
  `on_recovery`, `rerun_on_recovery`, a `max_iterations` other than 0, `entity.pattern`, and a `logic` of `or`.
- An action's `when` may read declared predicates but not a field starting `$entity.`, `$message.`, `$prev.` or
  `$state.`, which nothing fills on a tick.
- An expression rule may not carry a `schedule` or `actions`.

### Reading the tick in an action

An action's templates may use these, in any string the action reads:

| Token | Value |
| --- | --- |
| `$schedule.id` | The rule's ID |
| `$schedule.spec` | The `schedule` as written, zone prefix included |
| `$schedule.last_fired_at` | When the rule last ran its actions, as RFC 3339 in UTC; empty before the first time |

### One copy of a pack

Run one copy of a pack with an enabled cron rule. Each running copy schedules the rule on its own timer, so its actions
can run in every copy. The rule's record is saved only if it is unchanged since it was read, so of two copies that read
the same record, at most one can save; a refused save does not undo actions that copy already ran. A cooldown and a
count are therefore only as good as the one copy. [How many copies of a pack to run](#how-many-copies-of-a-pack-to-run)
has the rule for every kind of pack.

## How many copies of a pack to run

A **copy** is one running processor with the pack's `pack_id`, each in its own process. Run one copy unless every input
of the pack is of kind `jetstream` and none of its enabled rules is a cron rule.

| The pack has | What a second copy does | Copies |
| --- | --- | --- |
| Only `jetstream` inputs, and no enabled cron rule | Shares the pack's durable consumer, so the copies split the messages | One or more |
| A `nats` input | Has its own subscription, so it can receive the same messages and actions can run twice | One |
| An entity input | Has its own watch of every entity, so it can evaluate the same updates and actions can run twice ([entity-watching.md](entity-watching.md#run-one-copy-of-a-pack)) | One |
| An enabled cron rule | Schedules the rule on its own timer, so actions can run twice ([One copy of a pack](#one-copy-of-a-pack)) | One |

One row that says "One" decides for the whole pack, whatever its other inputs are.

**Nothing in the processor stops a second copy; the deployment must.** The save of a rule's record does not stop it
either. Of two copies that read the same revision of a record, at most one can save, and a refused save does not undo
actions that copy already ran. A copy that reads after the other has saved can run its actions and save too; whether it
does depends on what the record holds, such as a cooldown.

**A pack can stop being safe to replicate.** `ApplyRules`, or a stored rule, can add or enable a cron rule on a running
pack, and nothing refuses it because other copies are running: from then on each copy given the rule schedules it on its
own, and its actions can run in every copy. An entity input or a `nats` input arrives only with a new configuration and
a restart. Before either change, bring the pack down to one copy.

**Copies of a `jetstream` pack do not take turns on a key.** Messages of one key are evaluated one at a time within a
copy, not across copies. Two copies can evaluate messages of one key from the same revision of its record, and both can
run their actions. At most one of them can then save; the message whose save is refused is terminated
([operations.md](operations.md#settling-a-message)), and actions already run for it are not undone. Run one copy if that
would do harm.

## What stops the boot

| Mistake | What the message names |
| --- | --- |
| An unknown, repeated or differently capitalised key | The key; for other capitals, the right spelling too |
| A missing or invalid `pack_id` | `pack_id` and the cause |
| `projection_contracts` set to `null` | `projection_contracts` |
| `max_live_deliveries` below 1, or `null` | `max_live_deliveries` |
| An input port of a kind other than `nats`, `jetstream` or `kv-watch` | The port and its kind |
| A `kv-watch` input not on `ENTITY_STATES`, or with a key filter or history, or a second one | The port |
| `debounce_delay_ms`, `startup_attempts` or `startup_interval_ms` with no entity input, or below 0 | The key |
| An entity input when no rule has an `entity.pattern` | The port |
| An input port naming no subject or several | The port and the number of subjects |
| A `jetstream` input whose name holds `-` or cannot be part of its consumer's name | The port and the consumer name |
| A `jetstream` input with `ack_policy` `none` or `all` | The port and the policy |
| A `jetstream` input with `max_ack_pending` `-1` | The port |
| A message input and no payload registry | The payload registry |
| A rules file that cannot be read or is not an array | The path |
| A rule that does not decode or that `Load` refuses | The rule's ID, source, the position in the rule and the cause |
| An enabled rule with an `entity.pattern`, and no entity input | The rule ID and its source: no entity input feeds it |
| An enabled message rule, and no message input | The rule ID and its source: no input feeds it |
| A `cron` rule with no `schedule`, a schedule the parser refuses, no `actions`, or a field a tick never reads | The rule and the field: see [Cron rules](#cron-rules) |
| An expression rule with a `schedule` or `actions` | The rule and the field |
| A rule holding a `lifecycle_*` action, with no lifecycle manager registered | The rule and the action |
| A rule holding a triple action, with `enable_graph_integration` false | The rule and the action |
| The metrics registry refusing a collector | The collector |

The first refusal ends construction. Disabled rules are checked as strictly as enabled ones, so a rule cannot wait,
switched off, until someone enables it. The refusal of an enabled rule no input feeds comes last, after every rule has
loaded, so a rule that is both broken and enabled is named for what is wrong with it.

`Start` can still fail on what only a running server shows: a `jetstream` input's stream that does not appear, or an
`ack_wait` and `heartbeat_interval` pair the delivery rules refuse.

The component registry checks the same configuration before it creates the instance: `DeclarePorts` refuses an
unknown key, a key in another letter case (naming both spellings), data after the object, a missing or invalid
`pack_id`, a `null` `projection_contracts`, a `max_live_deliveries` below 1 and each input port refusal above. It reads
no rules file.

## Registering the processor

```go
registry := component.NewRegistry()

if err := rule.Register(registry); err != nil {
    return err
}
```

`Register` is `RegisterWith` with no extensions. `RegisterWith(registry, rule.Extensions{...})` adds a product's own
action types and a lifecycle manager:

| Field | Meaning |
| --- | --- |
| `Handlers` | The product's action types, by name, beside the nine built-in ones |
| `LifecycleManager` | Moves entities through lifecycle phases for `lifecycle_transition`, `lifecycle_complete` and `lifecycle_fail` |

- `RegisterWith` copies `Handlers`, so changing the map afterwards changes nothing registered.
- It refuses, with nothing registered and the cause named: a nil handler, an empty type name, a name a built-in type
  already uses, and a lifecycle manager that is a nil pointer.
- A lifecycle manager of the product's own must be safe to call again for one action: the processor repeats a call that
  failed because graph-ingest did not take its request. `lifecycle.Manager` is.
- A registered manager turns the three `lifecycle_*` actions on. With none, `Load` refuses a rule holding one.
- Create the manager before registering: the processor checks its rules against it when it is built, and has no
  setter to hand it one later.

With no manager, `Load` also refuses a rule whose condition or action `when` reads an `$entity.lifecycle.` field:
nothing would fill it, so the condition would never hold.

## Changing rules while the processor runs

A running processor takes a new rule set, expression and cron rules alike, without a restart. Only the rules change.
Ports, the entity watch, `enable_graph_integration`, `pack_id` and the projection contracts are fixed at construction.
[examples.md](examples.md) has worked code.

- **Directly:** `Processor.Rules` returns a copy of the live definitions in order, disabled ones included, and
  `Processor.ApplyRules(defs)` makes the list the live set.
- **Stored:** a `ConfigManager` applies the rules stored in the configuration bucket for one pack, under
  `rules.<pack_id>.<id>`. A stored rule with the ID of a file or inline rule replaces it; a stored rule with a new ID is
  added after the file and inline rules, in ID order. Nothing is written at boot, so deleting a stored rule brings the
  file or inline rule back, or removes a stored-only one. `SaveRule`, `DeleteRule`, `GetRule` and `ListRules` read and
  change that stored set.

### What a change does

- **The whole set or nothing.** A set is checked as construction checks the pack: every rule goes through `Load`
  (disabled ones too), and the list is refused if it has an ID twice. A refusal names the rule and its source, such as
  `apply[2]` for a direct call or `rules.<pack_id>.<id>` for a stored rule. The live set, the cron timer and the
  status stay as they were.
- **What is refused beyond that.** An enabled entity rule when the processor has no entity input; an enabled message
  rule when it has no message input; and a `reconcile_predicates` action the pack's projection contracts, fixed at
  construction, do not cover. Contracts are not derived again, and removing the last rule that used one does not
  remove it. An action built as a Go literal instead of by decoding JSON is refused too.
- **Work in flight keeps its rules.** A message's evaluation, an entity update and a cron tick each take the live set
  once, when the processor accepts them, and finish with it. A change never makes one delivery run actions from two
  sets, and it does not wait for work in progress.
- **From the next delivery on.** A rule added or enabled is evaluated from then on. Entities already stored are not
  replayed for it, so an entity rule first sees an entity when it changes.
- **Records are kept by rule ID.** A change reads, writes and deletes no record in `RULE_STATE`. A rule's cooldown,
  count and cron schedule record are used again under its ID after an edit, a removal or a re-add. An action's firing
  cap is kept under the action's `id` or, without one, a hash of the rule ID, type and body, so an edited action with
  no `id` starts a new count and an unedited one keeps its count.
- **Nothing runs because of the change.** It fires no exit actions for a removed rule, runs no recovery and sends no
  missed-tick report.
- **Cron.** The first enabled cron rule applied to a running processor starts the timer, even if it started with none.
  A rule whose schedule is unchanged keeps its timer entry and next tick; one added or with a new schedule gets a new
  entry; a removed one's next-tick series (`semengine_rule_cron_next_tick_timestamp_seconds`) is removed. While a tick
  of a rule ID is queued or running, another tick of that ID is skipped, including across an edit or a removal and
  re-add of the rule.
- **Before `Start` and after `Stop`.** `ApplyRules` before `Start` sets the rules the processor starts with. Once `Stop`
  has begun it refuses a new set.

### Seeing the result

- `semengine_rule_reloads_total{pack_id,outcome}` counts each attempted activation once, `outcome` `applied` or
  `refused`: every `ApplyRules` call, and every candidate the `ConfigManager` builds, including one it refuses before
  the processor sees it because a stored value does not decode. Saving, deleting and the arrival of a change are not
  activations.
- `semengine_rule_active_rules` and the debug status (`rules_loaded`, `rules_enabled`) follow the live set. They change
  only when a set is accepted.
- A set the `ConfigManager` refuses is logged at Error, naming the cause and the stored rule at fault, and the last
  accepted set stays active. The next stored change tries the whole current set again.
- `SaveRule` refuses, before writing, a rule this check would refuse on its own: one `Load` refuses, an enabled rule
  no input feeds, or a `reconcile_predicates` action the projection contracts do not cover. It checks the rule alone,
  so another stored rule that is already broken does not block the save.
- `SaveRule` returning nil says the rule is stored, not that the processor now runs it. The metric, the log or
  `Rules` tell the outcome. There is no per-change receipt.

### Starting with stored rules

Build one `ConfigManager` for each pack that reloads, with `rule.NewConfigManager(packID, logger)`. Write the pack ID as
a constant equal to the pack's `pack_id`: it is needed before the configuration manager has decided which configuration
runs. `Start(ctx, processors)` takes all of the program's rule processors and binds the one that runs its pack. It
fails, naming the packs, when none or several do.

A config manager never sees another pack's rules. Rules stored for a pack that has no config manager stay in the
bucket, unused, and `Start` succeeds without a warning. So if you rename a pack, its stored rules stop applying until
you copy them to the new name's keys.

`Start` waits for the stored rules to be read completely, builds the starting set and applies it before the processor
starts. It fails if the bucket holds a key `rules.<id>`, with no pack ID, and lists each such key with the key it would
have in this config manager's pack: nothing reads those rules, so starting would drop them silently. Earlier releases
stored rules that way; [MIGRATION.md](../MIGRATION.md#from-an-earlier-semengine-release) has the steps to move them. The
check runs only at start, so a key written by hand without the pack ID stops the next start. A stored rule that does not
decode, whose `id` is not its member name, or that makes the set refused fails `Start` naming the cause, so a bad stored
rule stops a boot as a bad file rule does. The key family it uses and the order of the boot calls are in
[docs/boot.md](../../../docs/boot.md#the-steps); the wait that guarantees a complete first set, and the startup error a
rules write made at the same moment causes, are in [config/README.md](../../../config/README.md#key-families).

### Which products use this

semboids changes its rules with `Rules` and `ApplyRules`. semteams runs a `ConfigManager` for its pack `semteams`, and
its agents save and delete stored rules through it.

## Not available yet

These are not accepted, and a configuration naming one is refused:

- Any runtime configuration: changing a port, the entity watch or the pack's other keys while the processor runs.
