# Consumer migration: `processor/rule`

For developers of projects that ran SemStreams' rule processor and move to SemEngine's. It lists each change you make
at your cutover and what replaces the old shape. The port breaks old shapes where that gives a better result. File and
line references are to this repository. Nothing here was run against your code: it comes from reading the rule
processor and its docs.

## Changes that start without an error

Read these first. Your configuration loads and the processor starts, but it does something other than what you had.
Each one has a warning, a metric or both, named in its entry, so you can see it happen; nothing stops the boot.

### Which organisations' entities a rule sees

The configuration key `entity_watch_buckets` limited the entity watch to a key pattern. It is gone: the processor
refuses it, naming the key (the strict decode at `processor/rule/config.go:106`). Deleting it is not the whole
change. The entity input now watches every key of `ENTITY_STATES`, and there is no filter for the processor as a
whole. Each rule's `entity.pattern` is the only thing that decides which entities that rule sees.

An entity ID has six parts, and the first is the organisation. A pattern that starts with `*` matches every
organisation's entities in the bucket:

```text
*.*.robotics.*.drone.*        # drones of every organisation
acme.*.robotics.*.drone.*     # only acme's drones
```

If your old watch filter limited the input to one organisation, write the organisation it allowed as the first part
of every entity rule's pattern: a filter that let only `acme` through becomes `acme.*.robotics.*.drone.*`, never
`*.*.robotics.*.drone.*`. A pattern selects; it cannot leave one organisation out and keep the rest. Removing the
filter and narrowing a pattern are two edits; make both. A rule's pattern does not change what
is watched, only what that rule evaluates; a write no enabled entity rule matches is passed over
(`processor/rule/docs/entity-watching.md`).

### The firing cap

Each action may be attempted at most 3 times for one rule and one entity, unless it says otherwise
(`defaultActionMaxIterations`, `processor/rule/action_id.go:15`). The count never resets: not when the entity leaves
the rule's condition, not when it enters again, not on restart. The count is kept under the action's cap key, and only
a new cap key, or deleting the rule's records for that entity, starts it again. An action with an `id` uses that `id`
as its cap key, so editing its body keeps its count; an action without one is keyed by a hash of the rule ID, the type
and the whole body, so any edit to it starts a fresh count (`capKey`, `processor/rule/action_id.go:27`).

An action that must keep firing, such as a steering publish that runs on every match, sets `"max_iterations": 0`
**on the action**. For an entity that keeps matching, the first match runs `on_enter` and each later one runs
`while_true`, so an action meant for every match goes in both lists, each without a cap:

```json
"on_enter":   [{"type": "publish", "subject": "boids.steer", "max_iterations": 0}],
"while_true": [{"type": "publish", "subject": "boids.steer", "max_iterations": 0}]
```

The rule has a `max_iterations` field too, and it is not a limit: an action's `when` reads it as
`$state.max_iterations`, and setting it to 0 on the rule leaves every action at the default cap of 3
(`processor/rule/docs/syntax.md`, the rule fields table).

A skipped action is reported: `semengine_rule_action_capped_total` rises at every skip, a warning is logged at every
skip naming the rule, the cap key, the entity, the count and the cap, and the first skip adds the statement
`rule.action.capped` to the entity (`processor/rule/docs/state-tracking.md`, "The firing cap").

### Messages a rule can read, and messages it keeps state for

These are two separate requirements.

- **Readable.** A rule reads a message payload only when the payload type implements `message.RuleReadable`
  (`message/rule_readable.go:56`), which declares the fields a rule may read. Generic JSON (`core.json.v1`) declares
  its whole data map. For a payload that declares none, no message rule's conditions hold, every rule counts it in
  `semengine_rule_unreadable_payloads_total`, and each rule warns once for that payload type.
- **Keyed.** A message is keyed by the entity it is about when it is a `core.json.v1` payload whose `entity_id` is a
  string holding an entity ID, or a typed payload implementing `message.RuleKeyed`, whose `RuleEntityID()` returns
  that entity ID (`messageKey`, `processor/rule/message_path.go:73`). Any other typed payload is unkeyed, even when its
  rule-readable fields include an `entity_id` or it has an `EntityID()` method, as a `graph.Graphable` does: at
  SemStreams every typed payload was keyed by its message ID, so a pack you migrate keeps behaving that way until a
  payload opts in.

