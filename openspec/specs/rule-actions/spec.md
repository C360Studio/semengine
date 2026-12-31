# rule-actions Specification

## Purpose
A loaded rule's action runs through the handler its type has in the handler set, built-in or a product's. Every
handler changes the world only through the outputs the executor hands it, which publish and write triples with the
framework's checks and stamps. The built-in `publish`, `add_triple`, `remove_triple` and `update_triple` actions fill
their templates in one read and fail on a token left unfilled; the triple actions write through graph-ingest under
source `rule_engine` and never remove another writer's value. The state actions run too: `update_kv` writes a product's
existing KV bucket, never a catalogued framework one; `reconcile_predicates` replaces the rules' statements of one
predicate group through the pack's projection contracts; and `lifecycle_transition`, `lifecycle_complete` and
`lifecycle_fail` move a participant through the lifecycle manager.

## Requirements

### Requirement: The rule package reaches no agentic or governance package

`processor/rule` and its subpackages SHALL NOT import, directly or through their dependencies, a package whose import
path has an element named `agentic`, beginning `agentic-`, or named `governance`. A sensitivity test SHALL require the
contract test's failure for a temporary module whose rule package reaches such a path.

#### Scenario: Dependency listing

- **WHEN** a contract test lists the dependencies of `./processor/rule/...`
- **THEN** no listed path has an `agentic`, `agentic-*` or `governance` element
- **AND** the tests that verify this are `TestRuleReachesNoAgenticOrGovernancePackage` and
  `TestRuleReachesNoAgenticOrGovernancePackageSensitivity`

### Requirement: An action runs through its type's handler

The rule processor SHALL run an action by calling `Run(ctx, action, execution context, outputs)` on the handler its
type has in the handler set the executor was built from, built-in or a product's, with the action's `Body` as decoded
and the outputs of "A handler changes the world through its outputs". A type the set does not hold, a nil context and
a nil execution context SHALL each be refused, classified invalid, naming the type and the rule, with no handler
called.

#### Scenario: A product's handler runs at fire

- **WHEN** a set built by `NewHandlers` holds a product handler for `test_family`, a rule using it loads, and the
  executor runs that rule's action
- **THEN** the handler's `Run` receives the action whose `Body` equals the rule file's bytes, the execution context and
  the framework's outputs
- **AND** the test that verifies this is `TestRunDispatch`

### Requirement: A handler's error reaches the caller intact

An error a handler's `Run` returns SHALL reach the executor's caller wrapped, naming the rule and the type, so that
`errors.As` and `errors.Is` still find what the handler returned.

#### Scenario: A handler's typed error passes through

- **WHEN** a handler's `Run` returns a `*DenyVerdict`, or an error classified transient
- **THEN** the executor's error yields that `*DenyVerdict` through `errors.As`, or keeps the transient class
- **AND** the test that verifies this is `TestRunDispatch`

### Requirement: The executor is built once with its dependencies

One constructor SHALL build the executor from the handler set, the publisher, the KV writer and, when the set needs
them, the triple writer, the predicate reconciler and the lifecycle manager; no method changes one afterwards. It
SHALL refuse, classified invalid, a set neither `NewHandlers` nor the rule processor's build made, a missing publisher
or KV writer, and triple writes on with no triple writer or off with one. Runs SHALL be safe concurrently.

#### Scenario: The set and the writer disagree

- **WHEN** the executor is built from a set with triple writes on and no triple writer
- **THEN** construction fails, classified invalid, and no executor is returned
- **AND** the test that verifies this is `TestNewActionExecutorRefuses`

#### Scenario: No KV writer

- **WHEN** the executor is built with a publisher and no KV writer
- **THEN** construction fails, classified invalid, and no executor is returned
- **AND** the test that verifies this is `TestNewActionExecutorRefuses`

### Requirement: A handler changes the world through its outputs

The outputs handed to every handler SHALL publish and add one triple; the built-ins SHALL also remove and replace
through them. Each statement SHALL carry source `rule_engine`, its write time and confidence 1, never a handler's
choice, and go to graph-ingest's typed mutation operations. A built-in handed outputs the executor did not build SHALL
refuse, classified invalid, sending nothing: an in-package guard, not a product-facing contract.

