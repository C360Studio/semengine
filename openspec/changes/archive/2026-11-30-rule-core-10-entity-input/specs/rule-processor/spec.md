# Delta: rule-processor

## MODIFIED Requirements

### Requirement: The configuration is strict

Construction SHALL refuse, classified invalid and naming the key, a configuration key the processor does not define,
`message_cache`, `buffer_window_size`, `alert_cooldown_period`, `consumer` and `entity_watch_buckets` included, and
`debounce_delay_ms`, `startup_attempts` or `startup_interval_ms` without an entity input. It SHALL refuse a missing
or invalid `pack_id`, a `projection_contracts` of null, and data after the configuration object.

#### Scenario: A dead key

- **WHEN** the configuration holds `buffer_window_size`, or `entity_watch_buckets`
- **THEN** construction and the port declarer both fail naming that key
- **AND** the test that verifies this is `TestConfigRefusesUnknownKeys`

#### Scenario: An entity key with no entity input

- **WHEN** the configuration holds `debounce_delay_ms` and no `kv-watch` input
- **THEN** construction and the port declarer both fail naming `debounce_delay_ms`
- **AND** the test that verifies this is `TestEntityInputAdmission`

### Requirement: The port declarer refuses what the raw configuration shows

The port declarer SHALL refuse what construction refuses from the raw configuration alone, doing no I/O; reading
rules files is construction's alone.

#### Scenario: What the raw configuration shows

- **WHEN** the configuration has an unknown key, an entity key with no entity input, a missing or invalid `pack_id`,
  a null `projection_contracts`, data after the object, an input port of a kind other than `nats`, `jetstream` or
  `kv-watch`, a `kv-watch` input that is not of `ENTITY_STATES` or has a key filter or history, a second `kv-watch`
  input, a `jetstream` input port whose name cannot be part of a consumer name or holds `-`, a `jetstream` input whose
  ack policy is `none` or `all` or whose `max_ack_pending` is `-1`, or a `max_live_deliveries` below 1
- **THEN** the port declarer refuses it, as construction does

#### Scenario: The declarer and construction agree

- **WHEN** a configuration with an unknown key, or with a `kv-watch` input holding a key filter, is given to the port
  declarer and to construction
- **THEN** both refuse it, naming the same key or port, and the declarer reads no rules file
- **AND** the test that verifies this is `TestDeclarePortsMatchesConstruction`

### Requirement: Only what an input can feed is accepted

Construction SHALL accept `nats` and `jetstream` inputs and at most one entity input: a `kv-watch` input of every
`ENTITY_STATES` key with no history. It SHALL refuse any other input, naming port and kind; an enabled entity rule
with no entity input, or an enabled message rule with no message input, naming the rule; an entity input when no
rule has an `entity.pattern`; and a message input without a payload registry. Rule checks run after every rule loads.

#### Scenario: An enabled message rule with a message input

- **WHEN** the processor is built with an enabled rule that has no `entity.pattern` and a `nats` input port
- **THEN** construction succeeds
- **AND** the test that verifies this is `TestConstructionAdmitsMessageInputs`

#### Scenario: An enabled message rule with no message input

- **WHEN** the processor is built with an enabled rule that has no `entity.pattern` and no input port
- **THEN** construction fails naming the rule

#### Scenario: An enabled entity rule

- **WHEN** the processor is built with an enabled rule that has an `entity.pattern`, once with the entity input and
  once without it
- **THEN** the first succeeds and the second fails naming the rule and saying no entity input feeds it
- **AND** the test that verifies this is `TestEntityInputAdmission`

#### Scenario: An entity input with no entity rule

- **WHEN** the processor is built with the entity input and only message rules
- **THEN** construction fails naming the port

#### Scenario: Only disabled rules

- **WHEN** the processor is built with two disabled rules and no input port
- **THEN** construction succeeds, and status reports two rules loaded and none enabled

### Requirement: Interrupted work stops the processor's input

When the heartbeat helper reports that its owner must stop, or a delivery arrives at the helper limit, the processor
SHALL leave that delivery unsettled, log it at Error, count `reason="interrupted"`, stop taking input on every input,
the entity input included, and report Health degraded, naming the input, until restarted. Work that has not started
an action SHALL start none and leave its delivery unsettled; the processor SHALL NOT retry or terminate a message
because of the stop.

#### Scenario: Owner stop with an action held and a message waiting

