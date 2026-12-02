# Delta: rule-processor

## ADDED Requirements

### Requirement: An update whose retries ran out waits and is evaluated again

An entity update whose read, rule evaluation or record cleanup failed after its last try SHALL NOT be completed. It
SHALL wait and be evaluated again every five seconds, only its failed rules or every rule after a failed read, until it
completes, a later entry of its key completes, or input stops; a later entry of a key whose delete waits SHALL wait
behind it. While any update waits, the pack SHALL report each as an
unresolved `exhausted` failure to the follower.

#### Scenario: A read that fails through an outage

- **WHEN** every read of an entity fails until the failure clears, with no new write of the entity
- **THEN** while it fails Health is degraded naming one unresolved failure and the revision is not indexed; once it
  clears the rule's `on_enter` runs once, the revision is indexed and Health is healthy
- **AND** the test that verifies this is `TestExhaustedReadEvaluatedAgain`

#### Scenario: One rule of a bootstrap update runs out

- **WHEN** two rules hold saved matches at bootstrap and the second's lifecycle lookup fails until the failure clears
- **THEN** each rule's recovery list runs exactly once
- **AND** the test that verifies this is `TestExhaustedRuleEvaluatedAgain`

#### Scenario: A delete runs out

- **WHEN** a saved match's entity is deleted and its rule's lifecycle lookup fails until the failure clears
- **THEN** `on_exit` runs once afterwards and no record of the pack remains for the entity
- **AND** the test that verifies this is `TestExhaustedDeleteEvaluatedAgain`

#### Scenario: A later write ends the wait

- **WHEN** an update waits and a later write of the same entity is evaluated
- **THEN** the waiting update is not evaluated again and Health is healthy
- **AND** the test that verifies this is `TestLaterWriteEndsTheWait`

#### Scenario: A recreate behind a waiting delete

- **WHEN** a saved match's entity is deleted while its rule's lifecycle lookup fails, and is then recreated
- **THEN** the recreated entity enters only after the failure clears, once the delete's `on_exit` ran and its records
  were removed
- **AND** the test that verifies this is `TestRecreateWaitsForWaitingDelete`

## MODIFIED Requirements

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