#### Scenario: A handler's triple carries the rule source

- **WHEN** a product handler adds a triple through its outputs
- **THEN** the stored statement's source is `rule_engine` and its timestamp is set
- **AND** the test that verifies this is `TestTripleWriter`

### Requirement: A product's triple add fails when triple writes are off

With the handler set built with triple writes off, a product handler's triple add through its outputs SHALL fail at
fire, classified invalid, saying the rule processor writes no triples, with nothing sent.

#### Scenario: A product handler adds a triple with writes off

- **WHEN** the set was built with triple writes off and a product handler adds a triple through its outputs
- **THEN** the add fails, classified invalid, and no request is sent
- **AND** the test that verifies this is `TestOutputsAddTripleWritesOff`

### Requirement: A triple write is checked before it is sent

A triple write SHALL pass `ValidateEntityID` on its subject and `RequireDeclaredPredicate` on its predicate before
any request, and otherwise SHALL be refused, classified invalid, with nothing sent.

#### Scenario: A bad subject is refused before sending

- **WHEN** a handler adds a triple whose subject is not a six-part entity ID
- **THEN** the add fails, classified invalid, and no request is sent
- **AND** the test that verifies this is `TestTripleWriterRefusesBeforeSending`

### Requirement: Every publish refuses a reserved or empty subject

The outputs SHALL refuse to publish to a subject that starts with `$`, is in `user.response.>`, `graph.mutation.>` or
`rule-deadline.>`, or has an empty token, classified invalid and naming the subject, before the publisher is called,
whatever handler asks and whatever substitution produced the subject.

#### Scenario: A product handler publishes to the reserved space

- **WHEN** a product handler's `Run` publishes through its outputs to `user.response.x`, `$KV.B.k`, `$O.B.M.x`,
  `$JS.d.API.$KV.B.k`, `graph.mutation.entity.delete`, `rule-deadline.p.arm.r.e` or `a..b`
- **THEN** the publish fails, classified invalid, and the publisher is not called
- **AND** the test that verifies this is `TestOutputsPublish`

#### Scenario: A template fills a bucket's subject

- **WHEN** a `publish` action's subject is `$message.topic` and the message's `topic` is `$KV.ENTITY_STATES.x`
- **THEN** the action fails, classified invalid, and the bucket's key is unchanged
- **AND** the test that verifies this is `TestPublishNeverWritesABucket`

#### Scenario: A template fills a pending deadline's subject

- **WHEN** a rule's deadline is pending for an entity and another rule's `publish` action has a subject that a template
  fills with that timer's `rule-deadline.<pack>.arm.<rule>.<entity>`
- **THEN** the action fails, classified invalid, and `RULE_DEADLINES` still holds the timer
- **AND** the test that verifies this is `TestPublishNeverReplacesADeadline`

#### Scenario: Subjects that stay open

- **WHEN** a handler publishes to `KV.x`, `a.$KV.b`, `graph.mutations.x`, `rule-deadline`, `rule-deadlines.x`,
  `health.x`, `_INBOX.x` or `a.*.b`
- **THEN** the message is sent

### Requirement: A publish action sends the rule envelope