- **WHEN** a real delivery's product action is held and a second for the same lane waits on a live connection, and
  the consumer callback of the started processor is then given a recording message whose `Metadata()` returns an
  error, or, in a second case, a message for another key arrives at `max_live_deliveries` 2; the test waits for the
  `interrupted` count and then for no pull request outstanding on the processor's consumer before publishing a third
  message
- **THEN** Health reports the processor degraded, naming the input, the waiting message starts no action, and the third
  message stays pending on the stream; with the step that stops taking input removed, while the `interrupted` count
  and degraded Health remain, the test fails
- **AND** the test that verifies this is `TestOwnerStopStopsLane`

#### Scenario: The entity input stops too

- **WHEN** a processor with an entity input and a jetstream input stops taking input, and an entity is then written
- **THEN** no entity rule is evaluated for that write
- **AND** the test that verifies this is `TestHaltStopsEntityInput`

### Requirement: Stop finishes every accepted message before the run context ends

`Stop` SHALL stop every input taking messages and stop the entity input's watch, let each accepted message and entity
update finish its evaluations, actions, saves and settlement under a live run context, join every consumer's
handlers, every delivery's heartbeat, the entity follower and the keyed pool, then end the run context and return
nil. When `Stop`'s context ends first it SHALL return that error, leave the run context live and keep what it holds
for a later `Stop`.

#### Scenario: A message held in an action

- **WHEN** an action is held mid-message and a first `Stop`, under a context the test then cancels, returns that error
- **THEN** the action is still held with its context live; once released, the record reads back as saved, for a
  JetStream input the server shows no acknowledgement pending and the ack floor at the message's sequence, and a
  second `Stop` returns nil
- **AND** the test that verifies this is `TestStopFinishesHeldMessage`

#### Scenario: An entity update held in an action

- **WHEN** an entity rule's action is held and a first `Stop`, under a context the test then cancels, returns that
  error
- **THEN** the action is still held with its context live; once released, the record reads back as saved and a
  second `Stop` returns nil
- **AND** the test that verifies this is `TestStopFinishesHeldEntityEvaluation`

## ADDED Requirements

### Requirement: The entity input follows ENTITY_STATES from Start

The processor SHALL follow `ENTITY_STATES` through one keys-only `graph/follower` watch on the component's
connection, opened at `Start` after a startup wait of `startup_attempts` × `startup_interval_ms`. When the bucket
does not appear, `Start` SHALL fail, classified transient, and hold nothing.

#### Scenario: The bucket never appears

- **WHEN** the processor starts with an entity input and no `ENTITY_STATES` bucket
- **THEN** `Start` fails, classified transient, after the startup wait, and holds nothing
- **AND** the test that verifies this is `TestStartFailsWithoutEntityStates`

### Requirement: An entity update reaches every matching entity rule

For each entry, every enabled entity rule whose pattern matches the key SHALL be evaluated on that key's lane, under
the run context, over the entity read at evaluation time when its read revision equals its delivered revision. A put
whose read finds no entity, or a newer revision, SHALL evaluate nothing.

#### Scenario: A write fires a rule

- **WHEN** an entity matching a rule's pattern and conditions is written
- **THEN** the rule's `on_enter` runs once
- **AND** the test that verifies this is `TestEntityRuleFiresOnEntityWrite`

### Requirement: A put evaluates only its delivered revision

The processor SHALL hold to this: A put may evaluate a value only when its read revision equals the delivered
revision selected for that job (the greatest folded delivery for debounce). If the read is newer, the put is
superseded. Its job must not apply the newer value ahead of an intervening tombstone.

#### Scenario: A delete and recreate behind a held lane

- **WHEN** a lane is held and put, delete and recreate deliveries of one key arrive in order, including a detached
  debounce batch
- **THEN** the old saved match exits once, the recreated match enters once, the recreated record survives, and
  bootstrap completion waits for the admitted recovery to settle
- **AND** the test that verifies this is `TestPutDeleteRecreateOrder`

### Requirement: Bootstrap recovery follows its key

The processor SHALL hold to this: A pending bootstrap recovery follows the key to the first evaluable value of the
same incarnation, or ends at its tombstone. Keep that replay work outstanding until either outcome or a declared
terminal failure.

#### Scenario: A superseded replay put

- **WHEN** a replayed put is superseded by a newer read before its recovery runs
- **THEN** the recovery runs on the first evaluable value of the same incarnation, or ends at its tombstone, and
  bootstrap completion waits for it
- **AND** the test that verifies this is `TestPutDeleteRecreateOrder`

