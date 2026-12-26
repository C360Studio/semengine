# rule-definitions Specification

## Purpose

`processor/rule` turns a rule as written (a rules file, an inline rule, or a stored rule) into a rule ready to run, or
refuses it with the rule, its source, the position and the cause. `DecodeDefinition` is the one strict decode;
`Load` is the one load step, checking conditions, action guards and every action through the handler set
`NewHandlers` builds. An action's JSON body is the action, and its firing-cap key is its `id` or a hash of that body.

## Requirements

### Requirement: A rule definition has one strict decode

`DecodeDefinition(data, source)` SHALL decode one rule object, and every source of rules SHALL call it. It SHALL
refuse a key that `Definition` or a condition does not declare, naming the key, the rule and the source. An absent
`enabled` SHALL mean enabled, an absent condition `required` SHALL mean not required, and an absent `logic` SHALL mean
`and`.

#### Scenario: An undeclared key is refused

- **WHEN** a rule carries `related_patterns`, `entity.watch_buckets` or a misspelt key such as `on_entr`, or a
  condition carries `requried`
- **THEN** the decode fails, classified invalid, naming the key, the rule ID and the source

#### Scenario: Absent keys

- **WHEN** a rule omits `enabled` and `logic`, and a condition omits `required`
- **THEN** the rule is enabled, its conditions combine by `and`, and a missing field is not an evaluation error

### Requirement: A round trip keeps a definition's values

A definition marshalled and decoded again SHALL have every field equal to the one decoded from the original bytes,
except each action's `Body`, which SHALL be equal in canonical form (numbers as written, keys sorted, no spacing, no
HTML escaping), not byte for byte.

#### Scenario: Stored form decodes equal

- **WHEN** a rule's file bytes are decoded, and the resulting definition is marshalled and decoded again
- **THEN** every field is equal and each action's `Body` is equal in canonical form, so its firing-cap key is
  unchanged, though the marshalled bytes are compacted and HTML-escaped

### Requirement: The action handler set is built once

`NewHandlers(product, cfg)` SHALL be the one exported way to build the handler set `Load` and the executor take: the
nine built-ins, the product's map, and `cfg`, whose zero value writes no triples and has lifecycle actions off. Its
set SHALL hold no projection contracts; only the rule processor's unexported build adds them. It SHALL refuse,
classified invalid and naming the type, a built-in's name, an empty name or a nil handler. `Load` SHALL refuse a set
neither built.

#### Scenario: A product name reuses a built-in one

- **WHEN** `NewHandlers` is given a product handler named `publish`
- **THEN** it fails, classified invalid, naming `publish`

#### Scenario: No product handlers

- **WHEN** `NewHandlers` is given no product handlers
- **THEN** the set holds the nine built-in types and no other

#### Scenario: The processor's contracts are its own copy

- **WHEN** a caller changes a predicate of a contract after the rule processor's set was built from it
- **THEN** a reconcile action naming the original predicate still loads, and one naming the changed predicate is
  refused
- **AND** the test that verifies this is `TestReconcileCheck`

### Requirement: An action is its body

An action's `Body` SHALL hold the action's JSON object byte for byte as decoded, and SHALL be the action: `Type`,
`When`, `ID` and `MaxIterations` SHALL be read-only copies the decode fills from it, and the core SHALL read only those
four keys. Marshalling an action SHALL write its `Body`. A rule stored and read back keeps its values, not its bytes.

#### Scenario: A product's settings pass through untouched

- **WHEN** semteams' rule-family fixtures (commit `a331910e`) are decoded
- **THEN** each `on_enter[0]` body equals its bytes in the file, and its `tool_choice` and `response_format` decode
  equal to the fixtures' expected values

### Requirement: Load refuses an action not built by decoding

`Load` SHALL refuse an action with no `Body`, or whose four core fields differ from what its `Body` decodes to,
saying to build the action by decoding its JSON. `Load` SHALL leave the definition it is given unchanged.

#### Scenario: An action not built by decoding is refused

- **WHEN** a rule given to `Load` holds an action written as a Go literal with `Type` set and no `Body`, or an action
  whose `Type` was changed after decode
- **THEN** `Load` fails naming the position, the rule and the source, and saying to build the action by decoding

#### Scenario: Loading one definition twice

- **WHEN** `Load` is called twice on the same decoded definition
- **THEN** both calls succeed, and the definition is deep-equal before and after

