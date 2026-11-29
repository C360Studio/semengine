# rule-actions Specification

## MODIFIED Requirements

### Requirement: The executor is built once with its dependencies

The executor SHALL be built by one constructor that takes the handler set, the publisher, the KV writer and, when the
set needs them, the triple writer, the predicate reconciler and the lifecycle manager, with no method that
changes one afterwards. The constructor SHALL refuse, classified invalid, a handler set that neither
`NewHandlers` nor the rule processor's build made, a missing publisher, a missing KV writer, a set built with triple
writes on and no triple writer, and a triple writer given with triple writes off. The executor SHALL be safe for
concurrent runs.

#### Scenario: The set and the writer disagree

- **WHEN** the executor is built from a set with triple writes on and no triple writer
- **THEN** construction fails, classified invalid, and no executor is returned
- **AND** the test that verifies this is `TestNewActionExecutorRefuses`

#### Scenario: No KV writer

- **WHEN** the executor is built with a publisher and no KV writer
- **THEN** construction fails, classified invalid, and no executor is returned
- **AND** the test that verifies this is `TestNewActionExecutorRefuses`

### Requirement: A graph write retries only what committed nothing

A remove, update or reconcile whose write meets a revision mismatch SHALL retry, at most five attempts in all, and then
SHALL return the last mismatch with its classification: a remove or update reads the entity again; a reconcile
re-sends the request it built on its first attempt, never filling its templates again. A graph write whose commit is
unknown SHALL return that failure at once and SHALL NOT be retried. An add SHALL be sent once.

#### Scenario: A mismatch, then success

- **WHEN** a remove's first conditional replace meets a revision mismatch and its second is applied
- **THEN** the action succeeds after two reads and two replaces
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: Mismatches every time

- **WHEN** every conditional replace of a remove meets a revision mismatch
- **THEN** the action fails after exactly five replaces and `errors.Is(err, errs.ErrRevisionMismatch)` holds
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: Commit unknown

- **WHEN** a remove's conditional replace fails with its commit unknown
- **THEN** the action fails with that classification after exactly one replace
- **AND** the test that verifies this is `TestTripleWriterRetries`

#### Scenario: A reconcile meets a concurrent change

- **WHEN** a reconcile's first request fails with a revision conflict that did not commit, and its object reads a
  message field the test changes after that first request
- **THEN** the second request equals the first, request ID included, and the action succeeds after two requests
- **AND** the test that verifies this is `TestReconcileRun`

### Requirement: An unfilled name stops the action

A built-in action SHALL fill each template it reads in one read and, when a token is left unfilled, SHALL fail,
classified invalid, naming the field and the token, with nothing written, published or moved and nothing logged. The
templates are a triple's and a reconcile's `subject` and `object`; a publish's `subject` and top-level string
properties; a KV write's `bucket`, `key` and every string of `payload`; a lifecycle action's `workflow`, `phase`,
`reason`, each string value of `set` and a typed `set` entry's string `value`.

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

## ADDED Requirements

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
