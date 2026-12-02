# graph-ingest-recovery Specification

## MODIFIED Requirements

### Requirement: Recovery on a file stream is redelivery

On a file-backed input stream, an input that graph-ingest did not acknowledge SHALL be delivered again after a process
or broker restart, and applying it again SHALL leave the entity state equal to the state after one application. The
order of those deliveries is not promised: an input not yet applied that is delivered after a later input of its
entity, stream and generation was applied is dropped as a redelivery. This is a declared limitation.

#### Scenario: Process killed between apply and acknowledgement

- **WHEN** the process running graph-ingest is killed after applying an input and before acknowledging it, and a new
  process starts graph-ingest on the same stream and buckets
- **THEN** the input is delivered again, the entity state equals the state after one application, and no input is lost

#### Scenario: A later input is delivered first after a restart

- **WHEN** inputs N and N+1 of entity E, from one stream and generation, are both unacknowledged and not applied when
  graph-ingest stops, and after it starts again N+1 is delivered and applied before N is delivered
- **THEN** N is acknowledged without being applied and counted as a dropped redelivery
- **AND** this is a known defect, tracked as #856

### Requirement: A redelivery within one generation is dropped

Within one generation, an input whose sequence is not newer than the last applied SHALL be dropped as a redelivery and
acknowledged without changing state. An input that carries a generation other than the record's SHALL NOT be dropped
because of the record's sequence. While one graph-ingest process runs, an input SHALL NOT be dropped as a redelivery
because a later input of its entity, stream and generation was applied first.

#### Scenario: Redelivery within one generation

- **WHEN** an input already applied in the current generation is delivered again
- **THEN** it is acknowledged and the entity state does not change

#### Scenario: A different generation is not dropped by sequence

- **WHEN** an input carries a generation other than the stored record's, at a sequence the record covers
- **THEN** it is not dropped because of the record's sequence

#### Scenario: A failed input is not overtaken

- **WHEN** input N of entity E fails with a retryable error while inputs N+1 and N+2 of E, from the same stream and
  generation, are queued on the same lane
- **THEN** neither is applied while N is unsettled; each is negatively acknowledged with a requested redelivery delay
  of the consumer's `AckWait`, logged and counted in `semengine_graph_ingest_inputs_held_total`
- **AND** the order in which they are delivered again, and the time until they are applied, are not promised

#### Scenario: A held input keeps its place

- **WHEN** N has been delivered again and applied, N+1 and N+2 are still unsettled, and N+2 is delivered before N+1
- **THEN** N+2 is held again; once N+1 is applied, N+2 is applied, and the entity holds the sets of all three

#### Scenario: Every send-back path holds the inputs behind it

- **WHEN** input N of entity E is sent back without being acknowledged because its guard read failed, its entity
  write failed with a retryable error, its applied-sequence stamp failed after the write, its application was
  interrupted, or the lane recovered a panic, while input N+1 of E from the same stream and generation is queued on
  the same lane
- **THEN** N+1 is not applied until N is applied, dropped as an actual redelivery, or terminated

#### Scenario: An input sent back on its last delivery

- **WHEN** input N of entity E is sent back unapplied on its last delivery (`MaxDeliver`)
- **THEN** later inputs of E are no longer held behind N, the server delivers N no more, and N's outcome is the
  server's max-deliveries advisory, which the `MAX_DELIVERY_EVENTS` stream records, not a dropped redelivery

#### Scenario: A held input is parked after its last delivery

- **WHEN** input N+1 of entity E is held behind N on each of its deliveries, up to its last (`MaxDeliver`, 3 by
  default)
- **THEN** N+1 is parked, recorded as N is, although it never failed itself; it is not dropped as a redelivery

#### Scenario: An input that never returns

- **WHEN** input N of entity E is sent back unapplied and never delivered to the process again, because the stream's
  limits removed it or its last delivery never reached the process
- **THEN** every later input of E from that stream and generation is held, counted, and parked on its last delivery,
  until the process restarts; this is a declared limitation, repaired by restarting the process