### Requirement: Built-in actions refuse settings they do not read

Each built-in type SHALL refuse at load a body key neither the core nor it reads, naming key, position, rule and
source: `add_triple` and `update_triple` read `subject`, `predicate`, `object`; `remove_triple` `subject`,
`predicate`; `publish` `subject`, `properties`. `publish` SHALL refuse a declared subject every publish refuses; triple
types an undeclared predicate, and any action with triple writes off, saying the rule processor writes no triples;
`max_iterations` SHALL be 0 or more.

#### Scenario: A misspelt setting

- **WHEN** an `add_triple` action carries `predicat`
- **THEN** `Load` fails naming `predicat`, the position, the rule and the source

#### Scenario: A setting nothing acts on

- **WHEN** an `add_triple` action carries `ttl`, an `update_triple` action `properties`, or a `remove_triple` action
  `object`
- **THEN** `Load` fails naming that key, the position, the rule and the source

#### Scenario: Reserved subject and dynamic predicate

- **WHEN** a `publish` action declares `user.response.x`, `$KV.ENTITY_STATES.$entity.id`, `graph.mutation.x`, `a..b` or
  no subject, or an `add_triple` predicate holds `$`
- **THEN** `Load` fails naming the cause

#### Scenario: A subject a template starts

- **WHEN** a `publish` action declares `$message.topic`
- **THEN** `Load` accepts it, and the filled subject is checked when the action runs

#### Scenario: Triple writes off

- **WHEN** a rule with an `add_triple` action is loaded with a set built with triple writes off
- **THEN** `Load` fails naming the position, the rule and the source, and saying the rule processor writes no triples

### Requirement: The firing-cap key is the action's id or its canonical body

An action's firing-cap key SHALL be its `id` when set, and otherwise a hash of the rule ID, the type and the whole
body in canonical form (numbers as written, keys sorted, no spacing, no HTML escaping), `max_iterations` and `when`
included.

#### Scenario: Storing and reformatting keep the key

- **WHEN** an action body holding `&` is stored and read back compacted and escaped, or its file is reformatted
- **THEN** its key is unchanged

#### Scenario: An edit changes the key

- **WHEN** any value in the body changes, `max_iterations` included, and no `id` is set
- **THEN** its key changes; with `id` set, the key is the `id`

### Requirement: Load refuses a condition its path can never fill

An expression rule with no `entity.pattern` runs on messages: `Load` SHALL refuse it when a condition's or an action
`when`'s field starts with `$entity.` or a string value contains `$entity.`. One with an `entity.pattern` runs on
entities: `Load` SHALL refuse the same for `$message.`. The refusal names the rule, the source and the position
(`conditions[<i>]` or `<list>[<j>].when[<i>]`), enabled or not.

#### Scenario: An entity token in a message rule

- **WHEN** a rule with no `entity.pattern` has a condition whose value is `zone-$entity.id`
- **THEN** `Load` fails naming the rule, the source and `conditions[0]`

#### Scenario: A message field in an entity rule

- **WHEN** a disabled rule with an `entity.pattern` has a condition on `$message.x`
- **THEN** `Load` fails naming the rule, the source and `conditions[0]`

#### Scenario: A message field in an entity rule's action guard

- **WHEN** a rule with an `entity.pattern` has an on_enter action whose `when` reads `$message.x`
- **THEN** `Load` fails naming the rule, the source and `on_enter[0].when[0]`
- **AND** the test that verifies this is `TestLoadRefuses`

### Requirement: State and lifecycle built-ins refuse settings they do not read

Each state and lifecycle built-in type SHALL refuse at load a body key neither the core nor it reads, naming key,
position, rule and source: `reconcile_predicates` reads `subject`, `predicate`, `object`, `projection_contract`,
`projection_group`; `update_kv` `bucket`, `key`, `payload`, `merge`; `lifecycle_transition` `workflow`, `phase`,
`reason`, `set`; `lifecycle_complete` `workflow`; `lifecycle_fail` `workflow`, `reason`.

#### Scenario: A state setting nothing acts on

- **WHEN** a `reconcile_predicates` action carries `ttl`, or a `lifecycle_complete` action `reason`
- **THEN** `Load` fails naming that key, the position, the rule and the source
- **AND** the test that verifies this is `TestBuiltinCheck`

### Requirement: State built-ins refuse a body they cannot run