What keying changes, in plain words: a keyed message is evaluated against the record the rule keeps for that entity.
An unkeyed message is evaluated against a fresh record that is thrown away afterwards. So for an unkeyed message:

- a cooldown never holds, and no firing cap binds, the default cap of 3 included;
- `fire_every_n_events` above 1 never fires, because each count starts again;
- a match runs `on_enter` every time and `on_exit` never, because no earlier match is remembered;
- `$state` reads a fresh record;
- a `lifecycle_transition`, `lifecycle_complete` or `lifecycle_fail` action is refused when it runs: there is no
  entity to move.

Each rule logs once, at Warn, that it evaluated an unkeyed message, and `semengine_rule_messages_total` counts every
message under its `keyed` label.

A message whose rules need cooldowns, caps, `$state` or lifecycle actions is published either as `core.json.v1` with
a string `entity_id`, or as a typed payload implementing both `message.RuleReadable` and `message.RuleKeyed`. The two
share one record per entity, so a message type can move from generic JSON to a typed payload without losing its
record, provided `RuleEntityID()` returns the `entity_id` it used to carry. An empty or malformed `RuleEntityID()`
fails each rule before any action, and a `jetstream` message is terminated with `reason="invalid"`.

### Metric names

Every rule metric is named `semengine_rule_*` (namespace `semengine`, `processor/rule/metrics.go:74`), where SemStreams
used the prefix `semstreams_`. Nothing renames the old series: dashboards and alerts on the old names go empty. The
full list is in `processor/rule/docs/operations.md`.

## Changes the processor refuses

These stop the build, the boot or the rule load with a message naming what to change.

| In SemStreams | In SemEngine |
| --- | --- |
| The `publish_agent` action type, deny and approve verdicts and `VerdictAuditor` built in; `ActionTypePublishAgent`, `NewActionExecutorFull` | Not built in. A product adds its own action types as `rule.ActionHandler`s (`processor/rule/action.go:196`), given to `rule.RegisterWith(registry, rule.Extensions{Handlers: ...})` (`processor/rule/register.go:45`); `rule.NewHandlers` (`action.go:236`) builds the same set for a product's own use. A handler denies by returning a `*rule.DenyVerdict` (`processor/rule/deny.go:17`), which the caller finds with `errors.As`. A rule naming a type the set does not hold is refused at load (`processor/rule/load.go:439`). See `processor/rule/docs/actions.md`, "A product's action type" |
| `svcDeps.LifecycleManager` / `component.Dependencies.LifecycleManager`, `SetLifecycleManager` | `Extensions.LifecycleManager` (`processor/rule/register.go:20`), given to `RegisterWith`. The manager must exist before you register the processor: its rules are checked against it when the processor is built, and a rule with a lifecycle action is refused when there is none |
| `rule.HotReloadTarget`; runtime-config methods on the processor | `Processor.Rules` and `Processor.ApplyRules` (`processor/rule/apply.go:76,111`) read and replace the live rule set, whole or not at all. To apply rules stored in the configuration bucket, build one `ConfigManager` per pack with `rule.NewConfigManager("<pack_id>", logger)`; its `Start(ctx, processors)` (`processor/rule/config_manager.go:129`) binds the processor that runs the pack, and `SaveRule` (`config_manager.go:317`) stores one rule there, refusing before it writes a rule the processor could not run: one `Load` refuses, an enabled rule no input feeds, or a `reconcile_predicates` action the projection contracts do not cover. See `processor/rule/docs/examples.md` |
| `component.Registry.GetFactory` / `RegisterFactory` to reach the processor | `service.ComponentsImplementing[*rule.Processor](manager)` (`service/rule_pack_bind.go:33`) returns the processors the component manager built, after `ConfigureFromServices` |
| `entity_watch_buckets` | Refused, naming the key; delete it, then check your patterns (above) |
| A rule file with an unknown key, or with a condition that can never be filled, loads | Refused at load, naming the key, or the condition at `conditions[<i>]` (`processor/rule/definition.go:120`; `processor/rule/docs/syntax.md`). A condition can never be filled when a rule with no pattern reads `$entity.`, or a rule with a pattern reads `$message.` |

