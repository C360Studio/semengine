# Operations

How to run the rule processor, see what it is doing and find out why it refused to start. For its configuration, see
[configuration.md](configuration.md).

The processor reads no input yet: no message subject and no entity watch feeds it, so no rule fires. Everything below
is what a running processor does today. Counters that count firings exist but stay at zero until an input does.

## What a start does

The component manager builds the processor from its configuration, then calls `Initialize` and `Start`.

Building reads every rules file once and checks every rule, so a bad rule, an enabled rule or an input port stops the
boot there. See "What stops the boot" in [configuration.md](configuration.md#what-stops-the-boot).

`Start` then:

1. Refuses, before touching NATS, a pack that has projection contracts and no predicate reconciler, naming the pack.
   The composition root fixes this by calling `service.ConfigureRulePackMutations` before it starts the components.
2. Opens the `RULE_STATE` bucket as its owner, creating it when it is missing. A bucket that cannot be opened (for
   example, the NATS connection is gone) fails `Start`, and the processor holds nothing.
3. Builds what the actions send through: the publisher, the KV writer, the triple writer when
   `enable_graph_integration` is true, and the action executor.
4. Sets the pack's `semengine_rule_active_rules` series to the number of enabled rules.

A started processor holds no subscription, no goroutine and no run context of its own, because nothing runs between
`Start` and `Stop`. Ending the context passed to `Start` stops nothing. `Stop` removes the pack's active-rules series
and drops what `Start` built; a second `Stop` does nothing. The processor starts once: a second `Start` is refused.

`RULE_STATE` keeps every record until something deletes it: it has no expiry, and the processor sets none. A bucket
that already exists with an expiry or a size limit is corrected or refused when `Start` opens it, as for every bucket
the framework owns. Nothing else may write the bucket: a rule's `update_kv` action refuses it, so a rule cannot
rewrite a cap or a cooldown. Records of a rule that is removed stay; removing them is not done by the processor.

## Metrics

The processor registers its collectors on the metrics registry the component manager hands it, never on Prometheus'
global registry. With no registry it registers nothing, and the collectors still count.

| Metric | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `semengine_rule_active_rules` | gauge | `pack_id` | Enabled rules of a running pack; set by `Start`, removed by `Stop`. 0 today, as no enabled rule is accepted |
| `semengine_rule_events_published_total` | counter | `event_type` | Messages the processor sent. `event_type` is `action_publish`: a publish action's message. A failed publish counts nothing |
| `semengine_rule_action_capped_total` | counter | `rule_id`, `action_type` | Actions skipped because their firing count reached the cap |
| `semengine_rule_action_failures_total` | counter | `action_type`, `class` | Actions that failed, `when` guards that could not be evaluated, and failed `rule.action.capped` writes (`action_type` is `cap_fact`) |

Two processors on one registry share the collectors: each pack's series is told apart by `pack_id`. The action
counters belong to the action executor, which `Start` builds on the same registry.

The `action_publish` series exists from the start, so a scrape reads 0 rather than no answer.

Not present: counters for evaluations, triggers, message buffering and evaluation latency, and any metric for rules
read from a message subject or an entity watch.

## Status

A component manager started with debug on reports the processor's status. The route is `status/<instance name>`
under the manager's prefix, with `?debug=true`:

```json
{"rules_loaded": 2, "rules_enabled": 0}
```

`rules_loaded` counts every rule the pack holds, disabled ones included; `rules_enabled` counts the enabled ones. Both
are fixed when the processor is built, so the status answers the same before `Start`, after it and after `Stop`.

Health and data flow are the component shell's. The processor reports no stuck state of its own, and its data flow
counts stay at zero, because no input exists.

## Reading a record

The evaluation stores one JSON record per rule and key in `RULE_STATE`, under `<pack ID>.<rule ID>.<entity key>`. With
the `nats` command, for a pack `drone-operations`:

```bash
nats kv ls RULE_STATE
nats kv get RULE_STATE "drone-operations.battery-low.acme.logistics.robotics.fleet.drone.drone-007"
```

[state-tracking.md](state-tracking.md) lists the record's fields. The processor writes no record yet, because no rule
fires, so the bucket is empty today.

## Logs

The processor logs through `slog`, on the default logger:

| Message | Level | When |
| --- | --- | --- |
| `rule action failed` | Error | An action returned an error; the list went on |
| `rule action skipped at its firing cap` | Warn | An action's count reached its cap |
| `rule could not write that an action is capped` | Error | The `rule.action.capped` statement could not be written |

Each line names the rule, and the key where there is one.

## When something is wrong

| Symptom | Cause and fix |
| --- | --- |
| The boot stops with `no input feeds it` | A rule is enabled. Set `"enabled": false` until the processor reads input |
| The boot stops with `the rule processor reads no input yet` | The configuration has an input port. Remove it |
| The boot stops naming a key | The key is not a processor setting, is repeated, or has the wrong capitals |
| The boot stops naming a rule, a source and a position | `Load` refused the rule. The message gives the cause; the rule's source is the file and element, or `inline_rules[<index>]` |
| `Start` fails naming a pack with projection contracts | No predicate reconciler was given. Call `service.ConfigureRulePackMutations` before starting the components |
| `Start` fails acquiring `RULE_STATE` | The bucket could not be created or opened, for example because NATS is unreachable. The error names the cause |
| A rule using a `lifecycle_*` action is refused | Register the processor with `rule.RegisterWith` and a lifecycle manager |
| A triple action is refused | Set `enable_graph_integration` to `true` |

## Not available yet

- Message input, the entity watch and cron rules, and with them any metric, health state or log line about them.
- Reloading rules and changing configuration while the processor runs: a change takes effect at the next boot.