A `publish` action SHALL publish to its filled subject one JSON object with exactly the keys `entity_id` (the
execution context's entity ID), `subject` (the filled subject), `timestamp` (RFC 3339 with nanoseconds, in UTC),
`source` (`rule_engine`) and `properties`: the action's properties with each top-level string value filled as text and
every other value as written, or `null` when the action has none.

#### Scenario: semboids' steering envelope

- **WHEN** semboids' `food-attract` action runs on a message whose `boid_id` is 7 and `zone_id` is `food-1`
- **THEN** one message goes to `boids.steering` whose `properties` are `{"boid_id": "7", "zone_id": "food-1", "kind":
  "attract", "ttl_ticks": 90}` and whose `source` is `rule_engine`
- **AND** the test that verifies this is `TestPublishAction`

### Requirement: An add appends the rule's statement

`add_triple` SHALL append its statement to an existing entity. An append that adds nothing SHALL succeed. An entity
that does not exist SHALL be refused classified invalid with code `entity_not_found`; a subject the reply reports
failed SHALL be refused with the reply's class and code.

#### Scenario: An add to an entity that does not exist

- **WHEN** an `add_triple` action names a subject no entity has
- **THEN** it fails with code `entity_not_found`, and no entity is created
- **AND** the test that verifies this is `TestTripleWriter`

### Requirement: A remove clears only what rules wrote

`remove_triple` SHALL read its subject exactly and send a conditional replace that removes every statement of its
predicate whose source is `rule_engine`, and SHALL leave the predicate's statements from every other source. A remove
over a predicate holding statements only from other sources SHALL fail, classified invalid, and send nothing. A remove
whose entity does not exist SHALL fail with the read's `entity_not_found`, classified invalid.

#### Scenario: Another writer's value stays

- **WHEN** a predicate holds one statement from `rule_engine` and one from another source, and a `remove_triple` action
  names it
- **THEN** the predicate holds only the other source's statement
- **AND** the test that verifies this is `TestTripleWriter`

#### Scenario: Only another writer's value is there

- **WHEN** a predicate holds statements only from a source other than `rule_engine`, and a `remove_triple` action
  names it
- **THEN** the action fails, classified invalid, with an error naming the predicate and that source
- **AND** nothing is sent and the entity's revision is unchanged
- **AND** the test that verifies this is `TestTripleWriter`

#### Scenario: Nothing to clear

- **WHEN** a predicate holds no statement, and a `remove_triple` action names it
- **THEN** the action succeeds
- **AND** the test that verifies this is `TestTripleWriter`

### Requirement: An update replaces in one write

`update_triple` SHALL read its subject exactly and send a conditional replace that makes the `rule_engine` statements
of its predicate exactly its one statement, committing at most one write, and SHALL leave the predicate's statements
from every other source. An update whose entity does not exist SHALL fail with the read's `entity_not_found`,
classified invalid.

#### Scenario: An update over a held value

- **WHEN** a predicate holds a `rule_engine` statement and an `update_triple` action gives it another value
- **THEN** the entity's revision rises by exactly one and the predicate's only `rule_engine` statement is the new value
- **AND** the test that verifies this is `TestTripleWriter`

### Requirement: A graph write retries only what committed nothing

A remove, update or reconcile whose write meets a revision mismatch SHALL retry, at most five attempts in all, and then
SHALL return the last mismatch, classified: a remove or update reads the entity again; a reconcile re-sends its first
request, its templates never filled again. A request proven not taken (`rule-processor`) SHALL be sent again and SHALL
not use or reset attempts. Otherwise an add SHALL be sent once, and a write whose commit is unknown SHALL fail and
SHALL NOT be retried.

#### Scenario: A mismatch, then success

- **WHEN** a remove's first conditional replace meets a revision mismatch and its second is applied
- **THEN** the action succeeds after two reads and two replaces
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: Mismatches every time

- **WHEN** every conditional replace of a remove meets a revision mismatch
- **THEN** the action fails after exactly five replaces and `errors.Is(err, errs.ErrRevisionMismatch)` holds
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: An outage between mismatches

- **WHEN** four conditional replaces of a remove or update meet a revision mismatch, the next read finds no responder,
  graph-ingest then answers, and the next replace meets a mismatch
- **THEN** the action fails with that mismatch after exactly five replaces, though a sixth would succeed
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: Commit unknown

- **WHEN** a remove's conditional replace fails with its commit unknown and no proof that it was not taken
- **THEN** the action fails with that classification after exactly one replace
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: A reconcile meets a concurrent change

- **WHEN** a reconcile's first request fails with a revision conflict that did not commit, and its object reads a
  message field the test changes after that first request
- **THEN** the second request equals the first, request ID included, and the action succeeds after two requests
- **AND** the test that verifies this is `TestReconcileRun`

### Requirement: A triple action targets the firing entity unless it names one

A triple action without a `subject`, or with an empty one, SHALL write to the execution context's entity ID; one with a
`subject` SHALL write to its filled value. An action with neither SHALL be refused, classified invalid. Its `predicate`
SHALL be used as written. A whole `object` that is one token SHALL keep its value's type; any other `object` SHALL be
filled as text.

#### Scenario: A stamp on another entity

- **WHEN** an `add_triple` action's subject is `$entity.triple.agent.run.entity-id` and the firing entity holds that
  predicate
- **THEN** the statement is written to the entity that predicate names
- **AND** the test that verifies this is `TestTripleActionFields`

### Requirement: An unfilled name stops the action

A built-in action SHALL fill each template it reads in one read and, on a token left unfilled, SHALL fail, classified
invalid, naming field and token, with nothing written, published, moved or logged. The templates: a triple's and a
reconcile's `subject` and `object`; a publish's `subject` and top-level string properties; a KV write's `bucket`,
`key` and `payload` strings; a lifecycle action's `workflow`, `phase`, `reason` and `set` string values.

#### Scenario: A value no condition guarantees

- **WHEN** an `add_triple` action's object is `$entity.triple.coordinator.decision.reason` and the firing entity has no
  such triple
- **THEN** the action fails naming `object` and the token, and no statement is written
- **AND** the test that verifies this is `TestUnfilledNameStopsAction`

#### Scenario: A KV key that does not fill

- **WHEN** an `update_kv` action's key is `plan.$message.missing` and the message has no such field
- **THEN** the action fails naming `key` and the token, and the KV writer is not called
- **AND** the test that verifies this is `TestUpdateKVRun`

#### Scenario: A set value that does not fill

- **WHEN** a `lifecycle_transition` action's `set` gives a field `$message.missing`, or a typed entry
  `{"op": "set", "value": "$message.missing"}`, and the message has no such field
- **THEN** the action fails naming the field and the token, and the manager is not called
- **AND** the test that verifies this is `TestLifecycleActions`

### Requirement: A deny verdict is one typed error

`DenyVerdict` SHALL carry the rule ID and the reason; `errors.Is(err, ErrDenyVerdict)` SHALL hold for any error that
wraps a `*DenyVerdict`, and `errors.As` SHALL yield it with its rule ID and reason.

#### Scenario: A wrapped verdict

- **WHEN** an error wraps `&DenyVerdict{RuleID: "r", Reason: "x"}`
- **THEN** `errors.Is(err, ErrDenyVerdict)` holds and `errors.As` yields rule ID `r` and reason `x`
- **AND** the test that verifies this is `TestDenyVerdict`

### Requirement: The handler set and the executor's state dependencies agree

The executor's constructor SHALL refuse, classified invalid, a set holding projection contracts and no predicate
reconciler, a reconciler and a set with no contracts, a set built with lifecycle actions on and no lifecycle manager,
and a manager with them off.

#### Scenario: Contracts with no reconciler

- **WHEN** the executor is built from a set holding projection contracts and no predicate reconciler
- **THEN** construction fails, classified invalid, and no executor is returned
- **AND** the test that verifies this is `TestNewActionExecutorRefuses`

#### Scenario: Lifecycle actions with no manager

- **WHEN** the executor is built from a set with lifecycle actions on and no lifecycle manager
- **THEN** construction fails, classified invalid, and no executor is returned
- **AND** the test that verifies this is `TestNewActionExecutorRefuses`

### Requirement: A KV write never reaches a catalogued framework bucket

`kvcatalog.CheckGenericWrite(bucket)` SHALL return nil for a bucket no owner-only catalog row names, and otherwise an
error classified invalid naming the bucket, its owner and where its writes belong; a member of a catalogued name
family SHALL be refused as its family is. An `update_kv` action SHALL check its bucket after filling, and the rule
processor's KV writer SHALL check every bucket again before it opens one.

#### Scenario: A filled bucket names a framework bucket

- **WHEN** an `update_kv` action's bucket is `$message.bucket` and the message gives `ENTITY_STATES`
- **THEN** the action fails, classified invalid, naming `ENTITY_STATES` and graph-ingest, and the KV writer is not
  called
- **AND** the test that verifies this is `TestUpdateKVRun`

#### Scenario: The writer refuses on its own

- **WHEN** the KV writer is asked to put into `ENTITY_STATES` or `semengine_config_acme_dep`
- **THEN** it fails, classified invalid, and opens or creates no bucket
- **AND** the test that verifies this is `TestKVWriter`

#### Scenario: Every catalog bucket is refused

- **WHEN** `CheckGenericWrite` is called with each catalog row's bucket name as a literal string (the config family by
  a member, `semengine_config_acme_dep`, since the bare prefix names no bucket)
