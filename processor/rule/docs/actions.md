# Actions

An action is what a rule does when its conditions start to match, stop matching, keep matching or still match after
a restart (the `on_enter`, `on_exit`, `while_true` and `on_recovery` lists of [syntax.md](syntax.md)). This guide
covers the four built-in actions that run today, `publish`, `add_triple`, `remove_triple` and `update_triple`, and
how a product adds an action type of its own. The other five built-in types (`reconcile_predicates`, `update_kv`
and the three `lifecycle_*` types) load but do not run yet: running one fails with an error naming its type.

The code that decides when a rule fires, the rule processor, is not in this package yet. What this guide describes
is what one action does once its rule has fired.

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

An add is sent once. If the request fails in a way that leaves unknown whether it landed, the action fails and is
not sent again.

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

Keys: `subject`, `properties`. The subject is filled as a template and must not be empty. A subject in
`user.response.>`, the family reserved for typed user replies, is refused at load when written and at send when a
template fills it there.

The message is a JSON object with exactly these keys:

| Key | Value |
| --- | --- |
| `entity_id` | the entity the rule fired for |
| `subject` | the filled subject |
| `timestamp` | the send time, RFC 3339 with nanoseconds, in UTC |
| `source` | `rule_engine` |
| `properties` | the action's properties, or `null` when it has none |

Each top-level property whose value is a string is filled as text, so `"$message.boid_id"` with a message holding
the number 7 sends `"7"`. Every other value (a number, a boolean, `null`, a nested object or list) is sent as
written, and templates inside a nested value are not filled.

A publish whose send fails returns the publisher's error, naming the subject.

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

- `out.Publish(ctx, subject, data)` sends `data` to `subject`, refusing a subject in `user.response.>` before
  anything is sent.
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
