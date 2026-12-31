# Actions

An action is what a rule does when its conditions start to match, stop matching, keep matching or still match after
a restart (the `on_enter`, `on_exit`, `while_true` and `on_recovery` lists of [syntax.md](syntax.md)). This guide
covers the nine built-in actions, `publish`, `add_triple`, `remove_triple`, `update_triple`, `update_kv`,
`reconcile_predicates`, `lifecycle_transition`, `lifecycle_complete` and `lifecycle_fail`, and how a product adds an
action type of its own.

The rule processor builds the handler set and the action runner when it starts, and runs a rule's actions when a
message from one of its inputs makes the rule fire. What this guide describes is what one action does once its rule
has fired.

## Templates in an action

A string setting can hold template tokens such as `$entity.id`, `$entity.triple.<predicate>` or `$message.<field>`
(the full list is in [syntax.md](syntax.md), "Template values in a condition"). Each setting is filled in one read
of its text. If any token cannot be filled (the entity holds no such triple, the message has no such field), the
action fails before anything is sent or written: the error is classified invalid and names the setting (`subject`,
`object`, `properties.<key>`) and every token that did not fill. Nothing is logged; the error is the report. In
the settings a built-in fills (a triple's subject and object, a publish subject, top-level string properties), the
literal text of a token never reaches a subject, a property or the graph.

## Graph writes

The three triple actions write statements through graph-ingest, the one writer of domain entities. A statement is
one subject, predicate, object fact on an entity, and each carries a source naming who wrote it. Every statement a
rule writes carries source `rule_engine`, the time it was written and confidence 1.

What every triple action shares:

- `subject` is the entity written to. Without one, or with an empty one, it is the entity the rule fired for. With
  one, it is filled as a template and must come out as a full six-part entity ID.
- `predicate` is used exactly as written. It must be a declared predicate and may not hold a template token; `Load`
  refuses the rule otherwise.
- The subject and predicate are checked before anything is sent: a subject that is not a six-part entity ID, a
  subject that filled to nothing, or an undeclared predicate fails the action, classified invalid, with no request
  sent.
- The entity must already exist. A triple action on an entity graph-ingest does not hold fails with code
  `entity_not_found` and creates nothing.
- `ttl` is refused at load: nothing expires a statement, so a rule cannot ask for one.

Triple writes are switched on for the whole handler set, `HandlerConfig{TripleWrites: true}` given to
`NewHandlers`. With them off (the zero value), `Load` refuses every rule holding a triple action, saying the rule
processor writes no triples.

### add_triple

Appends one statement to the entity:

```json
{"type": "add_triple", "predicate": "alert.battery.status", "object": "low"}
```

Keys: `subject`, `predicate`, `object`. When `object` is exactly one token, such as
`"$entity.triple.sensor.reading.level"` or `"$message.count"`, the statement keeps the value's type (a number stays
a number, a boolean a boolean). Any other `object` is filled as text. An `object` that is an entity ID makes the
statement an edge between two entities.

An add appends: if the entity already holds a different value of the predicate, it now holds both. Adding a
statement the entity already holds changes nothing and succeeds. To keep one value at a time, use `update_triple`.

