# graph-ingest-recovery Specification

## ADDED Requirements

### Requirement: An input older than the newest applied is applied late

Within one generation, an input whose sequence equals the applied-sequence record's SHALL be dropped as a redelivery,
reading and changing nothing, and counted in `semengine_graph_ingest_redeliveries_dropped_total`. An input below the
record's SHALL be applied late, as `graph-entity-writes`' "A late stream input fills only what newer inputs left"
states, SHALL NOT move the record, and SHALL be counted in `semengine_graph_ingest_late_inputs_total`.

#### Scenario: Redelivery of the newest applied input

- **WHEN** the input that last moved the record is delivered again
- **THEN** it is acknowledged without reading the entity, the entity does not change, and it is counted as a dropped
  redelivery

#### Scenario: An older input after a newer one

- **WHEN** input N of an entity carries predicate P, input N+1 of the same entity, stream and generation carries
  predicate Q, and N+1 is applied before N
- **THEN** after both, the entity holds P and Q, and nothing is counted as a dropped redelivery

#### Scenario: A failed input returns after a newer one

- **WHEN** input N fails with a retryable error and is sent back, and input N+1 of the same entity is applied before N
  returns
- **THEN** N is applied late when it returns

#### Scenario: A late input for a deleted entity

- **WHEN** an input below the record arrives after its entity was deleted
- **THEN** it is acknowledged, the entity is not created, and it is counted in
  `semengine_graph_ingest_redeliveries_dropped_total`

#### Scenario: A different generation is not judged by sequence

- **WHEN** an input carries a generation other than the stored record's, at a sequence the record covers
- **THEN** it is neither dropped nor applied late because of the record's sequence

## REMOVED Requirements

### Requirement: A redelivery within one generation is dropped

**Reason**: Only the newest applied input is still dropped; an older input the record covers is applied late, which
keeps the sets a newer input overtook. Both scenarios carry over to "An input older than the newest applied is applied
late".

**Migration**: none; stored formats are unchanged.

## MODIFIED Requirements

### Requirement: Recovery on a file stream is redelivery

On a file-backed input stream, an input that graph-ingest did not acknowledge SHALL be delivered again after a process
or broker restart, and applying it again SHALL leave the entity state equal to the state after one application. An
input delivered after a newer input of its entity was applied SHALL be applied late, not dropped. Where a late
input differs from in-order application is a declared limitation, not a promise.

#### Scenario: Process killed between apply and acknowledgement

- **WHEN** the process running graph-ingest is killed after applying an input and before acknowledging it, and a new
  process starts graph-ingest on the same stream and buckets
- **THEN** the input is delivered again, the entity state equals the state after one application, and no input is lost

#### Scenario: A newer input is applied first after a restart

- **WHEN** the process is killed holding input N of an entity unapplied, input N+1 of the same entity is published,
  and the new process applies N+1 before N is delivered again
- **THEN** N is applied late, and the entity holds every set N carried that N+1 did not

#### Scenario: A fact deleted before the older input returns

- **WHEN** N, held by a killed process, carries P; N+1 applies; a mutation deletes the entity; N+2 creates it again;
  then N is delivered
- **THEN** N is applied late and P is stored, which in-order application would not have kept; this is declared

### Requirement: Settlement order

graph-ingest SHALL acknowledge an input only after its outcome is committed: for a new input, its effect and its
applied-sequence record; for a late input, its late write, with no record write; an input equal to the record needs no
write. It SHALL tell the transport that an input is still in progress while its application outlasts the
acknowledgement wait; the signal starts when the application starts. An input waiting in its lane for half the
acknowledgement wait or more MAY be delivered again.

#### Scenario: Durable record fails

- **WHEN** the entity write succeeds and the write of its applied-sequence record fails
- **THEN** the input is not acknowledged and is delivered again

#### Scenario: Long apply

- **WHEN** an input's application starts before half the consumer's acknowledgement wait has passed since delivery,
  and takes longer than the consumer's acknowledgement wait
- **THEN** the input is not delivered again while it is still being applied

#### Scenario: A long wait before the application starts

- **WHEN** an input waits in its lane for half the acknowledgement wait or longer before its application starts, and is
  delivered again
- **THEN** the second copy is dropped as a redelivery when the first is still the newest input applied to its entity
- **AND** when a newer input of the entity was applied in between, the second copy is applied late, adding only what
  is strictly newer, by statement time, than what is stored

#### Scenario: A late input is acknowledged without a record write

- **WHEN** an input below the applied-sequence record is applied late
- **THEN** it is acknowledged once its late write commits, and the record stays at the newest applied input

### Requirement: A recreated or restored stream can be mistaken for a redelivery

Replay protection SHALL NOT be relied on to tell stream generations apart. An input from a stream that was deleted and
created again, or restored, can carry the generation an older record holds; such an input, at a sequence that record
covers, is applied late, or dropped when its sequence equals the record's, as an input of the same generation is.
These cases are declared limitations, not promises.

#### Scenario: Recreated between the generation read and the consumer's creation

- **WHEN** the input stream is deleted and created again after `Start` reads its generation and before the stream's
  consumer is created (owner ruling, #214 comment 6157056960)
- **THEN** an input at a sequence the older record covers is applied late, or dropped when equal to it
- **AND** a broker restart at that moment, after which a producer creates a memory input stream again, may be such a
  case; that is not measured

#### Scenario: Restored from a backup

- **WHEN** the input stream is restored from a backup (owner ruling, #91 comment 6112550268)
- **THEN** an input at a sequence the older record covers is applied late, or dropped when equal to it

#### Scenario: Stream and consumer created again while disconnected

- **WHEN** the input stream and graph-ingest's durable consumer are both created again while graph-ingest is
  disconnected from the server (owner ruling, #91 comment 6113959050)
- **THEN** an input at a sequence the older record covers is applied late, or dropped when equal to it
