# rule-firing Specification

## ADDED Requirements

### Requirement: An evaluation runs the list its transition selects

An evaluation of a loaded rule for a key SHALL run on_enter when the rule goes from not matching to matching, on_exit
when it goes from matching to not matching, while_true when it matches and matched before, and no list otherwise. At
bootstrap, a saved match that still matches SHALL run on_recovery when the rule has one, else on_enter when
`rerun_on_recovery` is set, else nothing.

#### Scenario: Enter, stay, exit

- **WHEN** a rule is evaluated matching, matching, then not matching for one key
- **THEN** on_enter, while_true and on_exit run once each, in that order
- **AND** the test that verifies this is `TestEvaluatorTransitions`

#### Scenario: Recovery without opt-in

- **WHEN** a saved matching record is evaluated at bootstrap for a rule with no on_recovery and no `rerun_on_recovery`
- **THEN** no list runs

### Requirement: A replayed revision changes nothing

An evaluation whose revision is above 0 and at or below the saved record's `SourceRevision` SHALL run no list and leave
the record unchanged.

#### Scenario: A redelivered revision

- **WHEN** revision 7 is evaluated after the record saved revision 7
- **THEN** no action runs and the record is unchanged
- **AND** the test that verifies this is `TestEvaluatorStaleRevision`

### Requirement: The gates run in one order

The fire function SHALL apply cooldown, then every-N, then each action's `when`, then its cap. A call held by cooldown
SHALL change no firing state. Every-N SHALL count a call and run its list only on a multiple of N. Exits and recovery
SHALL be neither held nor counted, and cron calls SHALL have no cap. `FiredAt` SHALL become the call's time when a call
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

### Requirement: A gated entry waits for the next match

When a gate stops an entry, the evaluation SHALL leave the record's match, transition, iteration and previous values
as they were, and save its last check, its revision and its firing state, so the next matching evaluation is an entry
again. Nothing SHALL evaluate a key because its window ended.

#### Scenario: Every Nth match in a row enters

- **WHEN** a rule with N = 3 and only on_enter matches three times for a key that has not entered
- **THEN** on_enter runs once, on the third, and the record says matching only after it
- **AND** the test that verifies this is `TestFireEveryN`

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

#### Scenario: A restart inside the window

- **WHEN** a rule fires for a key and a new evaluator over the same bucket evaluates it matching inside the window
- **THEN** nothing runs
- **AND** the test that verifies this is `TestCooldownSurvivesRestart`

#### Scenario: Recovery inside the window

- **WHEN** a rule with on_recovery fired for a key and is evaluated at bootstrap, still matching, inside its window
- **THEN** on_recovery runs
- **AND** the test that verifies this is `TestRecoveryNotHeld`

### Requirement: No action runs more than its cap

An action's count for a rule, its firing-cap key and a key SHALL rise before the action runs, whether or not it then
fails. An action whose count has reached its cap SHALL not run. A nil `max_iterations` SHALL mean 3 and 0 no cap. A
count SHALL not reset when the rule exits or the process restarts.

#### Scenario: The default cap over five entries

- **WHEN** a rule with one on_enter action and no `max_iterations` enters five times for one key
- **THEN** the action runs three times
- **AND** the test that verifies this is `TestFiringCap`

### Requirement: A capped action is reported

Each skip at the cap SHALL increase `semengine_rule_action_capped_total` and log a warning naming rule, cap key and
key. With triple writes on and a key that is an entity ID, the first skip for a rule, cap key and entity SHALL add one
`rule.action.capped` statement naming the rule and cap key, and later skips SHALL add none; otherwise the warning SHALL
say why none was written.

#### Scenario: A second rule reacts

- **WHEN** an action is skipped at its cap for entity E and another rule matches `rule.action.capped` on E
- **THEN** the metric rose by one, E holds one such statement, and the other rule's on_enter runs
- **AND** the test that verifies this is `TestCapFactFiresSecondRule`

#### Scenario: Later skips add nothing

- **WHEN** the same action is skipped three more times for E, across a restart
- **THEN** the metric rose by three and E still holds one such statement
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

- **WHEN** an action's `when` compares a text field with `gt`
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