At load, `update_kv` SHALL refuse an empty `bucket` or `key` and a literal bucket `kvcatalog.CheckGenericWrite`
refuses; `reconcile_predicates` a contract, group and predicate that do not name a reconcile-mode group of the set's
contracts holding the predicate. Each refusal SHALL be classified invalid, naming the position, the rule, the source
and the cause.

#### Scenario: A KV write to a framework bucket

- **WHEN** a rule with an `update_kv` action whose bucket is `GRAPH_STATUS` is loaded
- **THEN** `Load` fails naming the position, the rule, the source, the bucket and its owner
- **AND** the test that verifies this is `TestBuiltinCheck`

#### Scenario: A target outside the contracts

- **WHEN** a rule's reconcile action names a group whose mode is append, or a predicate outside its group
- **THEN** `Load` fails, classified invalid, naming the position, the rule, the source and the cause
- **AND** the test that verifies this is `TestReconcileCheck`

### Requirement: Lifecycle built-ins are refused when the handler set has none

At load, the three `lifecycle_*` types SHALL be refused when the set was built with lifecycle actions off, naming the
position, the rule and the source, and saying the rule processor has no lifecycle manager.

#### Scenario: No lifecycle manager

- **WHEN** a rule with a `lifecycle_transition` action is loaded with a set built with lifecycle actions off
- **THEN** `Load` fails naming the position, the rule and the source, and saying the rule processor has no lifecycle
  manager
- **AND** the test that verifies this is `TestBuiltinCheck`

### Requirement: Load refuses a guard on a state field no evaluation fills

A guard is given only `$state.iteration` and `$state.max_iterations`. `Load` SHALL refuse an action `when` whose field
starts with `$state.` and is neither, naming the rule, the source and the position `<list>[<j>].when[<i>]`, for every
rule type, enabled or not.

#### Scenario: A guard on the last transition

- **WHEN** a rule's first while_true action has a `when` whose second guard reads `$state.last_transition`
- **THEN** `Load` fails naming the rule, the source and `while_true[0].when[1]`
- **AND** the test that verifies this is `TestLoadRefuses`

### Requirement: Load returns a checked rule or refuses it

`Load` SHALL return a rule only when every condition and every action `when` has compiled and every action has passed
the check of its type's handler in the handler set given to `Load`. Otherwise it SHALL return an error classified
invalid that names the rule ID, the source (a file path, `inline_rules[<index>]`, or `rules.<pack_id>.<id>`), the
position (such as `on_enter[1].when[0]`) and the cause. A disabled rule SHALL be checked the same way. Nothing SHALL
skip a refused rule and continue.

#### Scenario: An unregistered action type is refused at load

- **WHEN** a rule's `on_enter[0]` has a type that is not in the handler set given to `Load`
- **THEN** `Load` fails naming the type, the rule, the source and `on_enter[0]`

#### Scenario: Rule-level checks

- **WHEN** a rule has a dotted ID, a negative `fire_every_n_events`, a condition on an undeclared or rule-opaque
  predicate, a refused regex pattern, or `rerun_on_recovery` with neither `on_enter` nor `on_recovery`
- **THEN** `Load` fails naming the rule, the source and the cause, whether the rule is enabled or not

#### Scenario: A condition that nothing fills is refused

- **WHEN** a rule condition reads a `$state.` field, or a condition or action `when` reads an `$entity.lifecycle.`
  field other than `phase`, `terminal` and `workflow`
- **THEN** `Load` fails naming the rule, the source, the position and the field, whether the rule is enabled or not

#### Scenario: Lifecycle fields need a lifecycle manager

- **GIVEN** an otherwise valid expression rule with an `entity.pattern` whose condition or action `when` reads
  `$entity.lifecycle.phase`
- **WHEN** the handler set has lifecycle actions off
- **THEN** `Load` fails naming the rule, the source, the position and the missing lifecycle manager
- **AND** with lifecycle actions on, the same rule loads

#### Scenario: An enabled cron rule loads

- **WHEN** an enabled rule has `type: "cron"`, a schedule the parser accepts and one action
- **THEN** `Load` returns it

#### Scenario: A disabled cron rule gets the common checks

- **WHEN** a disabled rule has `type: "cron"`, a schedule the parser accepts and one action, and passes the checks
  every rule gets
- **THEN** `Load` returns it

#### Scenario: A core-only pack loads with no product handler

- **WHEN** semboids' zone-steering rules are loaded with the set `NewHandlers` builds from no product handlers
- **THEN** every rule loads

