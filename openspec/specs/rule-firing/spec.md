# rule-firing Specification

## Purpose
`processor/rule` evaluates a loaded rule for one entity: it picks the action list the rule's transition selects,
gates each run by cooldown, every-N counting, the action's `when` guard and its iteration cap, runs the actions, and
saves the rule's stored record once afterwards. These requirements say which list runs, what each gate holds back,
and what a failed action or a failed save leaves behind.

## Requirements

### Requirement: An evaluation runs the list its transition selects

An evaluation of a loaded rule for a key SHALL run on_enter when the rule goes from not matching to matching, on_exit
when it goes from matching to not matching, while_true when it matches and matched before, and no list otherwise. At
bootstrap, a saved match that still matches SHALL run on_recovery if the rule has one, else on_enter if
`rerun_on_recovery` is set, else be evaluated as live. An evaluation that fails before any action runs SHALL change
nothing and report that no action ran.

#### Scenario: Enter, stay, exit

- **WHEN** a rule is evaluated matching, matching, then not matching for one key
- **THEN** on_enter, while_true and on_exit run once each, in that order
- **AND** the test that verifies this is `TestEvaluatorTransitions`

#### Scenario: Recovery without opt-in

- **WHEN** a saved matching record is evaluated at bootstrap for a rule with no on_recovery and no `rerun_on_recovery`
- **THEN** at the saved revision no list runs, and at a newer revision while_true runs, as it would live

#### Scenario: A failed lookup at bootstrap

- **WHEN** the lifecycle lookup fails transiently on an admitted snapshot of a saved match, and that rule alone is
  evaluated again on the same snapshot
- **THEN** the first evaluation runs and saves nothing and says no action ran, and the second runs on_recovery once
- **AND** the test that verifies this is `TestEvaluatorLifecycleLookup`

### Requirement: A replayed revision changes nothing

An evaluation whose revision is above 0 and below the saved record's `SourceRevision` SHALL run no list and leave the
record unchanged. One at the saved revision SHALL do the same unless it has bootstrap set, the saved record says
matching, the rule still matches and the rule opted in to recovery; that one SHALL run recovery. Bootstrap set means its
caller admitted the snapshot; limiting admissions to one per key and pass is the caller's.

#### Scenario: A redelivered revision

- **WHEN** revision 7 is delivered live after the record saved revision 7
- **THEN** no action runs and the record is unchanged
- **AND** the test that verifies this is `TestEvaluatorStaleRevision`

#### Scenario: Controls for recovery at the saved revision

- **WHEN** a rule with on_recovery saved a match at revision 7, and revision 7 is delivered live, and revision 6 is
  evaluated as a bootstrap snapshot
- **THEN** neither runs a list
- **AND** the test that verifies this is `TestRecoveryNotHeld`

### Requirement: The gates run in one order

The fire function SHALL apply cooldown, then every-N, then each action's `when`, then its cap. A call held by cooldown
SHALL change no firing state. With N above 1, every-N SHALL count each entry and while_true call and run its list only
on a multiple of N; with N at 0 or 1 it SHALL count nothing. Exits and recovery SHALL be neither held nor counted, and
cron calls SHALL have no cap. `FiredAt` SHALL become the call's time when a call
other than an exit attempted an action.

#### Scenario: Held inside the window

- **WHEN** a rule with a cooldown and N = 2 is fired inside its window for an entry, a while_true, a recovery and an
  exit
- **THEN** the entry and the while_true run nothing and leave the count as it was, and the recovery and the exit run
  their lists without counting
- **AND** the test that verifies this is `TestFireGates`

#### Scenario: Stamps and the cron cap

- **WHEN** an exit list runs an action, and a cron call runs an action that has already run three times
- **THEN** the exit leaves `FiredAt` as it was, and the cron action runs and sets `FiredAt`

### Requirement: A gated entry waits for a later evaluation

A call held by cooldown SHALL save nothing. When every-N stops an entry, the evaluation SHALL leave the record's match,
transition, iteration and previous values as they were, and save its last check, its revision and its firing state, so
the next matching evaluation is an entry again. Nothing SHALL evaluate a key because its window ended.

#### Scenario: Every Nth match in a row enters

- **WHEN** a rule with N = 3 and only on_enter matches three times for a key that has not entered
- **THEN** on_enter runs once, on the third, and the record says matching only after it
- **AND** the test that verifies this is `TestFireEveryN`

#### Scenario: The count carries across an exit

- **WHEN** a rule with N = 3 enters on its third match, matches twice more, exits, and matches again
- **THEN** on_enter runs on that first match after the exit

#### Scenario: Keys count apart

- **WHEN** the same rule matches three times for key A and twice for key B
- **THEN** on_enter runs for A and not for B

### Requirement: Cooldown holds back entries per rule and entity