## From an earlier SemEngine release

### v0.1.0-alpha.24: a rule may not publish on a deadline's subject

This affects you if a rule's `publish` action, or an action handler of your own that calls `Outputs.Publish`, sends to a
subject in `rule-deadline.>`. The rules' pending deadlines are kept on these subjects. Until now such a message could
replace a pending deadline, which then never fired, with nothing logged.

- A rule with such a subject written in it fails to load. That includes a disabled rule and a rule stored in the
  configuration bucket: the processor does not start until the rule is corrected or deleted, so do that before you
  upgrade.
- When a template fills the subject, the rule loads and the action fails, with nothing sent. A handler's
  `Outputs.Publish` returns the same error, classified invalid.

This search finds the written ones in rule files:

```sh
grep -rnE '"subject": *"rule-deadline\.' <rule files>
```

It misses JSON laid out another way, stored rules, and every subject a template fills or a handler builds. For those,
load your rules with the new version in a test environment. Once they run, watch
`semengine_rule_action_failures_total{class="invalid"}` by `action_type`: a refused `publish` action is counted under
`publish`, and a refusal your own handler returns under that handler's action type. The error log line
`rule action failed` names the subject.

Publish on a subject of your own instead. To cancel a deadline, make the deadline rule's condition stop matching.

### v0.1.0-alpha.23: a rule may not publish into a storage bucket

This affects you if a rule's `publish` action, or an action handler of your own that calls `Outputs.Publish`, sends to
one of these subjects:

- one that starts with `$`, such as `$KV.<bucket>.<key>`, a bucket of your own included;
- one in `graph.mutation.>`;
- one that is empty or has an empty part, such as `alerts..high`.

A rule with such a subject written in it no longer loads. That includes a rule stored in the configuration bucket: the
processor does not start until the rule is corrected or deleted, so do that before you upgrade. When a template fills
the subject, the rule loads and the action fails, with nothing sent.

This search finds the most likely written ones:

```sh
grep -rnE '"subject": *"(\$(KV|O|JS|SYS)\.|graph\.mutation\.)' <rule files>
```

A clean search does not prove that the upgrade is safe. It misses any other subject that starts with `$` (such as
`$custom.x`), subjects with an empty part (`a..b`), JSON laid out another way, stored rules, and every subject a
template fills or a handler builds. Load your rule files and your stored rules with the new version in a test
environment. Once they run, watch `semengine_rule_action_failures_total{class="invalid"}` by `action_type`: a refused
`publish` action is counted under `publish`, and a refusal your own handler returns under that handler's action type.
The error log line `rule action failed` names the subject.

To write a bucket of your own, use `update_kv`; it stores the action's `payload`, without the envelope `publish` adds.
To change the graph, use the triple actions, or `pkg/projection.MutationClient` in Go.

### v0.1.0-alpha.22: three metrics gain the `pack_id` label

This affects you if a dashboard, an alert or a script reads one of these. Names and what is counted stay the same.

| Metric | Labels before | Labels now |
| --- | --- | --- |
| `semengine_rule_action_capped_total` | `rule_id`, `action_type` | `pack_id`, `rule_id`, `action_type` |
| `semengine_rule_action_failures_total` | `action_type`, `class` | `pack_id`, `action_type`, `class` |
| `semengine_rule_events_published_total` | `event_type` | `pack_id`, `event_type` |

The old label sets are gone at once; there is no release that has both. A query or a join on the exact label set can
break. A filter on the old labels still matches, but returns one series for each pack where it used to return their
total, so an alert that compares each series with a limit can stop firing. To get the old series back, add up the packs
and keep every other label, such as `job` and `instance`:

```text
sum without (pack_id) (semengine_rule_action_capped_total)
sum without (pack_id) (semengine_rule_action_failures_total)
sum without (pack_id) (semengine_rule_events_published_total)
```

