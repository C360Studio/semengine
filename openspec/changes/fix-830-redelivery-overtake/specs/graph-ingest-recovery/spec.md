# graph-ingest-recovery Specification

## MODIFIED Requirements

### Requirement: A redelivery within one generation is dropped

Within one generation, an input whose sequence is not newer than the last applied SHALL be dropped as a redelivery and
acknowledged without changing state. An input that carries a generation other than the record's SHALL NOT be dropped
because of the record's sequence. An input SHALL NOT be dropped as a redelivery because a later input of its entity
overtook it after a failed or interrupted application.

#### Scenario: Redelivery within one generation

- **WHEN** an input already applied in the current generation is delivered again
- **THEN** it is acknowledged and the entity state does not change

#### Scenario: A different generation is not dropped by sequence

- **WHEN** an input carries a generation other than the stored record's, at a sequence the record covers
- **THEN** it is not dropped because of the record's sequence

#### Scenario: A failed input is not overtaken

- **WHEN** input N of entity E fails with a retryable error while input N+1 of E, from the same stream, is queued on
  the same lane
- **THEN** N+1 is not applied while N is unsettled; it is negatively acknowledged with a delay of the consumer's
  `AckWait`, logged and counted in `semengine_graph_ingest_inputs_held_total`
- **AND** once N is delivered again and applied, N+1 is applied, and the entity holds the sets of both

#### Scenario: An interrupted input is not overtaken

- **WHEN** the application of input N of entity E is interrupted and N is left unsettled, while input N+1 of E from
  the same stream is queued on the same lane
- **THEN** N+1 is not applied until N is applied or dropped as an actual redelivery

#### Scenario: A failed input on its last delivery

- **WHEN** input N of entity E fails on its last delivery
- **THEN** the server parks N, a later input of E is applied, and N's loss is the recorded park, not a dropped
  redelivery