### Requirement: A delete applies before a recreated entity

The processor SHALL hold to this: Apply a delete before evaluating a recreated entity. A superseded debounce batch
must not submit stale work after the same key’s delete. Each delivered revision reaches a terminal outcome once. A
key-scoped completion may cover several folded revisions after the work they represent is terminal.

#### Scenario: Recreate after delete

- **WHEN** a saved match's entity is deleted and recreated while its lane is busy
- **THEN** the delete's cleanup runs before the recreated entity is evaluated, and the recreated record survives
- **AND** the test that verifies this is `TestPutDeleteRecreateOrder`

### Requirement: Every entity entry is completed once

Each delivered entry SHALL be completed exactly once: at delivery when its key is refused, or no enabled entity rule
matches it and it is a put or the pack has no message input; else after its work, whatever the outcome. It SHALL be left
incomplete only when input has stopped or the key is still folded at `Stop`. The processor SHALL report no unresolved
failures to the follower.

#### Scenario: Unmatched entries and replay

- **WHEN** the store holds entities no rule matches and one a rule matches, and the processor starts
- **THEN** the envelope reports `bootstrap_complete` only after the matching entity's rule has run
- **AND** the tests that verify this are `TestUnmatchedEntryCompletes` and `TestEnvelopeCompletesAfterEvaluation`

### Requirement: A restart recovers each entity once

The first replay entry of a key that matches an entity rule SHALL be evaluated as a bootstrap snapshot; every later
entry of that key SHALL be evaluated as live. The processor does not rely on a watch delivering a key once during the
replay; that is not promised.

#### Scenario: A key replayed twice

- **WHEN** one key is delivered twice before the end of the replay, with a saved match and a recovery list
- **THEN** recovery runs once
- **AND** the test that verifies this is `TestBootstrapAdmitsOnePerKey`

### Requirement: A transient failure is retried alone

A rule whose evaluation failed transiently with no action attempted SHALL be evaluated again alone on the same
snapshot: at most three attempts, one then two seconds apart, then counted
`exhausted`. No retry SHALL start once input has stopped. A rule that attempted an action SHALL NOT be evaluated
again for that snapshot. A failure not classified transient SHALL NOT be retried.

#### Scenario: Two rules, one transient lookup

- **WHEN** opted-in rules A and B hold saved matches for one entity at revision 7, and at bootstrap B's first lifecycle
  lookup fails transiently and its second succeeds
- **THEN** A and B each publish exactly once
- **AND** the test that verifies this is `TestBootstrapRetryPublishesOnce`

#### Scenario: A permanent failure

- **WHEN** the lifecycle lookup fails with a decode error
- **THEN** the rule is evaluated once, nothing runs, and the failure is counted `invalid`
- **AND** the test that verifies this is `TestPermanentLookupNotRetried`

#### Scenario: Stopping during a retry

- **WHEN** a rule's lookup fails transiently and `Stop` begins before its second attempt
- **THEN** no second attempt runs, the failure is counted `exhausted`, and the rule's record is unchanged
- **AND** the test that verifies this is `TestNoRetryAfterStop`

### Requirement: A transient read is retried before any rule acts

The processor SHALL hold to this: Retry a transient Get before any rule acts. The first successful read supplies the
snapshot. Once acquired, keep that snapshot fixed for per-rule evaluation retries. Apply D7’s attempt limits and
intake-stop rule.

#### Scenario: A read that fails once

- **WHEN** the job's first read of an entity fails transiently and its second succeeds
- **THEN** no rule acts before the second read, and every per-rule retry evaluates that second read's snapshot
- **AND** the test that verifies this is `TestBootstrapRetryPublishesOnce`

### Requirement: A deleted entity exits and loses its records

A delete or purge entry SHALL be applied as delivered and never decoded: each matching entity rule is evaluated as not
matching, so a saved match runs `on_exit`. Then, when a matching rule had a record or the pack has a message input,
every record of the pack for that entity SHALL be deleted. A delivery at or below an applied revision, and a second
delete, SHALL run no action.

#### Scenario: Delete after a match

- **WHEN** a matching entity is deleted, and the same revision and a second delete are then delivered again
- **THEN** `on_exit` runs once and no record of the pack remains for the entity
- **AND** the tests that verify this are `TestEntityDeleteExitsAndClearsRecords` and `TestDuplicateDeliveryFiresOnce`

#### Scenario: A message rule's record outlives no entity

