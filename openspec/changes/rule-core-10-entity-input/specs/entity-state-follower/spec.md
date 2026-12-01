# Delta: entity-state-follower

## ADDED Requirements

### Requirement: An entry says whether it came from the replay

Each `Entry` SHALL carry a field that is true when the watch delivered it before the end-of-replay marker and false
after, with or without the keys-only field. Plug-ins that do not read it SHALL see no other change.

#### Scenario: Replay then live

- **WHEN** two keys are stored, the follower runs, and a third key is then written
- **THEN** the two stored keys' entries are marked as replay and the third's is not, for a follower with values and
  for a keys-only follower
- **AND** the test that verifies this is `TestEntryMarksReplay`
