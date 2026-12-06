# Rule Processor

The rule processor loads a **rule pack**, a set of rules written in JSON that share one `pack_id`, checks every rule
when the processor is built, and registers as a component a product can start. A rule says: when an entity or a
message matches these conditions, run these actions (publish a message, add a triple, write a KV document, and so
on).

## What works today

The processor reads messages and follows the stored graph, and fires the rules that match them. A processor:

- refuses, when it is built, any rule that cannot run, and an enabled rule no input feeds;
- reads messages from its `nats` (core NATS) and `jetstream` input ports, decodes each through the product's payload
  registry, and evaluates every enabled rule without an entity pattern for it, in load order;
- follows `ENTITY_STATES` through a `kv-watch` input, when it has one, and evaluates every enabled rule whose
  `entity.pattern` matches each entity written or deleted, over the entity's current value (see
  [docs/entity-watching.md](docs/entity-watching.md));
- keeps a record per rule and entity for a message whose generic JSON payload carries an `entity_id`, or whose typed
  payload implements `message.RuleKeyed`, so cooldowns and firing caps apply; any other message is evaluated without
  a record;
- settles each `jetstream` message once, by what its rules did: acknowledged, retried after a delay when every
  failure was transient and no action was attempted, or terminated;
- runs each enabled `cron` rule's actions on its schedule, from a timer inside the processor (see
  [docs/configuration.md](docs/configuration.md#cron-rules)), and at start reports the scheduled ticks it missed while
  stopped, without running them;
- runs an entity rule's `on_deadline` once its condition has held for an entity for the rule's `deadline`, through a
  NATS scheduled message on the `RULE_DEADLINES` stream that it checks against the rule's record when it comes due
  (see [docs/deadlines.md](docs/deadlines.md));
- sends a notification for each firing when it has a `rule_events` output port;
- opens its state bucket (`RULE_STATE`), reports its health, metrics and status, and on `Stop` lets each accepted
  message and entity update finish before it returns.

Rules can change while the processor runs. `Processor.Rules` returns a copy of the live set and
`Processor.ApplyRules` replaces it, whole or not at all; a `ConfigManager` applies rules stored in the configuration
bucket under `rules.<id>`. Work already accepted finishes with the rules it started with. See
[docs/examples.md](docs/examples.md) and [docs/configuration.md](docs/configuration.md#changing-rules-while-the-processor-runs).
The products that use this have not yet moved to it.

## Register it

A product registers the processor on its component registry, then names an instance in its configuration.

```go
registry := component.NewRegistry()

// Built-in action types, no lifecycle manager:
if err := rule.Register(registry); err != nil {
    return err
}
```

A product that adds its own action types, or that uses the `lifecycle_*` actions, registers with extensions. The
lifecycle manager must exist before registration, because the processor checks its rules against it when it is built.

```go
err := rule.RegisterWith(registry, rule.Extensions{
    Handlers:         map[string]rule.ActionHandler{"notify_crew": notifyCrew},
    LifecycleManager: manager,
})
```

`RegisterWith` copies the handler map, so changing the map later changes nothing already registered. It refuses a
nil handler, an empty name, a name a built-in action type already uses, and a lifecycle manager that is a nil
pointer, naming the cause.

## Configure it

One instance reading one stream, with one rule written inline. The rule reads a message field, so it needs no entity
pattern and no declared predicate:

```json
{
  "type": "processor",
  "name": "rule-processor",
  "enabled": true,
  "config": {
    "pack_id": "drone-operations",
    "ports": {
      "inputs": [
        {"name": "telemetry", "config": {"kind": "jetstream", "stream_name": "TELEMETRY", "subjects": ["drone.telemetry"]}}
      ]
    },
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

[docs/configuration.md](docs/configuration.md) lists every key, the defaults and each refusal.

## Where it keeps state

`Start` opens one NATS KV bucket, `RULE_STATE`, as its owner. The evaluation stores one record per rule and entity,
watched or named by a keyed message, there, under `<pack ID>.<rule ID>.<entity key>`, so two packs on one server never
share a record. A cron rule has one record, `<pack ID>.<rule ID>.schedule`; its timer is in memory and is rebuilt at
each start.
[docs/state-tracking.md](docs/state-tracking.md) describes the record; [docs/operations.md](docs/operations.md)
shows how to read it.

## Documentation

| Topic | Location |
| --- | --- |
| Rule syntax | [docs/syntax.md](docs/syntax.md) |
| Conditions | [docs/conditions.md](docs/conditions.md) |
| Actions | [docs/actions.md](docs/actions.md) |
| State tracking | [docs/state-tracking.md](docs/state-tracking.md) |
| Entity watching | [docs/entity-watching.md](docs/entity-watching.md) |
| Deadlines | [docs/deadlines.md](docs/deadlines.md) |
| Configuration | [docs/configuration.md](docs/configuration.md) |
| Operations | [docs/operations.md](docs/operations.md) |
| Moving from SemStreams' rule processor | [MIGRATION.md](MIGRATION.md) |

## Files

| File | Holds |
| --- | --- |
| `register.go` | `Register`, `RegisterWith`, `Extensions` and `DeclarePorts` |
| `config.go` | The configuration and its strict decode |
| `processor.go` | Construction, `Start`, `Stop`, health, status and the projection binding |
| `input.go` | Binds each input: the core subscription, the pack's durable consumer, and their callbacks |
| `delivery.go` | The keyed lanes messages and entity updates are evaluated on, stopping input, and `Stop`'s drain |
| `entity_input.go` | The entity input: the `ENTITY_STATES` follower, reading, retrying, deletes, damage and folding |
| `message_path.go` | Reading a message, its key, evaluating every message rule and announcing firings |
| `settle.go` | How a message is settled from its rules' outcomes, and the failure reasons |
| `publisher.go` | Sends a publish action's message, to a stream or as a core NATS message, and the rule-event notification |
| `metrics.go` | The processor's collectors |
| `definition.go`, `load.go` | One rule's JSON, and the check of it against the action handlers |
| `action.go`, `builtin*.go` | The action handler interface and the nine built-in action types |
| `evaluation.go`, `fire.go`, `state_tracker.go` | The evaluation, the gates before the actions, the stored record |
| `expression/` | The evaluator of conditions and `when` guards |
