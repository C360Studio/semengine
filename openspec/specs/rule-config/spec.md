# rule-config Specification

## Purpose

The rule config manager lets a running rule processor change its rules. It overlays the rules stored under
`rules.<id>` in the configuration bucket on the processor's file and inline rules, applies that set before the processor
starts, applies later changes from the bucket's watch, and checks each rule before writing it.

## Requirements

### Requirement: Stored rules overlay file rules

The config manager SHALL build each candidate from the processor's file and inline rules, each replaced by the stored
rule under `rules.<id>` with the same ID, followed by the stored rules with new IDs in ID order. It SHALL write nothing
to the bucket at startup. Deleting an override SHALL expose the file rule; deleting a stored-only rule SHALL remove it.

#### Scenario: Override, add and revert

- **WHEN** the bucket holds `rules.a` (a file rule's ID, edited) and `rules.b` (a new ID), and `rules.a` is then deleted
- **THEN** the processor runs the stored `a` and `b`, then the file's `a` and the stored `b`
- **AND** the test that verifies this is `TestConfigManagerAppliesStoredRules`

### Requirement: Start binds exactly one pack

`Start` SHALL refuse a nil context and any selection other than exactly one processor, naming the packs, and SHALL run
once. Its worker SHALL run on a context only `Stop` ends.

#### Scenario: Two processors

- **WHEN** `Start` is given two rule processors
- **THEN** it fails naming both packs, and nothing is applied
- **AND** the test that verifies this is `TestConfigManagerRefusesAmbiguousSelection`

### Requirement: The initial set is applied before the processor starts

`Start` SHALL call `family.WaitInitial` under its context, then build the candidate from the latest bytes per member,
decoding each with `DecodeDefinition` and refusing an entry whose rule ID is not its member name, and apply it before
the processor starts. A refused candidate SHALL fail `Start` with its cause and identify the offending member when the
failure is attributable to one. A failed `WaitInitial` SHALL fail `Start` with the wait error before any initial apply.

#### Scenario: An invalid stored member fails Start

- **WHEN** the bucket holds a rule with an unknown action type and `Start` is called before the processor starts
- **THEN** `Start` fails naming the member, and the processor's set is its file rules
- **AND** the test that verifies this is `TestConfigManagerRefusedInitialSet`

### Requirement: Live changes come from the family watch

After the initial set, the family's handler SHALL only record each delivered member's latest bytes or deletion and
signal the worker. The worker SHALL build, count and apply the whole candidate from those bytes, with no read of the
bucket. A refused candidate SHALL be logged naming the member and cause and leave the last accepted set active; the next
change SHALL retry the current desired set, any still-invalid member included.

#### Scenario: A live change

- **WHEN** a rule is put under `rules.<id>` while the processor runs
- **THEN** the processor's live set comes to hold it, and the next matching message runs its actions
- **AND** the test that verifies this is `TestConfigManagerLiveChange`

#### Scenario: Correcting one of two invalid members

- **WHEN** two stored members are invalid, one is corrected, then the other
- **THEN** the first correction is refused for the remaining invalid member, and the second is applied with both
- **AND** the test that verifies this is `TestConfigManagerInvalidMemberRetried`

### Requirement: Writes validate the submitted rule

`SaveRule(ctx, id, def)` SHALL refuse before `Start`, refuse an `id` that is not `def.ID`, and check `def` with the
processor's set check before writing, refusing it naming the rule. `DeleteRule` SHALL remove the named override.
Success SHALL mean stored; the switch follows through the watch. `GetRule` and `ListRules` SHALL return the file rules
overlaid with the stored ones, as a pointer and an ID-keyed map, or an error naming a member whose bytes do not decode.

#### Scenario: A rule the processor would refuse

- **WHEN** `SaveRule` is given a rule with an unknown action type, or an `id` other than its `def.ID`
- **THEN** it fails naming the rule, and nothing is written
- **AND** the test that verifies this is `TestSaveRuleChecksTheDefinition`

#### Scenario: A rule no input of the pack feeds

- **WHEN** the pack's only input is a `jetstream` port and `SaveRule` is given an enabled rule with an `entity.pattern`
- **THEN** it fails naming the rule, and nothing is written, as the set check the processor runs on a switch and at
  `Start` refuses the same rule
- **AND** the test that verifies this is `TestSaveRuleRefusesARuleNoInputFeeds`

### Requirement: Stop ends the worker

`Stop` SHALL refuse a nil context, end the worker's context and wait for the worker under its context; if that context
ends first it SHALL return its error and a later `Stop` SHALL wait again.

#### Scenario: The lifecycle suite

- **WHEN** the lifecycle suite runs against the config manager
- **THEN** every case passes
- **AND** the test that verifies this is `TestConfigManagerLifecycleSuite`