### Requirement: A rule carries only what its type can use

`Load` SHALL refuse, naming the rule, the source and the field, enabled or not: a cron rule with no `schedule`, a
`schedule` the parser refuses, no action, or any of `conditions`, `on_enter`, `on_exit`, `while_true`, `on_recovery`,
`rerun_on_recovery`, `max_iterations`, `entity.pattern`, or a `logic` of `or`; and an expression rule with a `schedule`
or an `actions` list.

#### Scenario: A cron rule with a condition

- **WHEN** a disabled cron rule has a condition
- **THEN** `Load` fails naming the rule, the source and `conditions`
- **AND** the test that verifies this is `TestLoadCronRule`

#### Scenario: A six-field schedule

- **WHEN** a cron rule's schedule is `0 0 9 * * *`
- **THEN** `Load` fails naming the rule, the source and `schedule`

#### Scenario: Actions on an expression rule

- **WHEN** an expression rule has an `actions` list
- **THEN** `Load` fails naming the rule, the source and `actions`, whose actions would never run
- **AND** the test that verifies this is `TestExpressionRuleRefusesCronFields`

### Requirement: A cron action's guard reads only what a tick fills

`Load` SHALL refuse a cron rule whose action `when` has a field starting with, or a string value containing,
`$entity.`, `$message.`, `$prev.` or `$state.`, naming the rule, the source and `actions[<j>].when[<i>]`, enabled or
not: a tick has no entity, no message and no match state.

#### Scenario: An entity field in a cron guard

- **WHEN** a cron rule's first action has a `when` on `$entity.id`
- **THEN** `Load` fails naming the rule, the source and `actions[0].when[0]`
- **AND** the test that verifies this is `TestCronWhenPathCheck`

### Requirement: A cron schedule has one parser

A cron rule's `schedule` SHALL be parsed as the five-field form (minute, hour, day of month, month, day of week) or
one of the descriptors `@yearly`, `@annually`, `@monthly`, `@weekly`, `@daily`, `@midnight`, `@hourly` and
`@every <duration>`, either with an optional `TZ=` or `CRON_TZ=` prefix naming a time zone. A schedule with no prefix
SHALL run in the processor's local time zone, and the rule documentation SHALL say so.

#### Scenario: Accepted forms

- **WHEN** cron rules are loaded with the schedules `0 9 * * *`, `@daily`, `@every 90m`, `0 9 * * MON-FRI` and
  `CRON_TZ=Asia/Tokyo 0 9 * * *`
- **THEN** each loads, and after 08:00 UTC the last is next due at 00:00 UTC the following day
- **AND** the test that verifies this is `TestLoadCronRule`

### Requirement: A deadline is checked at load

A rule definition SHALL accept `deadline`, a Go duration, and `on_deadline`, an action list. `Load` SHALL refuse,
enabled or not, naming the rule, the source and the field, a `deadline` that does not parse or lies outside 1 s to
720 h, and either field without the other. `Load` SHALL check each `on_deadline` action as it checks an `on_enter`
action.

#### Scenario: A deadline loads

- **WHEN** an entity rule has `deadline` `10m` and one `on_deadline` action
- **THEN** `Load` returns the rule
- **AND** the test that verifies this is `TestLoadDeadline`

#### Scenario: A deadline out of range

- **WHEN** an entity rule's `deadline` is `500ms` or `721h`
- **THEN** `Load` fails naming the rule, the source and `deadline`
- **AND** the test that verifies this is `TestLoadDeadline`

### Requirement: A deadline goes only where every entry is recorded

`Load` SHALL refuse, enabled or not, naming the rule, the source and `deadline` or `on_deadline`: either field on a
cron rule or on a rule with no `entity.pattern`, and a `deadline` on a rule with a `cooldown` or a
`fire_every_n_events` above 1.

#### Scenario: A deadline with a cooldown

- **WHEN** a disabled entity rule has `deadline` `10m`, an `on_deadline` action and `cooldown` `1m`
- **THEN** `Load` fails naming the rule, the source and `deadline`
- **AND** the test that verifies this is `TestLoadDeadline`

#### Scenario: A deadline on a message rule

- **WHEN** a rule with no `entity.pattern` has a `deadline` and an `on_deadline` action
- **THEN** `Load` fails naming the rule, the source and `deadline`
- **AND** the test that verifies this is `TestLoadDeadline`