An add whose request fails in a way that leaves unknown whether it landed is not sent again: the action fails. While
graph-ingest takes no requests, as during its restart, this and every other graph write waits and is sent again
([operations.md](operations.md#when-graph-ingest-goes-away-while-the-rules-run)).

### remove_triple

Clears the statements of a predicate that rules wrote:

```json
{"type": "remove_triple", "predicate": "alert.battery.status"}
```

Keys: `subject`, `predicate`. There is no `object`: a remove clears every rule statement of the predicate whatever
its value, and `Load` refuses an `object` key.

A remove clears only statements with source `rule_engine`. A value of the same predicate written by another writer
(a sensor feed, an operator, a lifecycle step) stays. No other writer can use `rule_engine`: graph-ingest refuses a
stream message that carries it. Three cases:

- The predicate holds rule statements: they are cleared, and any other writer's stay.
- The predicate holds nothing: the remove succeeds and writes nothing.
- The predicate holds only other writers' statements: the remove fails, classified invalid, naming the predicate and
  those writers, and writes nothing. The rule asked to clear a value it cannot clear, so the action does not report
  success.

### update_triple

Makes one value the rule's only statement of a predicate, in one write:

```json
{"type": "update_triple", "predicate": "status.level", "object": "critical"}
```

Keys: `subject`, `predicate`, `object`, filled as for `add_triple`. `properties` and `ttl` are refused at load.

After an update the entity holds exactly one rule statement of the predicate, the new one; earlier rule values are
gone. A value of the same predicate written by another writer stays beside it. A read that asks for one value of a
predicate gets the statement with the latest time, so the update's value is read unless another writer stamped a
later one. If the entity does not hold the
predicate yet, the update adds it.

### When the entity changes under a remove or update

A remove or an update reads the entity, then sends a replace that applies only if the entity is still at the
revision it read. If another writer changed the entity in between, nothing is written; the action reads again and
retries, up to five attempts in all. If the entity changed under every attempt, the action fails with an error for
which `errors.Is(err, errs.ErrRevisionMismatch)` holds. Any other failure returns at once, and a failure that leaves
unknown whether the replace landed is never retried.

## publish

Sends one message to a NATS subject:

```json
{
  "type": "publish",
  "subject": "boids.steering",
  "properties": {"boid_id": "$message.boid_id", "kind": "attract", "ttl_ticks": 90}
}
```

Keys: `subject`, `properties`. The subject is filled as a template, and some subjects are refused
([below](#subjects-a-rule-may-not-publish-to)).

The message is a JSON object with exactly these keys:

| Key | Value |
| --- | --- |
| `entity_id` | the entity the rule fired for; empty for an unkeyed message |
| `subject` | the filled subject |
| `timestamp` | the send time, RFC 3339 with nanoseconds, in UTC |
| `source` | `rule_engine` |
| `properties` | the action's properties, or `null` when it has none |

Each top-level property whose value is a string is filled as text, so `"$message.boid_id"` with a message holding
the number 7 sends `"7"`. Every other value (a number, a boolean, `null`, a nested object or list) is sent as
written, and templates inside a nested value are not filled.

The message goes to a stream, and the publish waits for the stream to acknowledge it, when the subject matches the
subject of an output port of kind `jetstream`, wildcards included; any other subject goes out as a core NATS
message. [configuration.md](configuration.md#outputs) gives the matching rule. A publish whose send fails, a missing
stream included, returns the publisher's error, classified transient and naming the subject; it is never sent as a
core NATS message instead.

### Subjects a rule may not publish to

| Refused subject | Why | Use instead |
| --- | --- | --- |
| starts with `$`, such as `$KV.<bucket>.<key>` | NATS reserves these by convention, and stores a message sent to a storage bucket's own subject in that bucket | [`update_kv`](#update_kv), which writes a bucket no framework component owns |
| in `graph.mutation.>` | These are graph change requests. A publish never hears that one was refused | the triple actions; in Go, `pkg/projection.MutationClient` |
| in `user.response.>` | Reserved for typed user replies | |
| in `rule-deadline.>` | The rules' [pending deadlines](deadlines.md#the-stream-and-the-consumer) are kept there, one message for each subject. A message on a timer's subject would replace the timer, and the deadline would never fire | a subject of your own. To cancel a deadline, make the deadline rule's condition stop matching |
| empty, or with an empty part, such as `alerts..high` or `alerts.` | An empty subject names nowhere to send; a core NATS message to a subject with an empty part can be lost with no error | a template value that is never empty |

A subject written in the rule is refused when the rule loads. A subject a template fills is checked again once it is
filled: the action fails, classified invalid, and nothing is sent. A `$` that starts a template, as in
`$message.topic`, is not refused at load; a misspelt one, as in `$mesage.topic`, is.

## The rule-event notification

When the processor has an output port named `rule_events`, each rule evaluation that attempted an action (a
**firing**), one whose action then panicked included, also sends one notification on that port's subject, through the
same publisher as a publish action, so a `jetstream` port's notification is acknowledged by its stream. The
notification is a JSON object with exactly these keys:

| Key | Value |
| --- | --- |
| `rule_id` | the rule that fired |
| `pack_id` | the rule pack |
| `entity_id` | the message's key, the entity it is about; empty for an unkeyed message |
| `event_type` | `triggered` |
| `timestamp` | when the processor sent it, RFC 3339 with nanoseconds, in UTC |

A firing sends one notification however many actions its list holds, failed ones included. A sent notification
counts in `semengine_rule_events_published_total{event_type="rule_event"}`. One that cannot be sent is counted in
`semengine_rule_message_failures_total{reason="notification"}`; the first since the processor started is also logged
at Error, and later ones are counted only, so a port that cannot take notifications (a missing stream, or a
`rule_events` port naming no subject or several) does not flood the log. A failed notification changes nothing else:
the message is settled by its rules as if it had been sent. Without a `rule_events` port, nothing is sent.

## update_kv

Writes a JSON document into a NATS key-value bucket:

```json
{
  "type": "update_kv",
  "bucket": "BOID_STATE",
  "key": "$entity.id",
  "payload": {"status": "culled", "seen_by": "$message.boid_id"},
  "merge": true
}
```

Keys: `bucket`, `key`, `payload`, `merge`. `bucket` and `key` are required. The bucket, the key and every string
in `payload`, at any depth, are filled as templates; if a token does not fill, the action fails and writes nothing.
The error names the setting, such as `payload.seen_by` or `payload.tags[1]`.

- Without `merge` (or with `false`), the payload replaces the document stored at the key.
- With `merge: true`, the payload's top-level keys are set in the stored document and its other keys stay. The
  update applies only if the document has not changed since it was read. A key with no document yet starts from an
  empty one.
- A missing or `null` payload writes `{}`. With `merge` that changes nothing in a document that exists.
- Numbers in the payload are stored as written, so a number too large for a 64-bit float keeps its digits. A merge
  keeps the stored document's numbers the same way, nested ones included.

The write is refused, classified invalid, and nothing is written when:

- the bucket is one a framework component owns (graph-ingest's entity bucket, for one), whose writes belong to that
  component. `Load` refuses a literal bucket of this kind; a templated bucket is checked once filled, when the rule
  fires, and the writer checks again before it opens the bucket;
- the key is not a literal KV key, for instance one holding a space, `*` or `>`. `Load` refuses a literal key of this
  kind; a templated key is checked once filled;
- with `merge`, the value stored at the key is not one JSON object: `null`, an array, a string, a number or a
  boolean. The stored value stays as it was.

The bucket must already exist: the action never creates one. A write to a bucket that does not exist fails,
classified transient, naming the bucket, since the product that owns the bucket may create it later.

## reconcile_predicates

Makes the rule's statements of one group of predicates match what the rule says now, on one entity:

```json
{
  "type": "reconcile_predicates",
  "projection_contract": "boid-state",
  "projection_group": "boid-status",
  "predicate": "boid.state.status",
  "object": "$message.status"
}
```

Keys: `subject`, `predicate`, `object`, `projection_contract`, `projection_group`. `projection_contract`,
`projection_group` and `predicate` are required, and `predicate` is a literal three-part predicate, never a
template. `subject` and `object` work as for `add_triple` (the subject defaults to the entity the rule fired for, a
whole-token object keeps its type). `ttl` is refused at load.

A projection contract is a named list of predicate groups for the entities matching one entity pattern. A group
has a mode and a list of predicates; a reconcile action may name only a group in `reconcile` mode that holds its
predicate. The pack's projection contracts are the contracts of all the rules in one rule pack, and the rule
processor works them out when it builds its handler set, in one of two ways:

- Derived: one contract per `projection_contract` name, with one `reconcile` group per `projection_group`, from the
  actions themselves. Its entity pattern is the action's literal `subject`, or, when the action has none or uses
  `$entity.id`, the rule's `entity.pattern`. A rule with no `entity.pattern` and an action whose subject is a
  template cannot be derived, and neither can two patterns under one contract name; the pack is refused rather
  than given a contract that matches every entity.
- Declared: the product hands over its contracts, and every reconcile action must be covered by them: the
  contract, the group in `reconcile` mode, the predicate and, for an action with a literal subject or a rule
  pattern, an entity pattern that contains it. Declare contracts when a subject is a template.

When a pack is refused, the error names the first action by rule ID, then list (`on_enter`, `on_exit`,
`while_true`, `on_recovery`, `actions`) and position, so the answer does not depend on the order the rules are
given in. A rule ID given twice is refused.

A handler set a product builds with `NewHandlers` holds no contracts, so `Load` refuses every
`reconcile_predicates` action in it. Only the rule processor's own build gives a set its pack's contracts.

When the rule fires, the action sends one reconcile of its group for the subject:

- With an `object`, the rule's statements of the group become one statement: the predicate, the object, source
  `rule_engine`, the write time and confidence 1. An unfilled token in the object or subject fails the action.
- With no `object`, or an empty one as written, the rule's statements of every predicate in the group are cleared.
- Only statements with source `rule_engine` change. Another writer's value of the same predicate stays.
- The request carries an ID built from the rule ID, the entity, the match iteration and the action's firing-cap
  key, so each send of one firing, a retry included, carries the same ID.

If the entity changed under the reconcile and nothing was committed, the action reads again and sends the same
request, up to five attempts in all, and then returns the last conflict. Any other failure, including one that
leaves unknown whether the reconcile landed, returns at once.

## Lifecycle actions

A lifecycle action moves the entity the rule fired for through its workflow, using the lifecycle manager (the
`pkg/lifecycle` type that owns a workflow's phases and transitions). The three types are:

```json
{"type": "lifecycle_transition", "workflow": "boid", "phase": "culled", "reason": "$message.cause",
 "set": {"culled_by": "$entity.id", "retries": {"op": "increment"}}}
{"type": "lifecycle_complete", "workflow": "boid"}
{"type": "lifecycle_fail", "workflow": "boid", "reason": "no heartbeat"}
```

| Type | Keys | What it does |
| --- | --- | --- |
| `lifecycle_transition` | `workflow`, `phase`, `reason`, `set` | moves the entity to `phase` and applies `set` in the same update; source `rule` |
| `lifecycle_complete` | `workflow` | moves the entity to the first terminal phase its current phase can reach |
| `lifecycle_fail` | `workflow`, `reason` | moves the entity to its workflow's `failed` phase, keeping `reason` |

`workflow` is optional: without it the manager finds the entity's workflow. An action needs an entity, so it fails,
classified invalid, when the execution context names none. `workflow`, `phase`, `reason` and each string in `set`
are filled as templates and trimmed of surrounding space before the manager is called; if a token does not fill,
nothing is called. A `phase` (for a transition) or `reason` (for a fail) that is empty after filling, or a
`workflow` that fills to nothing, fails the action when it runs. A manager's error comes back naming the workflow and
the entity.

`set` changes fields of the workflow's participant, keyed by the field's JSON name. A key is accepted only if the
workflow lets rules write that field: the field is not the entity ID or the phase and is tagged
`operator_writable`. Otherwise the action fails naming the key, and nothing is applied. A value is one of:

- a string, number or boolean, assigned to the field (`null` sets the field's zero value);
- `{"op": "set", "value": v}`, the same as writing `v`;
- `{"op": "increment"}` or `{"op": "decrement"}`, adding or subtracting one on a numeric field; an unsigned field
  stops at zero, and a step past the field's largest or a signed field's smallest value fails.

A string value is filled as text: a lone token such as `$message.count` does not keep its type, so it fails to assign to
a number field. A number goes to a numeric field converted, so `2.7` into an integer field stores `2`; its digits are
kept, so an integer past 2^53 is stored exactly. A number past the field's range, or a negative one into an unsigned
field, is a value the field cannot hold. A field the participant lacks, an unknown `op` or a value the field cannot hold
fails the action, and nothing is applied.

These actions need lifecycle actions switched on for the handler set, `HandlerConfig{LifecycleActions: true}`, and
a lifecycle manager to run through. With the switch off (the zero value), `Load` refuses every lifecycle action,
saying the rule processor has no lifecycle manager. The rule processor sets the switch when a lifecycle manager is
given to `RegisterWith` in `Extensions`.

## A product's action type

A product adds its own action type by giving `NewHandlers` a handler for it:

```go
handlers, err := rule.NewHandlers(map[string]rule.ActionHandler{
    "steer_boid": steerHandler{},
}, rule.HandlerConfig{TripleWrites: true})
```

The name may not reuse a built-in type's. A handler has two methods:

- `Check(a Action) error` runs when a rule loads. It reads the action's `Body`, the action's JSON as written, and
  refuses what the type cannot run. It does no I/O.
- `Run(ctx, a, ec, out) error` runs the action when its rule fires. `ec` is the execution context of that firing
  (the entity, the message, the rule's state); treat it as read-only. `ec.SubstituteVariablesWith` fills the
  handler's templates with the same tokens the built-ins use, but it leaves a token that cannot be filled as written
  and logs a warning, so a handler that must not send that text checks for it before it calls `out`.

`out` is the handler's way to change the world, and it is the easiest one to use:

- `out.Publish(ctx, subject, data)` sends `data` to `subject`, refusing the same
  [subjects](#subjects-a-rule-may-not-publish-to) as `publish` before anything is sent.
- `out.AddTriple(ctx, subject, predicate, object)` appends one statement, exactly as `add_triple` does: source
  `rule_engine`, the write time, confidence 1, subject and predicate checked first. With triple writes off it fails,
  classified invalid, saying the rule processor writes no triples, and sends nothing; the handler decides whether
  that fails its action.

Publish and write through `out`, not through a connection of the product's own: a direct connection skips the
reserved-subject refusal and the rule's stamps. The `out` a `Run` is handed is valid only while that `Run` runs.

The error `Run` returns reaches the rule processor wrapped, naming the rule and the type, and `errors.Is` and
`errors.As` still find what the handler returned. A handler that denies what its rule guards returns a
`*rule.DenyVerdict` with the rule ID and the reason; `errors.Is(err, rule.ErrDenyVerdict)` holds for any verdict.
An error classified transient stays transient.

A product's own test of its handler calls `Run` directly with a stand-in `Outputs`, a small type of its own that
records each call. The built-in handlers refuse a stand-in: they run only with the outputs the rule processor
builds.
