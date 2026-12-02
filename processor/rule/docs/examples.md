# Changing rules while the processor runs

Worked examples for replacing a running processor's rules without a restart. The rules are the only thing that
changes: the input ports, the entity watch, graph integration, the pack ID and the projection contracts stay as they
were at construction. For what each call refuses and how it behaves, see
[configuration.md](configuration.md#changing-rules-while-the-processor-runs) and
[operations.md](operations.md#changing-rules-while-the-processor-runs).

There are two ways to change the set:

- **Directly:** your program holds the `*rule.Processor`, reads its rules with `Rules` and hands a new list to
  `ApplyRules`. Nothing is stored; a restart starts again from the configuration.
- **Stored:** a `rule.ConfigManager` keeps rules in the configuration bucket under `rules.<id>` and applies them to the
  processor as they change. A restart applies the stored rules again.

The snippets assume `p` is that `*rule.Processor`. A program reaches the instance its component manager built with
`service.ComponentsImplementing[*rule.Processor](manager)`, called after `ConfigureFromServices`; it returns each built
processor in start order.

## Directly: switch a rule off

`Rules` returns a copy of the live definitions, disabled ones included, in order. Change the copy and apply it:

```go
defs := p.Rules()
for i := range defs {
    if defs[i].ID == "battery-low" {
        defs[i].Enabled = false
    }
}
if err := p.ApplyRules(defs); err != nil {
    return err // the processor still runs the set it had
}
```

`ApplyRules` takes the whole list. A rule left out of it is removed; a rule in it that the live set does not hold is
added. The call checks every rule the way building the processor does, and either the whole list becomes the live
set or nothing changes. It is safe before `Start` (the processor then starts with the last accepted list) and while
the processor runs; once `Stop` has begun it is refused.

## Directly: add a rule from JSON

Decode a rule with `DecodeDefinition`, the same decode a rules file gets, and append it:

```go
raw := []byte(`{
  "id": "battery-critical",
  "type": "expression",
  "entity": {"pattern": "*.*.robotics.*.drone.*"},
  "conditions": [{"field": "robotics.battery.level", "operator": "lt", "value": 10}],
  "on_enter": [{"type": "publish", "subject": "alerts.battery.critical"}]
}`)

added, err := rule.DecodeDefinition(raw, "battery-critical")
if err != nil {
    return err
}
if err := p.ApplyRules(append(p.Rules(), added)); err != nil {
    return err
}
```

The second argument names where the rule came from, for error messages. The new rule is evaluated for each entity
write or message the processor accepts from then on. Entities already stored are not replayed for it, so it first
sees an entity when that entity next changes.

A cron rule is added the same way. The first enabled cron rule given to a running processor starts its timer, even if
the processor started with none.

## Directly: a refused change

```go
bad := p.Rules()
bad[0].Type = "no-such-type"

if err := p.ApplyRules(bad); err != nil {
    log.Printf("refused: %v", err) // names the rule and its source, such as apply[0]
}
// p.Rules() is unchanged, and so are the cron timer entries and the status.
```

Each call counts one `applied` or `refused` in `semengine_rule_reloads_total`.

## Stored rules: the wiring order

A `ConfigManager` needs three things in order: its key family registered with the configuration manager before that
starts, its own `Start` after the configuration manager's `Start`, and its `Stop` before the processor stops. The full
boot order is in [docs/boot.md](../../../docs/boot.md#the-steps); in outline:

```go
rules, err := rule.NewConfigManager(logger)
if err != nil {
    return err
}

// 1. Register the family before the configuration manager starts.
cfgMgr, err := config.NewConfigManager(cfg, client, logger, config.WithKeyFamily(rules.KeyFamily()))
if err != nil {
    return err
}
if err := cfgMgr.Start(ctx); err != nil {
    return err
}

// ... build the components, so p exists, but do not start them yet ...

// 2. Apply the stored rules before the processor starts.
if err := rules.Start(ctx, []*rule.Processor{p}); err != nil {
    return err
}

// 3. Start the processor (the component manager's StartAll).

// 4. On the way down, stop the rule config manager first, then the processor.
```

`Start` waits for the stored rules to be read completely, builds the starting set (the processor's file and inline
rules with the stored rules laid over them) and applies it. If that set is refused, `Start` fails and names the
cause, and the processor has not started. It takes exactly one processor and refuses any other number, naming the
packs it was given: one pack per deployment can reload from stored rules.

## Stored rules: save, then delete

```go
def, err := rule.DecodeDefinition(raw, "battery-critical")
if err != nil {
    return err
}
// The first argument after ctx is the member name and must equal def.ID.
if err := rules.SaveRule(ctx, "battery-critical", def); err != nil {
    return err
}
```

`SaveRule` checks the rule as the processor checks a new rule set before it writes anything: its own `Load` with its
action handlers, whether an input feeds the rule when it is enabled, and whether the projection contracts cover its
`reconcile_predicates` actions. A rule the processor could never run is refused here, so it never reaches the bucket
to fail the next start. A `nil` return means the rule is stored. The processor switches to
the new set after the configuration watch delivers the change, so read the result from the metric,
the log or `p.Rules()`, not from `SaveRule`.

```go
if err := rules.DeleteRule(ctx, "battery-critical"); err != nil {
    return err
}
```

`DeleteRule` removes the stored rule. A rule that only existed in the bucket disappears from the live set.

## Stored rules: override a file rule, then revert

A stored rule with the ID of a file or inline rule replaces it. Nothing is written to the bucket at boot, so the file
rule is still the baseline underneath:

```go
// "battery-low" comes from the rules file, with a threshold of 20.
def, err := rule.DecodeDefinition([]byte(`{
  "id": "battery-low",
  "type": "expression",
  "entity": {"pattern": "*.*.robotics.*.drone.*"},
  "conditions": [{"field": "robotics.battery.level", "operator": "lt", "value": 30}],
  "on_enter": [{"type": "publish", "subject": "alerts.battery.low"}]
}`), "battery-low")
if err != nil {
    return err
}
if err := rules.SaveRule(ctx, "battery-low", def); err != nil { // the live rule now uses 30
    return err
}

if err := rules.DeleteRule(ctx, "battery-low"); err != nil { // the file's rule, threshold 20, is live again
    return err
}
```

Stored rules whose IDs are not in the file are added after the file and inline rules, in ID order.

## Stored rules: read what is desired

```go
one, err := rules.GetRule(ctx, "battery-low") // *rule.Definition: the rule the set should hold
all, err := rules.ListRules(ctx)              // map[string]rule.Definition, by ID
```

Both read the file and inline rules with the stored changes laid over them, from what the configuration watch has
delivered; they do not read the bucket. That can be ahead of what the processor runs (`p.Rules()`), because the
processor refuses a set it cannot take and keeps its last accepted one. A stored member whose bytes do not decode makes
both return an error naming it.

## When a stored change is refused

If a change leaves a set the processor refuses, for example a stored rule that no longer loads after a handler was
removed, nothing is rejected at `SaveRule`; the config manager logs the cause and the last accepted set keeps running.
The line looks like this, in your logger's format:

```text
level=ERROR msg="Stored rules not applied; the last accepted rule set stays active" pack_id=drone-operations
error="..." remedy="correct or delete the stored rule the error names"
```

Correct or delete the rule the error names. The next change to any stored rule tries the whole current set again, so a
member that is still invalid keeps the set refused until it is fixed or deleted. Every attempt, accepted or refused,
is counted in `semengine_rule_reloads_total`.

## Not yet qualified by the products that use it

Two products are to move to these calls, and neither has qualified the move yet. semboids is to replace its rule-control
binding and pair toggle with `Rules` and `ApplyRules`. semteams is to change how it finds its target processor and
the order of its boot, so the processor has the stored rules before it starts. Until each product qualifies its
change, these examples describe what the engine provides, not what a product does.
