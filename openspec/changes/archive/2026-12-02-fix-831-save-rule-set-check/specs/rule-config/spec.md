# rule-config Specification

## MODIFIED Requirements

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