Inside a rule's cooldown after it fired for a key, an evaluation for that key SHALL run no on_enter or while_true
action. An exit and a recovery SHALL never be held. Another key's window SHALL not hold this key. The window SHALL be
read from the stored record, so a restart or reload inside it does not reopen it.

#### Scenario: Two entities in one window

- **WHEN** a rule with a cooldown fires for entity A and then matches entity B inside A's window
- **THEN** it fires for B
- **AND** the test that verifies this is `TestCooldown`

#### Scenario: A held entry fires after the window

- **WHEN** a rule fires for a key, exits, and enters again inside the window, and is evaluated matching after it
- **THEN** on_exit ran, the second entry ran no action inside the window, and on_enter runs at the evaluation after it

#### Scenario: A replay after the window

- **WHEN** an entry at revision 4 is held inside the window and revision 4 is evaluated again after it
- **THEN** on_enter runs at the second evaluation

#### Scenario: A held entry across a restart

- **WHEN** a rule with a cooldown fires on_enter for a key at revision 7 and exits at revision 8, and after a restart a
  new evaluator over the same bucket evaluates revision 9 matching inside the window, and again after the window
- **THEN** nothing runs inside the window, and on_enter runs after it
- **AND** the test that verifies this is `TestCooldownSurvivesRestart`

#### Scenario: Recovery inside the window

- **WHEN** a rule with on_recovery saved a match for a key at revision 7, and after a restart inside its window the
  admitted bootstrap snapshot of the unchanged entity, revision 7, is evaluated
- **THEN** on_recovery runs once
- **AND** the test that verifies this is `TestRecoveryNotHeld`

### Requirement: No action runs more than its cap

An action's count for a rule, its firing-cap key and a key SHALL rise before the action runs, whether or not it then
fails. An action whose count has reached its cap SHALL not run. A nil `max_iterations` SHALL mean 3 and 0 no cap. A
count SHALL not reset when the rule exits or the process restarts. The cap SHALL bound the attempts the saved record
counts: an attempt whose save is lost, to a crash or a failed save, can run again.

#### Scenario: The default cap over five entries

- **WHEN** a rule with one on_enter action and no `max_iterations` enters five times for one key
- **THEN** the action runs three times
- **AND** the test that verifies this is `TestFiringCap`

#### Scenario: A lost save

- **WHEN** a cap of 3 has two attempts saved and the save after the third attempt fails
- **THEN** a later evaluation of the same match runs the action again
- **AND** the test that verifies this is `TestEvaluatorSaveFailure`

### Requirement: A capped action is reported

Each skip at the cap SHALL increase `semengine_rule_action_capped_total` and log a warning naming rule, cap key, key,
count and cap. With triple writes on and an entity-ID key, the first skip per rule, cap key and entity SHALL add one
`rule.action.capped` statement, which the `vocabulary` package declares; later skips add none, and otherwise the
warning says why. A failed write SHALL be logged, counted as `cap_fact` and retried at the next skip.

#### Scenario: A second rule reacts

- **WHEN** an action is skipped at its cap for entity E and another rule matches `rule.action.capped` on E
- **THEN** the metric rose by one, E holds one such statement, and the other rule's on_enter runs
- **AND** the test that verifies this is `TestCapFactFiresSecondRule`

#### Scenario: Later skips add nothing

- **WHEN** the same action is skipped three more times for E, across a restart
- **THEN** the metric rose by three and E still holds one such statement
- **AND** the test that verifies this is `TestCapReported`

#### Scenario: The predicate is declared with no call

- **WHEN** a program imports `processor/rule` and declares no predicate
- **THEN** `vocabulary.RequireDeclaredPredicate("rule.action.capped")` returns nil
- **AND** the test that verifies this is `TestCapPredicateDeclared`

#### Scenario: An undeclared predicate

- **WHEN** the triple writer refuses the statement, as it refuses any predicate the vocabulary does not declare,
  and an action is skipped at its cap twice for E
- **THEN** each skip logs the refused write and increases `semengine_rule_action_failures_total` for `cap_fact`
- **AND** the test that verifies this is `TestCapReported`

### Requirement: A failed action does not stop the list

An action whose handler returns an error other than a deny verdict, or whose `when` cannot be evaluated, SHALL be
logged with its rule, type and error class, SHALL increase `semengine_rule_action_failures_total` for its type and
class, and SHALL not stop later actions. The evaluation SHALL not run it again. An absent required field in a `when`
SHALL be no match, not a failure.

#### Scenario: The first action fails

- **WHEN** the first of two on_enter actions fails
- **THEN** the second runs, the failure metric rose by one, and the record is saved as entered
- **AND** the test that verifies this is `TestFailedActionContinues`

#### Scenario: A guard that cannot be evaluated

