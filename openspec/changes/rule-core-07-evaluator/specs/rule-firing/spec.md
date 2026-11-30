# rule-firing Specification

## ADDED Requirements

### Requirement: An evaluation runs the list its transition selects

An evaluation of a loaded rule for a key SHALL run on_enter when the rule goes from not matching to matching, on_exit
when it goes from matching to not matching, and while_true when it matches and matched before, and no list otherwise.
At bootstrap, a saved match that still matches SHALL be an entry, running on_recovery when the rule has one, else
on_enter when `rerun_on_recovery` is set, and no list for a rule with neither.

#### Scenario: Enter, stay, exit

- **WHEN** a rule is evaluated matching, matching, then not matching for one key
- **THEN** on_enter, while_true and on_exit run once each, in that order
- **AND** the test that verifies this is `TestEvaluatorTransitions`

#### Scenario: Recovery without opt-in

- **WHEN** a saved matching record is evaluated at bootstrap for a rule with no on_recovery and no `rerun_on_recovery`
- **THEN** no list runs

### Requirement: A replayed revision changes nothing

An evaluation whose revision is above 0 and at or below the saved record's SourceRevision SHALL run no list and leave
the record unchanged.

#### Scenario: A redelivered revision

- **WHEN** revision 7 is evaluated after the record saved revision 7
- **THEN** no action runs and the record is unchanged
- **AND** the test that verifies this is `TestEvaluatorStaleRevision`

### Requirement: Cooldown holds back what a match fires, per rule and entity

Inside a rule's cooldown after it fired for a key, an evaluation for that key SHALL run no on_enter, on_recovery or
while_true action. An entry held back SHALL fire at the first evaluation after the window that still matches. An exit
SHALL never be held back. Another key's window SHALL not hold this key. The window SHALL be read from the stored
record, so a restart or reload inside it does not reopen it.

#### Scenario: Two entities in one window

- **WHEN** a rule with a cooldown fires for entity A and then matches entity B inside A's window
- **THEN** it fires for B
- **AND** the test that verifies this is `TestCooldown`

#### Scenario: A restart inside the window

- **WHEN** a rule fires for a key and a new evaluator over the same bucket evaluates it matching again inside the window
- **THEN** nothing runs
- **AND** the test that verifies this is `TestCooldownSurvivesRestart`

### Requirement: Every-N counts matches per rule and entity

With `fire_every_n_events` N above 1, each matching evaluation for a key SHALL count once in that key's record, and its
list SHALL run only when the count is a multiple of N. An exit SHALL not count and SHALL not be gated.

#### Scenario: N matches give one firing per key

- **WHEN** a rule with N = 3 matches 6 times for key A and 3 times for key B
- **THEN** its list runs twice for A and once for B
- **AND** the test that verifies this is `TestFireEveryN`

### Requirement: No action runs more than its cap

An action's count for a rule, its firing-cap key and a key SHALL rise before the action runs, whether or not it then
fails. An action whose count has reached its cap SHALL not run. A nil `max_iterations` SHALL mean 3 and 0 no cap. A
count SHALL not reset when the rule exits or the process restarts.

#### Scenario: The default cap over five entries

- **WHEN** a rule with one on_enter action and no `max_iterations` enters five times for one key
- **THEN** the action runs three times
- **AND** the test that verifies this is `TestFiringCap`

### Requirement: A capped action is reported

Each skip at the cap SHALL increase `semengine_rule_action_capped_total` for the rule and action type and log a
warning naming rule, cap key, key, count and cap. With triple writes on and a key that is an entity ID, the first skip
for a rule, cap key and entity SHALL add one `rule.action.capped` statement to the entity naming the rule and the cap
key, and later skips SHALL add none. Otherwise no statement SHALL be written and the warning SHALL say why.

#### Scenario: A second rule reacts

- **WHEN** an action is skipped at its cap for entity E and another rule matches `rule.action.capped` on E
- **THEN** the metric rose by one, E holds one such statement, and the other rule's on_enter runs
- **AND** the test that verifies this is `TestCapFactFiresSecondRule`

### Requirement: A failed action does not stop the list

An action whose handler returns an error other than a deny verdict SHALL be reported with its rule, type and error
class, SHALL increase `semengine_rule_action_failures_total` for its type and class, and SHALL not stop later actions.
The evaluation SHALL not run it again.

#### Scenario: The first action fails

- **WHEN** the first of two on_enter actions fails
- **THEN** the second runs, the failure metric rose by one, and the record is saved as entered
- **AND** the test that verifies this is `TestFailedActionContinues`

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

- **WHEN** an action runs and the record's save then fails
- **THEN** the evaluation returns the error, and a later evaluation of the same match runs the action again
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
  rule is evaluated with matching message fields
- **THEN** each publish rule publishes once to `boids.steering` and `predator-cull` moves its boid to `culled`
- **AND** the test that verifies this is `TestSemboidsPackFires`
