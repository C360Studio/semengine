# Delta: rule-processor

## ADDED Requirements

### Requirement: An update whose retries ran out waits

An entity update whose read, rule evaluation or record cleanup failed after its last try SHALL NOT be completed: it
SHALL wait, and the pack SHALL report each waiting key as an unresolved `exhausted` failure to the follower. A later
entry of the key SHALL end a waiting put; a later entry of a key whose delete waits SHALL wait behind that delete.

#### Scenario: A read that fails through an outage

- **WHEN** every read of an entity fails until the failure clears, with no new write of the entity
- **THEN** while it fails Health and the envelope are degraded with one unresolved failure and the revision is not
  indexed; once it clears the rule's `on_enter` runs once, the revision is indexed and both are healthy
- **AND** the test that verifies this is `TestExhaustedReadEvaluatedAgain`

#### Scenario: A later write ends the wait

- **WHEN** an update waits and a later write of the same entity is evaluated
- **THEN** the waiting update runs nothing more and Health and the envelope are healthy
- **AND** the test that verifies this is `TestLaterWriteEndsTheWait`

#### Scenario: A recreate behind a waiting delete

- **WHEN** a saved match's entity is deleted while its rule's lifecycle lookup fails, and is then recreated
- **THEN** the recreated entity enters only after the failure clears, once the delete's `on_exit` ran and its records
  were removed
- **AND** the tests that verify this are `TestExhaustedDeleteEvaluatedAgain` and `TestCleanupOnlyRetry`

### Requirement: Waiting updates get a retry every five seconds

Every five seconds the processor SHALL submit each waiting update to its key's lane, waiting for the lane's capacity,
so a busy lane delays the retry. A retry SHALL run nothing when its update was completed or superseded after it was
queued; one that fails again SHALL wait for a later pass. No retry SHALL start once input has stopped, and `Stop` SHALL
return only after the retry driver has.

#### Scenario: A busy lane, a later write, then a stop

- **WHEN** a retry is queued behind a held lane, a later write of its entity arrives, and `Stop` begins
- **THEN** the queued retry runs nothing, no action runs twice, `Stop` returns, and the next start evaluates what was
  left once
- **AND** the test that verifies this is `TestRetryBehindBusyLaneAndStop`

### Requirement: A retry repeats only what is owed

A retry SHALL evaluate only the rules whose evaluation ran out, or every rule after a failed read of the entity. A
delete whose exits ran and whose record cleanup failed SHALL retry only the cleanup and SHALL evaluate no rule again.

#### Scenario: One rule of a bootstrap update runs out

- **WHEN** two rules hold saved matches at bootstrap and the second's lifecycle lookup fails until the failure clears
- **THEN** each rule's recovery list runs exactly once, and `bootstrap_complete` is reported only after
- **AND** the test that verifies this is `TestExhaustedRuleEvaluatedAgain`

#### Scenario: A cleanup-only retry

- **WHEN** a deleted entity's exits ran, its record cleanup fails with its records kept, the entity is recreated, and
  the cleanup later succeeds
- **THEN** no exit runs twice, the recreated entity enters once after the cleanup, and its new record survives
- **AND** the test that verifies this is `TestCleanupOnlyRetry`

#### Scenario: A retry's read runs out

- **WHEN** one rule attempted its action but its save was refused, another rule's tries ran out, and a later retry's
  reads of the entity all fail
- **THEN** the update still owes only the second rule, and once the failures clear the first rule's action does not
  run again for the same snapshot
- **AND** the test that verifies this is `TestRetryReadKeepsOwedRules`

## MODIFIED Requirements

### Requirement: Bootstrap recovery follows its key

The processor SHALL hold to this: A pending bootstrap recovery follows the key, per rule, to the first evaluable value
of the same incarnation, or ends at its tombstone. A rule whose recovery ran out keeps owing it on the key's later
values; a rule whose recovery ran SHALL NOT run it again. Keep that replay work outstanding until every owed recovery
ran or ended.

#### Scenario: A superseded replay put

- **WHEN** a replayed put is superseded by a newer read before its recovery runs
- **THEN** the recovery runs on the first evaluable value of the same incarnation, or ends at its tombstone, and
  bootstrap completion waits for it
- **AND** the test that verifies this is `TestPutDeleteRecreateOrder`

#### Scenario: A later write while a recovery is owed

- **WHEN** at bootstrap one rule's recovery runs and another's runs out, and a still-matching write arrives before the
  failure clears
- **THEN** once it clears the second rule's recovery runs once in place of its `while_true`, the first rule's
  recovery does not run again, and `bootstrap_complete` is reported only after
- **AND** the test that verifies this is `TestOwedRecoveryFollowsLaterWrite`

#### Scenario: A tombstone while a recovery is owed

- **WHEN** at bootstrap a rule's recovery runs out and the entity is then deleted
- **THEN** the rule's `on_exit` runs once, its recovery never runs, no record remains, and `bootstrap_complete` is
  reported
- **AND** the test that verifies this is `TestOwedRecoveryEndsAtTombstone`

### Requirement: Every entity entry is completed once

Each delivered entry SHALL be completed exactly once: at delivery when its key is refused, or no enabled entity rule
matches it and it is a put or the pack has no message input; else after its work, whatever the outcome. It SHALL be left
incomplete only when input has stopped, the key is still folded at `Stop`, or the update waits after its retries ran
out. The processor SHALL report waiting updates, and no other failure, as unresolved to the follower.

#### Scenario: Unmatched entries and replay

- **WHEN** the store holds entities no rule matches and one a rule matches, and the processor starts
- **THEN** the envelope reports `bootstrap_complete` only after the matching entity's rule has run
- **AND** the tests that verify this are `TestUnmatchedEntryCompletes` and `TestEnvelopeCompletesAfterEvaluation`

### Requirement: A transient failure is retried alone

A rule whose evaluation failed transiently with no action attempted SHALL be evaluated again alone on the same
snapshot: at most three attempts, one then two seconds apart, then counted `exhausted` once and left waiting. No retry
SHALL start once input has stopped. A rule that attempted an action SHALL NOT be evaluated again for that snapshot. A
failure not classified transient SHALL NOT be retried.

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

### Requirement: A failed read keeps known damage

The processor SHALL hold to this: A read whose tries ran out leaves the revision waiting while preserving known damage.
Clear damage only on evidence of a higher valid decoded value or a higher delivered tombstone.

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