- **WHEN** an action's `when` applies `length_eq` with a value that is not a number, such as `"abc"`
- **THEN** the action does not run, the failure metric rose by one, and the next action runs
- **AND** the test that verifies this is `TestWhenErrorIsFailure`

### Requirement: A deny verdict stops the list

When an action's error holds a `*DenyVerdict`, no later action of that list SHALL run, no failure SHALL be counted,
and the record SHALL be saved.

#### Scenario: Deny in the middle

- **WHEN** a list holds `a`, an action that denies, and `c`
- **THEN** `a` and the deny run, `c` does not, and the evaluation returns no error
- **AND** the test that verifies this is `TestDenyStopsList`

### Requirement: The record is saved after the actions

An evaluation SHALL save the record once, after its list ran, under a bounded context not ended by the caller's
cancellation. A failed save SHALL be returned to the caller, so that a later evaluation can fire again.

#### Scenario: A save that fails

- **WHEN** an action deletes the state bucket, the save then fails, and the bucket is created again
- **THEN** the evaluation returned the error, and a later evaluation of the same match runs the action again
- **AND** the test that verifies this is `TestEvaluatorSaveFailure`

#### Scenario: Cancelled during an action

- **WHEN** the caller's context is cancelled while an action runs
- **THEN** the record is saved
- **AND** the test that verifies this is `TestEvaluatorSavesWhenCancelled`

### Requirement: A pack of built-in actions fires with no product handler

A rule pack using only built-in action types SHALL load with a handler set holding no product handler and fire each
rule's actions.

#### Scenario: semboids' zone-steering pack

- **WHEN** `testdata/semboids-zone-steering/*.json` is loaded with no product handler and lifecycle actions on, and each
  of its seven rules is evaluated with matching message fields
- **THEN** each of the six publish rules publishes once to `boids.steering`, and `predator-cull` moves its boid to
  `culled`
- **AND** the test that verifies this is `TestSemboidsPackFires`

### Requirement: An entry arms its deadline before its actions

When a rule with a deadline records an entity's entry, the processor SHALL publish one schedule whose body carries the
entering entity revision and the unrounded due time, before any entry action runs. Only the time sent to the server
SHALL be rounded up to a whole second. A failed publish SHALL run no action and save nothing, as a transient failure.
No timer SHALL be deleted to cancel a deadline.

#### Scenario: A failed arm

- **WHEN** publishing an entry's timer fails
- **THEN** no `on_enter` action runs and no record is saved
- **AND** the test that verifies this is `TestDeadlineArmFailure`

### Requirement: A deadline runs once while the entry still holds

For a firing that passes the rule-processor eligibility and revision checks, the processor SHALL run the selected rule's
`on_deadline` list and then save the record with its pending deadline cleared. A duplicate delivered after that save
SHALL settle stale. A delivery waiting for entity catch-up SHALL leave the pending deadline intact.

#### Scenario: The condition holds

- **WHEN** an entity enters a rule with `deadline` `1s` and still matches when the timer fires
- **THEN** `on_deadline` runs once and the record has no pending deadline
- **AND** the test that verifies this is `TestDeadlineFires`

#### Scenario: Leaving cancels and entering again starts fresh

- **WHEN** the entity exits before the due time and enters again, and the first entry's firing is injected
- **THEN** the injected firing runs nothing and is counted stale, and `on_deadline` runs once, at the second entry's
  due time
- **AND** the test that verifies this is `TestDeadlineReentry`

#### Scenario: Re-entry with the same due time

- **WHEN** an entity re-enters with a due time equal to its prior entry's, and the prior entry's firing is delivered
  first
- **THEN** that firing runs nothing and the new entry stays pending
- **AND** the test that verifies this is `TestDeadlineHistories`

#### Scenario: A second copy of a firing

- **WHEN** a firing that ran `on_deadline` is delivered again
- **THEN** nothing runs and it is counted stale
- **AND** the test that verifies this is `TestDeadlineDuplicateFiring`

#### Scenario: Histories against a reference model

- **WHEN** generated histories of writes, recoveries, firings and duplicate firings run
- **THEN** for an eligible rule and successful reads, the observed outcome agrees with the reference model: a missing or
  nonmatching record or pending-pair mismatch is stale, an otherwise current firing waits while the entity revision is
  ahead, and a caught-up current firing runs once
- **AND** the test that verifies this is `TestDeadlineHistories`

### Requirement: The deadline list has the exit's gates

`on_deadline` SHALL pass no cooldown or every-N gate and SHALL NOT set `FiredAt`; each action's `when` and firing cap
SHALL apply.

#### Scenario: A capped deadline action

- **WHEN** an `on_deadline` action with `max_iterations` 1 has run once for an entity, and the entity's next deadline
  fires
- **THEN** that action is skipped at its cap and `FiredAt` is unchanged
- **AND** the test that verifies this is `TestDeadlineRecordStep`