- **WHEN** a pack with a message input holds a message rule's record keyed by an entity no entity rule matches, and
  that entity is deleted
- **THEN** the record is deleted
- **AND** the test that verifies this is `TestDeleteClearsMessageRuleRecords`

#### Scenario: A replayed tombstone with no state

- **WHEN** a pack with no message input restarts over a deleted entity none of its rules holds a record for
- **THEN** no listing of the rule-state bucket runs for it
- **AND** the test that verifies this is `TestReplayedTombstoneListsNothing`

### Requirement: A damaged entity is skipped and reported until repaired

A stored value `graph.UnmarshalEntityState` refuses SHALL be reported to the follower as damaged, SHALL evaluate no
rule and SHALL count `reason="damaged"`; other entities SHALL keep being evaluated. A valid write or a delete of the
key SHALL clear it with no restart. Health SHALL be degraded, naming each follower stuck state and the intake-stop
reason, while any holds.

#### Scenario: Damage and repair

- **WHEN** one entity's stored value cannot be decoded and another entity is written
- **THEN** the other entity's rule fires, Health names the damaged entity, and after a valid write of it Health is
  healthy and its rule fires
- **AND** the test that verifies this is `TestDamagedEntitySkippedAndCleared`

### Requirement: A failed read keeps known damage

The processor SHALL hold to this: Completing a terminal read failure advances the delivery watermark while preserving
known damage. Clear damage only on evidence of a higher valid decoded value or a higher delivered tombstone.

#### Scenario: Damage, then an exhausted read

- **WHEN** an entity is damaged, a later delivery's Get is exhausted, and then a valid write or a deletion arrives
- **THEN** Health names the damaged key through the failed read, and clears it only after the valid write or the
  deletion
- **AND** the test that verifies this is `TestFailedReadKeepsDamage`

#### Scenario: A superseded read over newer damage

- **WHEN** an entity is damaged, delivery of a newer corrupt revision is held, and an earlier live put reads that
  revision and finishes as superseded
- **THEN** after the earlier put completes Health still names the damaged key, and only a higher valid decoded
  delivery or a higher delivered tombstone clears it
- **AND** the test that verifies this is `TestFailedReadKeepsDamage`

### Requirement: Each pack publishes its own readiness

The follower SHALL publish the pack's envelope under the `GRAPH_STATUS` key `readiness.RuleKey(pack_id)`
(`rule.<pack_id>`), and the processor SHALL register no readiness gauges.

#### Scenario: Two packs

- **WHEN** two packs with entity rules run in one process
- **THEN** each key reports its own pack's bootstrap, and neither overwrites the other
- **AND** the test that verifies this is `TestReadinessPerPack`

### Requirement: Entity updates can be folded

With `debounce_delay_ms` above 0, live puts of one key SHALL be folded so the key is evaluated once per window over
its current state, and its greatest delivered revision completed; replay entries and deletes SHALL NOT be folded,
and a delete SHALL drop its key's folded put.

#### Scenario: Three quick writes

- **WHEN** an entity is written three times within one window
- **THEN** its rules are evaluated once, over the third write
- **AND** the test that verifies this is `TestDebounceFoldsUpdates`

### Requirement: The entity path is counted

The processor SHALL register `semengine_rule_entity_updates_total{pack_id}` and
`semengine_rule_entity_failures_total{pack_id,reason}`, with reasons `exhausted`, `invalid`, `conflict`, `save`,
`panic`, `damaged` and `notification` set at each site, and count entity firings in `semengine_rule_firings_total`.

#### Scenario: An update that fires

- **WHEN** an entity write fires one rule
- **THEN** the updates counter and that rule's firings counter each rise by one
- **AND** the test that verifies this is `TestEntityMetrics`

### Requirement: A rule's own write is bounded by its cap

The processor SHALL evaluate a rule over a revision its own action wrote, as over any other. A while_true rule with a
firing cap that writes its own entity SHALL stop at that cap.

#### Scenario: A rule writing its own entity

- **WHEN** a while_true rule with the default cap writes its own entity on each firing
- **THEN** its action runs three times and is then skipped at the cap
- **AND** the test that verifies this is `TestOwnWriteStopsAtCap`

### Requirement: One copy of a pack with entity rules

The documentation SHALL state that each running copy of a pack with an entity input evaluates every entity update and
runs its actions, so such a pack runs as one copy.

#### Scenario: The limit is written down

- **WHEN** a reader opens `processor/rule/docs/entity-watching.md`
- **THEN** it states the one-copy limit and why
