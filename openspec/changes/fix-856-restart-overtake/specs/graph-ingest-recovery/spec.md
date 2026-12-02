# graph-ingest-recovery Specification

## ADDED Requirements

### Requirement: An input older than the newest applied is applied late

Within one generation, an input whose sequence is not newer than the last applied SHALL be applied late, as
`graph-entity-writes`' "A late stream input fills only what newer inputs left" states, and never dropped for its
sequence alone. It SHALL NOT move the applied-sequence record and SHALL be counted in
`semengine_graph_ingest_late_inputs_total`. An input of another generation SHALL NOT be late because of the record's
sequence.

#### Scenario: Redelivery within one generation

- **WHEN** an input already applied in the current generation is delivered again
- **THEN** it is acknowledged and the entity's statements do not change

#### Scenario: An older input after a newer one

- **WHEN** input N of an entity carries predicate P, input N+1 of the same entity, stream and generation carries
  predicate Q, and N+1 is applied before N
- **THEN** after both, the entity holds P and Q, and nothing is counted as a dropped redelivery

#### Scenario: A late input for a deleted entity

- **WHEN** an input the record covers arrives after its entity was deleted
- **THEN** it is acknowledged, the entity is not created, and it is counted in
  `semengine_graph_ingest_redeliveries_dropped_total`

#### Scenario: A different generation is not late by sequence

- **WHEN** an input carries a generation other than the stored record's, at a sequence the record covers
- **THEN** it is not treated as late because of the record's sequence

## REMOVED Requirements

### Requirement: A redelivery within one generation is dropped

**Reason**: An input the record covers is no longer dropped; it is applied late, which leaves an exact redelivery
unchanged and keeps the sets of an older input that a newer one overtook. Both scenarios carry over to "An input older
than the newest applied is applied late".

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

### Requirement: A recreated or restored stream can be mistaken for a redelivery

Replay protection SHALL NOT be relied on to tell stream generations apart. An input from a stream that was deleted and
created again, or restored, can carry the generation an older record holds; such an input, at a sequence that record
covers, is applied late, as an older input of the same generation is. These cases are declared limitations, not
promises.

#### Scenario: Recreated between the generation read and the consumer's creation

- **WHEN** the input stream is deleted and created again after `Start` reads its generation and before the stream's
  consumer is created (owner ruling, #214 comment 6157056960)
- **THEN** an input at a sequence the older record covers is applied late
- **AND** a broker restart at that moment, after which a producer creates a memory input stream again, may be such a
  case; that is not measured

#### Scenario: Restored from a backup

- **WHEN** the input stream is restored from a backup (owner ruling, #91 comment 6112550268)
- **THEN** an input at a sequence the older record covers is applied late

#### Scenario: Stream and consumer created again while disconnected

- **WHEN** the input stream and graph-ingest's durable consumer are both created again while graph-ingest is
  disconnected from the server (owner ruling, #91 comment 6113959050)
- **THEN** an input at a sequence the older record covers is applied late