- **THEN** each returns an error classified invalid naming the bucket's owner, and `semengine_config` and
  `APP_PLAN_STATES` return nil
- **AND** the test that verifies this is `TestCheckGenericWrite`

### Requirement: A KV write goes only into a bucket that exists

The KV writer SHALL open a bucket only if it exists and SHALL NOT create one. An `update_kv` action SHALL check its
filled key with `natsclient.ValidateKVLiteralKey` before writing, SHALL merge `payload`'s top-level keys into the
stored document with a compare-and-set update when `merge` is true, and SHALL replace the document otherwise.

#### Scenario: The bucket does not exist

- **WHEN** an `update_kv` action writes to a bucket that does not exist
- **THEN** the action fails naming the bucket, and the bucket still does not exist afterwards
- **AND** the test that verifies this is `TestKVWriter`

#### Scenario: A merge keeps the stored keys

- **WHEN** a document `{"a": 1}` is stored and an `update_kv` action with `merge` true writes `{"b": 2}` to it
- **THEN** the stored document is `{"a": 1, "b": 2}`
- **AND** the test that verifies this is `TestKVWriter`

#### Scenario: A merge keeps stored numbers to the digit

- **WHEN** a document `{"id": 9007199254740993}` is stored and a merge writes `{"status": "ready"}` to it
- **THEN** the stored `id` is still `9007199254740993`, and numbers nested in the document keep their digits too
- **AND** the test that verifies this is `TestKVWriter`

