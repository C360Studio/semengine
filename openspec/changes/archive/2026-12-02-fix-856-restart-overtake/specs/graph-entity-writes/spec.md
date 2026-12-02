# graph-entity-writes Specification

## ADDED Requirements

### Requirement: A late stream input fills only what newer inputs left

For an input the stream lane applies late, each (predicate, source) set SHALL replace the stored set of its key only
when its latest `Timestamp` is strictly newer than the stored set's latest; an equal-time set SHALL leave the stored
set and SHALL NOT be counted as not applied. A late input SHALL NOT change the entity's message type or storage
reference, SHALL NOT create an absent entity or any container entity for it, and SHALL NOT be counted as a stale set
for an equal-time set.

#### Scenario: A set no newer input carried

- **WHEN** a late input carries predicate P from source A, and the stored entity has no statement of P from A
- **THEN** P from A is stored, and the entity's message type stays as it was

#### Scenario: An equal-time set

- **WHEN** a late input carries P from source A at the same timestamp as the stored statements of P from A
- **THEN** the stored statements are kept and nothing is counted as not applied

#### Scenario: An exact redelivery

- **WHEN** a late input is equal to the input that last wrote each of its sets, and the entity has an indexing profile
- **THEN** nothing is written and the entity keeps its revision

#### Scenario: A set a reconcile cleared

- **WHEN** a reconcile cleared P from source A, and an older input carrying P from A is then applied late
- **THEN** P from A is stored again; this is declared

#### Scenario: A storage reference

- **WHEN** a late input carries a storage reference and the stored entity carries another or none
- **THEN** the stored entity's storage reference is kept; this is declared

#### Scenario: A mutation with an older time

- **WHEN** a mutation replaced P from source A with statements at a time before those of an input older than the
  newest applied, and that input is then applied late
- **THEN** the input's statements of P from A replace the mutation's; this is declared

## MODIFIED Requirements

### Requirement: Timestamp orders a replace

On the stream lane, for each (predicate, source) set an arriving message carries, graph-ingest SHALL replace the
stored statements of that predicate from that source only when the latest `Timestamp` in the message's set is not
older than the latest `Timestamp` among those stored statements; equal timestamps SHALL apply in arrival order, except
for a late input's set (keeps stored). A conditional replace SHALL be fenced by
its expected revision, not ordered by `Timestamp`.

#### Scenario: Another source's older statement

- **WHEN** the stored statements of P from source A carry timestamp T, and a message from source B carries P at a time
  before T
- **THEN** source B's statement of P is stored beside source A's, and nothing is counted as not applied

#### Scenario: Equal timestamps

- **WHEN** a message that is not applied late carries P from source A at the same timestamp as the stored statements
  of P from source A
- **THEN** the message's statements replace them

### Requirement: A set not applied is counted

A set not applied SHALL leave its stored statements as they are, the message's other sets SHALL still apply, and each
set not applied SHALL be counted and logged with the entity, predicate and source, except an equal-time set of an input
applied late, which is not counted. The entity's message type and storage reference SHALL take the message's values
only when none of its sets was skipped and the message is not applied late.

#### Scenario: An older arrival

- **WHEN** the stored statements of P from source A carry timestamp T, and a message from source A carries P at a time
  before T together with a newer predicate Q
- **THEN** P keeps its stored statements, Q is applied, and the count of sets not applied rises by one

### Requirement: A message whose every set is skipped writes nothing

A message with at least one set, none of which applies, SHALL write nothing, unless the stored entity has no indexing
profile, which the write then stamps (ADR-054). An input applied late none of whose sets applies is such a message.

#### Scenario: Every set is older

- **WHEN** a stored entity with an indexing profile is at revision R, and a message's every set is older than the
  stored statements of its predicate from its source
- **THEN** nothing is written, the entity stays at revision R, and each set not applied is counted
