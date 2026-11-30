# Configuration

The rule processor's configuration, key by key. A processor is built from this configuration when the component
manager creates the instance, and the whole configuration is checked then: a mistake stops the boot, naming the
key, the rule or the file, rather than leaving a rule that never runs.

The processor reads no input yet, so it fires no rule; see [operations.md](operations.md) for what a running
processor does today.

## Example

```json
{
  "type": "processor",
  "name": "rule-processor",
  "enabled": true,
  "config": {
    "pack_id": "drone-operations",
    "enable_graph_integration": false,
    "rules_files": ["/etc/rules/alerts.json"],
    "inline_rules": [
      {
        "id": "battery-low",
        "type": "expression",
        "enabled": false,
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
| `ports` | object | the `graph_mutations` output | Output ports for the rules' actions; input ports are refused |
| `rules_files` | array of strings | none | Paths of JSON files, each holding one rule or an array of rules |
| `inline_rules` | array of objects | none | Rules written in the configuration |
| `enable_graph_integration` | bool | `false` | Lets the pack's triple actions write to the graph |
| `projection_contracts` | array | derived from the rules | The pack's projection contracts |

Any other key is refused, naming the key. The entity-watch keys (`entity_watch_buckets`, `debounce_delay_ms`,
`startup_attempts` and `startup_interval_ms`) are among them until the entity input exists. A key repeated in the
configuration, or spelled with other capitals (`PACK_ID`), is refused as well, and so is any data after the closing
brace.

### pack_id

The rule pack's name. A **rule pack** is the set of rules one processor loads. The name is the prefix of every record
the pack stores in `RULE_STATE` and the label on the pack's metrics, so two packs on one deployment need different
names, and replicas of one pack share one.

It must be 1 to 246 bytes of letters, digits, `_`, `=` and `-`. The check is `rulepack.ValidateID`; nothing is
trimmed or folded.

### ports

Output ports, in the common port shape. Absent, the processor has one output, `graph_mutations`, the request port
through which `reconcile_predicates` actions write to the graph. A `ports` object that is present replaces that
default, so list `graph_mutations` again if the pack still needs it.

An input port is refused, naming the port and its kind:

```text
input port "zone_events" (kind nats): the rule processor reads no input yet; remove the port
```

A publish action sends its message to a stream when an output port of kind `jetstream` lists the action's subject
exactly, and waits for the stream to acknowledge it. Any other subject goes out as a core NATS message, which nothing
acknowledges. A wildcard in a port's subject is not expanded. What the server does with a core message sent to a
subject a stream captures is not promised here.

```json
{
  "ports": {
    "outputs": [
      {"name": "alerts", "config": {"kind": "jetstream", "stream_name": "ALERTS", "subjects": ["alerts.battery.low"]}}
    ]
  }
}
```

A failed publish is classified transient.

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

### projection_contracts

The pack's **projection contracts** say which predicates a `reconcile_predicates` action may write, and for which
entities. Absent, they are derived from the rules' reconcile actions. An array states them, and every reconcile
action must be covered; an empty array declares none. A `null` is refused, because absent means "derive" and a null
more likely means a template left the value out.

A pack with contracts needs a predicate reconciler before `Start`: the composition root calls
`service.ConfigureRulePackMutations` after the components exist. `Start` refuses a pack with contracts and no
reconciler, naming the pack.

## What stops the boot

| Mistake | What the message names |
| --- | --- |
| An unknown, repeated or differently capitalised key | The key |
| A missing or invalid `pack_id` | `pack_id` and the cause |
| `projection_contracts` set to `null` | `projection_contracts` |
| An input port | The port and its kind |
| A rules file that cannot be read or is not an array | The path |
| A rule that does not decode or that `Load` refuses | The rule's ID, source, the position in the rule and the cause |
| An enabled rule | The rule ID and its source: "no input feeds it", and to disable the rule |
| A rule holding a `lifecycle_*` action, with no lifecycle manager registered | The rule and the action |
| A rule holding a triple action, with `enable_graph_integration` false | The rule and the action |
| The metrics registry refusing a collector | The collector |

The first refusal ends construction. Disabled rules are checked as strictly as enabled ones, so a rule cannot wait,
switched off, until someone enables it. The enabled-rule refusal comes last, after every rule has loaded, so a rule
that is both broken and enabled is named for what is wrong with it.

The component registry checks the same configuration before it creates the instance: `DeclarePorts` refuses an
unknown key, data after the object, a missing or invalid `pack_id`, a `null` `projection_contracts` and an input
port. It reads no rules file.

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
- A registered manager turns the three `lifecycle_*` actions on. With none, `Load` refuses a rule holding one.
- Create the manager before registering: the processor checks its rules against it when it is built, and has no
  setter to hand it one later.

A rule condition that reads `$entity.lifecycle.*` is not refused when there is no manager; the fields read as absent.
This cannot happen yet, because the entity input that would feed such a rule is not present.

## Not available yet

These are not accepted, and a configuration naming one is refused:

- Input ports: subscribing to a message subject, and watching entities.
- Enabled rules of any type, `cron` rules included.
- Reloading rules while the processor runs, and any runtime configuration.