#### Scenario: A merge into a stored value that is not an object

- **WHEN** the value stored at the key is `null`, an array, a string, a number or an object followed by more text,
  and a merge writes to it
- **THEN** the action fails, classified invalid and naming the key, and the stored value is unchanged
- **AND** the test that verifies this is `TestKVWriter`

### Requirement: A pack's projection contracts come from its rules

The rule package SHALL work out a pack's projection contracts from all its rules' `reconcile_predicates` actions,
reading their bodies only through the reconcile action's own decode. The contracts SHALL NOT depend on the order of the
rules. A refusal of an action SHALL name the least failing one by rule ID, then list (`on_enter`, `on_exit`,
`while_true`, `on_recovery`, `actions`), then position; a derived contract the contract check refuses whole is named
by contract.

#### Scenario: Rule order does not matter

- **WHEN** the same rules are given in a shuffled order
- **THEN** the derivation returns equal contracts, or the same refusal naming the same action
- **AND** the test that verifies this is `TestProjectionContracts`

### Requirement: A pack gives each rule ID once

The derivation of a pack's projection contracts SHALL refuse, classified invalid, a pack that gives one rule ID more
than once, naming the least such ID, since its refusals are ordered by rule ID.

#### Scenario: A rule ID given twice

- **WHEN** a pack gives rule IDs `z`, `b`, `z`, `b` and `a`
- **THEN** the derivation is refused, classified invalid, naming `b`
- **AND** the test that verifies this is `TestProjectionContracts`

### Requirement: Undeclared contracts are derived and never widened

With no contracts declared, the rule package SHALL derive, per contract name, one reconcile-mode contract whose entity
pattern is the action's literal subject or, with no subject or `$entity.id`, the rule's entity pattern. It SHALL refuse
an action whose subject is a template, one whose rule has no entity pattern, and two patterns under one name.

#### Scenario: A templated subject with no declared contracts

- **WHEN** a rule's reconcile action has the subject `$entity.triple.agent.lineage.run-loop-entity-id` and the pack
  declares no contracts
