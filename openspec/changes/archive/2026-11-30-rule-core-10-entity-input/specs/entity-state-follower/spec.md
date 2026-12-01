# Delta: entity-state-follower

## ADDED Requirements

### Requirement: An entry says whether it came from the replay

Each `Entry` SHALL carry `Replay bool`, true when the watch delivered it before the end-of-replay marker and false
after, with or without the keys-only field. Plug-ins that do not read it SHALL see no other change.

#### Scenario: Replay then live

- **WHEN** two keys are stored, the follower runs, the end-of-replay marker is observed consumed, and a third key is
  then written
- **THEN** the two stored keys' entries have `Replay` true and the third's false, for a follower with values and for
  a keys-only follower
- **AND** the test that verifies this is `TestEntryMarksReplay`

### Requirement: A completion can keep recorded damage

`Follower.CompleteUnread(key, revision)` SHALL advance the watermark for `revision` and count the completion without
clearing damage recorded for `key`; `Complete` keeps clearing damage below the completed revision.

#### Scenario: An unread completion

- **WHEN** `key` is reported damaged at revision 10 and `CompleteUnread(key, 11)` is called
- **THEN** the watermark covers revision 11 and `Stuck` still names `key`; a later `Complete(key, 12)` clears it
- **AND** the test that verifies this is `TestCompleteUnreadKeepsDamage`
