# Delta: rule-config

## ADDED Requirements

### Requirement: Stored rules override file rules

The config manager SHALL apply to its processor the processor's file and inline rules, each replaced by the stored
rule under `rules.<id>` with the same ID, followed by the stored rules with new IDs in ID order. It SHALL write nothing
to the bucket at startup.

#### Scenario: Override, add and revert

- **WHEN** the bucket holds `rules.a` (a file rule's ID, edited) and `rules.b` (a new ID), and `rules.a` is then deleted
- **THEN** the processor runs the stored `a` and `b`, then the file's `a` and the stored `b`
- **AND** the test that verifies this is `TestConfigManagerAppliesStoredRules`

### Requirement: Start applies the stored rules before the processor starts

`Start` SHALL refuse a nil context and a nil processor, and SHALL run once. Under its context it SHALL list the family
once, decode each entry with `DecodeDefinition` (source `rules.<id>`), refuse an entry whose rule ID is not its member
name, and apply the set; a failed read or a refused set SHALL fail `Start` naming the rule and cause. Its loop SHALL
run on a context only `Stop` ends.

#### Scenario: A refused stored set fails Start

- **WHEN** the bucket holds a rule with an unknown action type and `Start` is called
- **THEN** `Start` fails naming the rule, and the processor's set is its file rules
- **AND** the test that verifies this is `TestConfigManagerRefusedSet`

### Requirement: A stored change is applied without listing the family

After `Start`, the config manager SHALL read each changed member by name, treat an absent one as deleted, and apply
the resulting set. It SHALL not list the family after `Start`. A refused set SHALL be logged naming the rule and leave
the live set; the next change SHALL try again. A failed read SHALL keep the name pending, be logged, and be read again
after one second or at the next change.

#### Scenario: A live change

- **WHEN** a rule is put under `rules.<id>` while the processor runs
- **THEN** the processor's live set comes to hold it, and the next matching message runs its actions
- **AND** the test that verifies this is `TestConfigManagerLiveChange`

#### Scenario: A read fails, then succeeds

- **WHEN** the read of a changed member fails once
- **THEN** the change is applied after the retry, with no further change to the bucket
- **AND** the test that verifies this is `TestConfigManagerReadRetry`

### Requirement: Writes are checked before they are stored

`SaveRule` and `DeleteRule` SHALL refuse before `Start`, and SHALL refuse a change whose resulting set the processor
would refuse, naming the rule, before writing. Success SHALL mean stored; the processor applies the change through the
watch. `GetRule` and `ListRules` SHALL return the stored rules over the processor's file rules.

#### Scenario: A rule the processor would refuse

- **WHEN** `SaveRule` is given a rule with an unknown action type
- **THEN** it fails naming the rule, and nothing is written
- **AND** the test that verifies this is `TestSaveRuleRefusesWhatApplyWould`

### Requirement: Stop ends the loop

`Stop` SHALL refuse a nil context, end the loop's context and wait for the loop under its context; if that context
ends first it SHALL return its error and a later `Stop` SHALL wait again.

#### Scenario: The lifecycle suite

- **WHEN** the lifecycle suite runs against the config manager
- **THEN** every case passes
- **AND** the test that verifies this is `TestConfigManagerLifecycleSuite`
