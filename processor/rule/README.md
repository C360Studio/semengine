# Rule Processor

The rule processor loads a **rule pack**, a set of rules written in JSON that share one `pack_id`, checks every rule
when the processor is built, and registers as a component a product can start. A rule says: when an entity or a
message matches these conditions, run these actions (publish a message, add a triple, write a KV document, and so
on).

## What works today

The processor reads no input yet. Its package holds the rest of the rule core: the rule definitions, the loader that
checks them, the nine built-in actions, and the evaluation that decides what a match runs and saves the rule's
record. Nothing yet connects an input to that evaluation, so no rule fires. A processor built today therefore:

- refuses, when it is built, any rule that cannot run, and any rule that is enabled (an enabled rule would sit
  idle, because no input feeds it);
- refuses an input port in its configuration;
- accepts rules that are switched off (`"enabled": false`), checked as strictly as the others;
- starts, opens its state bucket (`RULE_STATE`), builds what the actions would publish and write through, reports
  its health and metrics, and stops.

Not yet available: reading messages from a subject, watching entities, cron rules and reloading rules while the
processor runs. Each arrives with its own input; until then a configuration naming one is refused with a message
saying so.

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

One instance, with one disabled rule written inline. The rule reads a message field, so it needs no entity pattern
and no declared predicate:

```json
{
  "type": "processor",
  "name": "rule-processor",
  "enabled": true,
  "config": {
    "pack_id": "drone-operations",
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

[docs/configuration.md](docs/configuration.md) lists every key, the defaults and each refusal.

## Where it keeps state

`Start` opens one NATS KV bucket, `RULE_STATE`, as its owner. The evaluation stores one record per rule and key
there, under `<pack ID>.<rule ID>.<entity key>`, so two packs on one server never share a record.
[docs/state-tracking.md](docs/state-tracking.md) describes the record; [docs/operations.md](docs/operations.md)
shows how to read it.

## Documentation

| Topic | Location |
| --- | --- |
| Rule syntax | [docs/syntax.md](docs/syntax.md) |
| Conditions | [docs/conditions.md](docs/conditions.md) |
| Actions | [docs/actions.md](docs/actions.md) |
| State tracking | [docs/state-tracking.md](docs/state-tracking.md) |
| Configuration | [docs/configuration.md](docs/configuration.md) |
| Operations | [docs/operations.md](docs/operations.md) |

## Files

| File | Holds |
| --- | --- |
| `register.go` | `Register`, `RegisterWith`, `Extensions` and `DeclarePorts` |
| `config.go` | The configuration and its strict decode |
| `processor.go` | Construction, `Start`, `Stop`, health, status and the projection binding |
| `publisher.go` | Sends a publish action's message, to a stream or as a core NATS message |
| `metrics.go` | The processor's two collectors |
| `definition.go`, `load.go` | One rule's JSON, and the check of it against the action handlers |
| `action.go`, `builtin*.go` | The action handler interface and the nine built-in action types |
| `evaluation.go`, `fire.go`, `state_tracker.go` | The evaluation, the gates before the actions, the stored record |
| `expression/` | The evaluator of conditions and `when` guards |