A program with one pack reads the same counts, with one more label.

### v0.1.0-alpha.21: stored rules are keyed by pack

This affects you only if your program builds a `rule.ConfigManager`. A stored rule's key was `rules.<id>`; it is now
`rules.<pack_id>.<id>`, so two packs of one program can both reload from stored rules.

**In your code:** `rule.NewConfigManager(logger)` becomes `rule.NewConfigManager("<pack_id>", logger)`, one for each pack
that reloads. Write the pack ID as a constant, equal to the `pack_id` in the pack's configuration. `Start` now takes all
of your rule processors and binds the one that runs the pack.

semteams: `cmd/semteams/rule_restart_integration_test.go:104` writes `rules.refused_stored_rule`. Write
`rules.semteams.refused_stored_rule` instead. Unchanged, the test still passes, but for the wrong reason: the boot fails
on the old key, not on the refused rule.

**In each deployment that has stored rules:** `Start` fails while any `rules.<id>` key is left, and lists them. The failed
`Start` changes no stored rule. The error spells each new key with the pack of the config manager that failed; if another
pack owns the rule, use that pack's ID.

1. Stop every copy of the old program. One left running can write an old key again, which stops a later start. It also
   goes back to the file's version of each rule, or to no rule, as you delete that rule's old key.
2. Move each rule with the `nats` command, connected as a user that may read and write the bucket. The bucket is
   `semengine_config_<org>_<stem>`, where `<org>` is the `platform.org` and `<stem>` the `platform.id` your configuration
   file declares, before the engine adds any suffix. List the keys to move:

   ```bash
   BUCKET=semengine_config_acme_prod
   nats kv ls "$BUCKET" | grep -E '^rules\.[^.]+$'
   ```

   Then, for each one, set `FROM` and `TO` and run the move, in the same shell and in a directory where the backups can
   stay. This is rule `battery-low` of pack `semteams`:

   ```bash
   FROM=rules.battery-low
   TO=rules.semteams.battery-low
   DIR=$(mktemp -d ./rule-XXXXXXXX) && echo "$FROM" > "$DIR/key" &&
     nats kv get "$BUCKET" "$FROM" --raw > "$DIR/value" &&
     nats kv create "$BUCKET" "$TO" < "$DIR/value" &&
     nats kv del "$BUCKET" "$FROM" --force && echo "moved $FROM to $TO, backup in $DIR"
   ```

   Each command runs only if the one before it succeeded, so the old key is deleted only once the new one is stored. If
   you do not see `moved`, stop and fix the error before the next rule. `key exists` means `TO` already holds a rule,
   perhaps from an earlier run that could not delete `FROM`. Compare the two. To keep the one in `TO`, delete `FROM`; to
   keep the one in `FROM`, delete `TO` and run the move again.

   Check the pack ID in each `TO`. A rule moved to a pack that has no config manager, such as a mistyped `semteam`, is
   not applied: `Start` passes and nothing is logged. List the pack IDs you moved rules to, and compare them with the
   `pack_id` values in your configuration:

   ```bash
   nats kv ls "$BUCKET" | grep -E '^rules\.' | cut -d. -f2 | sort | uniq -c
   ```

   Each run makes its own backup directory: the file `key` names the key that was moved, and `value` holds its value. If
   the run failed at `nats kv get`, `value` is not a backup.

3. Start the new release. `ListRules` on the pack's config manager then returns each moved rule as it was stored.

**To go back to an earlier release,** stop every copy of the new one. Then move back the current rules of the one pack the
old program reloads, and leave other packs' keys alone. With `BUCKET` set as above, list that pack's keys, here for pack
`semteams`:

```bash
nats kv ls "$BUCKET" | grep -E '^rules\.semteams\.[^.]+$'
```

Run the same move for each, with the keys swapped: `FROM=rules.semteams.battery-low` and `TO=rules.battery-low`. Again,
stop if you do not see `moved`. Then start the earlier release. It ignores the new keys without a message, so if you skip
this it runs the rules in your files only.
