# graph-entity-writes Specification

## ADDED Requirements

### Requirement: A late stream input fills only what newer inputs left

For an input the stream lane applies late, each (predicate, source) set SHALL replace the stored set of its key only
when its latest `Timestamp` is strictly newer than the stored set's latest; an equal-time set SHALL leave the stored
set and SHALL NOT be counted as not applied. A late input SHALL NOT change the entity's message type or storage
reference, SHALL NOT create an absent entity, and SHALL write nothing when none of its sets applies.

#### Scenario: A set no newer input carried

- **WHEN** a late input carries predicate P from source A, and the stored entity has no statement of P from A
- **THEN** P from A is stored, and the entity's message type stays as it was

#### Scenario: An equal-time set

- **WHEN** a late input carries P from source A at the same timestamp as the stored statements of P from A
- **THEN** the stored statements are kept and nothing is counted as not applied

#### Scenario: An exact redelivery

- **WHEN** a late input is equal to the input that last wrote each of its sets
- **THEN** nothing is written and the entity keeps its revision