- **THEN** the derivation fails naming the rule and the action's position
- **AND** the test that verifies this is `TestProjectionContracts`

### Requirement: Declared contracts cover every reconcile action

With contracts declared, the rule package SHALL use them as the pack's contracts and SHALL refuse the pack unless they
cover every reconcile action's contract, group, reconcile mode, predicate and, for a literal or pattern-inferred
subject, its entity pattern, naming the action that is not covered.

#### Scenario: A declared set that misses a contract

- **WHEN** a pack declares an empty set of contracts and one rule has a reconcile action
- **THEN** the derivation fails naming the rule, the position and the missing contract
- **AND** the test that verifies this is `TestProjectionContracts`

### Requirement: A reconcile replaces the rules' statements of one group

A `reconcile_predicates` action SHALL send one reconcile of its group through the predicate reconciler for its subject
(the firing entity unless it names one): with no `object`, or an empty one as written, no statement, which clears the
group; otherwise one statement, a whole-token object keeping its type, under source `rule_engine`, its write time and
confidence 1. Only `rule_engine`'s statements of the group SHALL change.

#### Scenario: Another writer's statement stays

- **WHEN** an entity holds a statement of the group's predicate from another source and a reconcile action writes the
  rule's value
- **THEN** the entity holds the rule's new statement and the other source's statement unchanged
- **AND** the test that verifies this is `TestReconcileAction`

#### Scenario: A clear

- **WHEN** a reconcile action with no `object` runs on an entity holding rule statements of two predicates of its group
- **THEN** neither predicate holds a rule statement afterwards, and other predicates are unchanged
- **AND** the test that verifies this is `TestReconcileAction`

### Requirement: A reconcile's request ID names its firing

A `reconcile_predicates` action's request ID SHALL be built from the rule ID, the entity, the match iteration and the
action's firing-cap key, so every send of one firing carries the same ID. At the same rule, entity and iteration,
editing the body of an action with no `id` changes its hash-derived cap key and so its request ID; an action with an
explicit `id` keeps its cap key and request ID.

#### Scenario: The request ID of a firing

- **WHEN** a reconcile action of rule `r` fires on an entity at iteration 2
- **THEN** its request ID is `rule:r:<entity>:2:<cap key>`, the cap key being the action's firing-cap key
- **AND** the test that verifies this is `TestReconcileRun`

#### Scenario: An edited action

- **WHEN** a reconcile action's body is edited and it fires again at the same rule, entity and iteration
- **THEN** with no `id` its request ID differs from the first firing's, and with an explicit `id` it is the same
- **AND** the test that verifies this is `TestReconcileRun`

### Requirement: A lifecycle action moves its participant through the manager

A lifecycle action SHALL act on the execution context's entity, refusing an empty ID, under the workflow it names or
the one the manager finds. `lifecycle_transition` SHALL check each `set` key with `AssertRuleWritable` first and apply
the phase and every `set` entry in one manager update, with source `rule` and its filled reason; `lifecycle_complete`
SHALL complete the entity; `lifecycle_fail` SHALL fail it with its filled reason. An empty phase or fail reason SHALL
be refused.

#### Scenario: A phase and a field in one update

- **WHEN** a `lifecycle_transition` action moves an entity to a new phase and sets an operator-writable field
- **THEN** the entity's phase and the field change in one revision
- **AND** the test that verifies this is `TestLifecycleTransitionAction`

#### Scenario: A number the field cannot hold

- **WHEN** a `lifecycle_transition` action sets `4294967296`, `4294967296.0` or `-1` into a `uint32` field, sets
  `-9223372036854775809.0` into an `int` field, or increments an `int` field already at its largest value
- **THEN** the action fails, classified invalid and naming the field, and neither the field nor the phase changes
- **AND** the test that verifies this is `TestLifecycleActions`

#### Scenario: A field rules may not write

- **WHEN** a `lifecycle_transition` action sets a field that is not operator-writable
- **THEN** the action fails naming the field, and the entity is unchanged
- **AND** the tests that verify this are `TestLifecycleActions` and `TestLifecycleTransitionAction`
