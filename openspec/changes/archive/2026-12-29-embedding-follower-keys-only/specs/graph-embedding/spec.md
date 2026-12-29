# Delta: graph-embedding

## ADDED Requirements

### Requirement: The entity watch carries keys only

graph-embedding's follower SHALL watch `ENTITY_STATES` keys only (`follower.Config` keys-only field). Its `DataFlow`
SHALL count one input for each entity it reads from `ENTITY_STATES` to apply it, with the byte length of the value it
read. Writes the coalescer folds into one apply SHALL count as one read, a repair read SHALL count, and a delete SHALL
count none.

#### Scenario: The watch on the server

- **WHEN** graph-embedding, the only reader of `ENTITY_STATES`, has started and applied an entity
- **THEN** the server lists one consumer on the `ENTITY_STATES` stream, and it delivers headers only
- **AND** the test that verifies this is `TestWatchCarriesKeysOnly` in `processor/graph-embedding`

#### Scenario: A replay counts the stored bytes

- **WHEN** graph-embedding starts over stored entities, one written twice, and the replay is applied
- **THEN** `DataFlow().Messages` is the number of stored entities and `DataFlow().Bytes` the summed lengths of the
  values stored last
- **AND** the test that verifies this is `TestDataFlowCountsReplayedBytes` in `processor/graph-embedding`

#### Scenario: Merged writes and a delete

- **WHEN** two writes of one entity are folded into one apply, and the entity is then deleted
- **THEN** `DataFlow().Messages` rises by one, and `DataFlow().Bytes` by the length of the value read
- **AND** the test that verifies this is `TestDataFlowCountsEachEntityRead` in `processor/graph-embedding`
