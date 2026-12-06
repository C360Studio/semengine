# graph-entity-writes Specification

## Purpose
graph-ingest (`processor/graph-ingest`) stores each graph entity as one entry in a key-value bucket, as a set of
statements (subject, predicate, object, with the source that asserted it and a timestamp). This capability states
how it changes a stored entity: one write path whatever lane the change arrives on (a stream message, a mutation
request, or a call inside graph-ingest); one rule per write mode (create, replace, conditional replace, append,
delete); the source and timestamp every statement must carry; how timestamps order replaces on the stream lane;
which stored values it refuses to change; that the bucket's revision is the only concurrency fence; and, with
hierarchy inference enabled, that a new entity is stored with its hierarchy statements or not at all.

## Requirements

### Requirement: One rule per write mode

graph-ingest SHALL change a stored entity through one write path, whatever lane the change arrives on (a stream
message, a mutation request, or a call inside graph-ingest). No non-test file of graph-ingest other than the write
path's own SHALL call a write method of the entity bucket.

#### Scenario: A write outside the write path

- **WHEN** a non-test file of graph-ingest other than the write path's calls a write method of the entity bucket
- **THEN** the package's seam test fails naming the file and line

### Requirement: Each write mode has one identity rule

Each write mode SHALL have one identity rule, the same on every lane: a create stores a new entity and refuses an
existing key; a replace and a conditional replace treat the statements of one (subject, predicate, source) as one set
and replace that set whole, keeping the statements of the same predicate from every other source; a delete removes the
entity at the caller's expected revision.

#### Scenario: Each source replaces only its own statements

- **WHEN** a statement of predicate P from source A is appended, and then a stream message replaces P with a statement
  from source B
- **THEN** P holds both statements, and a later stream message replacing P from source B leaves source A's statement
  in place

### Requirement: An append adds only a new statement

An append SHALL add a statement only when no stored statement has the same subject, predicate, datatype, source,
context and object. An append that adds no statement SHALL write nothing and report unchanged at the revision it read.

#### Scenario: An append that adds nothing

- **WHEN** an entity is at revision R and an append request carries only statements it already holds
- **THEN** nothing is written, and the reply reports unchanged at revision R

### Requirement: Equal statements in one write count once

Within one write, statements equal in every field SHALL count once.

#### Scenario: A statement repeated in one write is stored once

- **WHEN** a stream message carries the same statement twice, equal in every field, and a third that differs from it
  only in `Timestamp`, `Confidence` or `ExpiresAt`
- **THEN** the replaced set holds the repeated statement once and the third beside it

### Requirement: A conditional replace names one source

A conditional replace SHALL name one source, a request without one SHALL be refused as `invalid_request` and store
nothing, and every statement it carries SHALL have that source. An empty set SHALL clear only that source's statements
of the named predicates.

#### Scenario: A conditional replace with an empty set

- **WHEN** predicate P holds statements from sources A and B, and a conditional replace from source A names P with no
  statements
- **THEN** P holds only source B's statements

#### Scenario: A conditional replace without a source

- **WHEN** a reconcile request on the wire carries no `source`
- **THEN** it is refused as `invalid_request` naming `source`, and nothing is stored

#### Scenario: A conditional replace with a statement from another source

- **WHEN** a conditional replace from source A carries a statement whose source is B
- **THEN** it is refused as `invalid_request` naming the statement's index, and nothing is stored

### Requirement: A conditional replace reports unchanged only on equal statements

A conditional replace SHALL report "unchanged" only when the stored statements of its predicates from its source equal
the requested ones in every field.

#### Scenario: A field differs

- **WHEN** the stored statements of P from source A equal a conditional replace's requested ones in every field except
  one
- **THEN** the reply does not report unchanged

### Requirement: A single-value read picks one statement the same way every time

When a predicate holds more than one statement, `EntityState.Triples` SHALL return all of them, and the single-value
reads of `graph` (`EntityState.GetTriple`, `EntityState.GetPropertyValue`) SHALL return the statement with the latest
`Timestamp`; on equal timestamps, the one whose `Source` sorts first; on equal sources, the first stored.

#### Scenario: Two sources hold one predicate

- **WHEN** P holds a statement from source B at time T1 and one from source A at a later time T2
- **THEN** the single-value read of P returns source A's statement, whichever was stored first

### Requirement: Statement metadata is required

Every statement graph-ingest stores SHALL carry a non-empty `Source` and a non-zero `Timestamp`, and neither SHALL be
taken from the clock by graph-ingest, or as a default for a value the writer left out; a writer that originates a
statement MAY assert its own time. A write carrying a statement without them SHALL be refused as `invalid_request`,
naming the statement's index and the missing field, and SHALL store nothing.

#### Scenario: A mutation without a timestamp

- **WHEN** a create, append or reconcile request carries a statement with no `Timestamp`
- **THEN** it is refused as `invalid_request` naming the statement's index and `timestamp`, and nothing is stored

### Requirement: A kept stored statement is not the write's

A statement a write keeps from the stored value is not the write's. A kept statement without a `Source` or a `Timestamp`
SHALL be refused as "The write path refuses a stored value it cannot change" states, never as `invalid_request`.

#### Scenario: A kept statement without a source

- **WHEN** a write keeps a stored statement that has no `Source`
- **THEN** the write is refused as the stored-value refusal, not as `invalid_request`

### Requirement: The stream lane stamps missing metadata

On the stream lane, a statement that lacks `Source` or `Timestamp` SHALL take the message envelope's source or creation
time before its replace set is formed; a message whose envelope lacks the needed value SHALL be terminated as poison
and counted.

#### Scenario: A stream message without statement metadata

- **WHEN** a `Graphable` payload's statements carry no `Source` or `Timestamp` and its envelope has a source and a
  creation time
- **THEN** the stored statements carry the envelope's source and creation time

### Requirement: The stream lane refuses reserved sources

The stream lane SHALL refuse a message any of whose statements, once stamped, carries a reserved source
(`graph-ingest-indexing-profile`, `graph-ingest-hierarchy`, `semengine-lifecycle`, `rule_engine`): the message SHALL
be terminated as poison with an `invalid_request`-class error naming the statement's index and the source, counted on
`predicate_contract_rejections_total` with `reason="reserved_source"`, and nothing of it SHALL be stored.

#### Scenario: A stream message names a reserved source

- **WHEN** a `Graphable` payload carries a statement whose `Source` is `graph-ingest-hierarchy`, or carries none and
  its envelope's source is `semengine-lifecycle`
- **THEN** the message is terminated as poison with an `invalid_request`-class error naming the statement's index and
  the source, the refusal is counted, and nothing of the message is stored

#### Scenario: A stream message names the rule processor's source

- **WHEN** a `Graphable` payload carries a statement whose `Source` is `rule_engine`
- **THEN** the message is terminated as poison, the refusal is counted with `reason="reserved_source"`, and nothing of
  the message is stored

### Requirement: The mutation lane accepts reserved sources

The mutation lane SHALL accept the reserved sources, since `pkg/lifecycle` and the rule processor write there under
their own.

#### Scenario: A mutation under a reserved source

- **WHEN** `pkg/lifecycle` writes a statement on the mutation lane under `semengine-lifecycle`, or the rule processor
  under `rule_engine`
- **THEN** the write is not refused for its source

### Requirement: Derived statements take the triggering time

Statements graph-ingest derives itself (the indexing profile, hierarchy statements, a hierarchy container's
statements) SHALL name graph-ingest's producer in `Source` and SHALL carry the triggering message's time: the latest
`Timestamp` among the write's own statements, on the stream lane once stamped from the envelope.

#### Scenario: Derived statements take the triggering time

- **WHEN** an entity is born from a stream message whose envelope was created at time T, whose statements carry no time
  of their own, with hierarchy inference enabled
- **THEN** its indexing-profile and hierarchy statements, and the statements of any container created for it, carry
  timestamp T and graph-ingest's producer as source

#### Scenario: A statement carries a later time

- **WHEN** an entity is born from a stream message whose envelope was created at time T, and one of its statements
  carries time T2, after T
- **THEN** its derived statements carry timestamp T2

### Requirement: A write with no statement is refused

A create on the mutation or in-process lane that carries no statement SHALL be refused as `invalid_request`. A stream
message with no statement SHALL be terminated as poison and counted.

#### Scenario: A create without statements

- **WHEN** a create request on the mutation lane carries no statement
- **THEN** it is refused as `invalid_request`

### Requirement: Confidence and Context do not decide a write

`Confidence` and `Context` SHALL be stored as given and SHALL NOT decide whether a write applies.

#### Scenario: Confidence does not order

- **WHEN** a stream message replaces predicate P with a newer statement of lower confidence, and a later message from
  the same source carries an older statement of P with higher confidence
- **THEN** P holds the newer statement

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

### Requirement: An arriving indexing-profile statement is dropped

On an entity with an indexing profile, an arriving indexing-profile statement SHALL be dropped, and a message with no
statement left after that SHALL write nothing, not even its message type or storage reference, whatever its time, and
SHALL count no set as not applied.

#### Scenario: A profile-only arrival

- **WHEN** a stored entity with an indexing profile is at revision R, and a message carries only an
  indexing-profile statement, older or newer than the stored one
- **THEN** nothing is written, the entity stays at revision R, and no set is counted as not applied

### Requirement: The write path refuses a stored value it cannot change

A stored value that is empty at a nonzero revision, that does not decode as an entity, or that names another entity
than its key, and a change whose result keeps from the stored value a statement the canonical contract refuses or a
statement with no `Source` or no `Timestamp`, SHALL be refused: nothing SHALL be written, and the refusal SHALL be
recorded at the revision read.

#### Scenario: A stored value under another key

- **WHEN** the value stored at entity A's key names entity B, and a stream message or an append request writes to A
- **THEN** the write is refused, nothing is written, and the refusal is recorded at the revision read

#### Scenario: A stored statement without a source

- **WHEN** A's value at revision R, written outside graph-ingest, holds a statement with no `Source`, and a stream
  message or an append adds a statement to A
- **THEN** the write is refused, A stays at R, the refusal is recorded at R, and a read of A is refused with
  `graph_state_reset_required`

#### Scenario: An arrival replaces a stored statement without a time

- **WHEN** A holds a statement of predicate P from source S with no `Timestamp`, and a stream message from S carries P
- **THEN** S's statements of P are replaced, and A holds no statement without a `Timestamp`

### Requirement: A delete is not refused for its stored value

A delete SHALL NOT be refused for its stored value: it removes the entity at the caller's expected revision, the
revision check being the fence (ruled O, #91 comment 6080973822; #148).

#### Scenario: A stored value that cannot be read is deleted

- **WHEN** the value stored at entity A's key does not decode as an entity, and a delete request names A's current
  revision
- **THEN** A is deleted and a later create births it; a delete naming an older revision is refused

### Requirement: A read of a stored value without metadata is refused

A graph-ingest read of an entity whose stored value holds a statement with no `Source` or no `Timestamp` SHALL be
refused with `graph_state_reset_required` and recorded at the revision read; the value SHALL NOT be served or cached.

#### Scenario: A read of a stored statement without a timestamp

- **WHEN** graph-ingest reads an entity whose stored value holds a statement with no `Timestamp`
- **THEN** the read is refused with `graph_state_reset_required`, the refusal is recorded at the revision read, and the
  value is neither served nor cached

### Requirement: The revision is the only fence

A stored entity SHALL carry no version number of its own; the key-value revision SHALL be the only concurrency
fence and the only revision a reply reports. graph-ingest SHALL still read a stored value that carries a `version`
key.

#### Scenario: No version in a stored entity

- **WHEN** graph-ingest stores an entity
- **THEN** the stored JSON has no `version` key, and a stored value that has one decodes

### Requirement: One stored revision per entity

The entity bucket SHALL keep one revision per key (`History` 1). SemEngine SHALL offer no point-in-time read of an
entity's state: an entity's history is its input stream. This constraint changes only with a design for a named
consumer need.

#### Scenario: The bucket's descriptor

- **WHEN** the catalog descriptor of `ENTITY_STATES` is read
- **THEN** it declares `History` 1

### Requirement: Birth with hierarchy fails closed

With hierarchy inference enabled, an entity born on a lane that infers hierarchy (the stream lane and the in-process
lane) SHALL be stored with its hierarchy statements or not at all. When the inference fails for any part (a container or
a forward edge), graph-ingest SHALL store nothing for the entity and return the failure classified as transient.

#### Scenario: The inference fails for a container

- **WHEN** hierarchy inference fails for a container while an entity is born
- **THEN** nothing is stored for the entity and the failure is returned classified as transient

### Requirement: A failed birth is redelivered on the stream lane

When hierarchy inference fails for a birth on the stream lane, the message SHALL not be acknowledged, so it is delivered
again.

#### Scenario: The inference fails once

- **WHEN** hierarchy inference fails while an entity is born from a stream message, and succeeds on the redelivery
- **THEN** the entity is absent after the first attempt and is stored with its container edges after the second

### Requirement: Birth through a mutation gets no hierarchy statements

An entity created through a mutation request SHALL get no hierarchy statements.

#### Scenario: Birth on the mutation lane

- **WHEN** hierarchy inference is enabled and an entity is created through a mutation request
- **THEN** the stored entity carries the request's statements and its indexing profile, and no hierarchy statement

### Requirement: A birth leaves an existing container unchanged

A birth SHALL leave an existing container entity unchanged.

#### Scenario: A member's birth leaves its container unchanged

- **WHEN** hierarchy inference is enabled, a container entity exists at revision R, and an entity of that
  container is born from a stream message
- **THEN** the container is still at revision R

### Requirement: One rule decodes a stored entity

`graph.UnmarshalEntityState(key, data, &entity)` SHALL refuse stored bytes in this order:

1. bytes that do not decode as an entity (`unreadable_entity_state`);
2. a decoded entity that violates the canonical contract (`noncanonical_predicate` for a predicate, otherwise
   `noncanonical_entity_id`);
3. an entity whose ID is not `key` (`noncanonical_entity_id`);
4. a statement with no `Source` or no `Timestamp` (`missing_statement_metadata`).

#### Scenario: A value stored under another key

- **WHEN** the bytes under key K hold entity J, and every statement has a `Source` and a `Timestamp`
- **THEN** `UnmarshalEntityState(K, …)` refuses them with reason `noncanonical_entity_id` and entity K

#### Scenario: The canonical contract is checked before the key

- **WHEN** the bytes under key K hold entity J with a noncanonical predicate
- **THEN** the refusal's reason is `noncanonical_predicate`

### Requirement: A decode refusal carries one classified error

Each refusal `graph.UnmarshalEntityState(key, …)` returns SHALL carry exactly one classified error above its
`*graph.StateContractError`, with class fatal and code `graph_state_reset_required` and `Detail["entity_ids"]` [`key`];
`errors.As` yields that `*graph.StateContractError`, whose `Reason` is the refusal's reason and whose `EntityID` is
`key`. The cause beneath it keeps its own classification, if it has one (an invalid entity ID keeps
`entity_id_invalid`).

#### Scenario: One classification

- **WHEN** any refusal is returned
- **THEN** unwrapping it down to its `*graph.StateContractError` yields one `*errs.ClassifiedError`, not two

#### Scenario: The refusal names its entity in detail

- **WHEN** the bytes under key K do not decode
- **THEN** the refusal's `Detail["entity_ids"]` is [K], and `graph.StateRefusalEntityIDs` returns [K]
- **AND** the test that verifies this is `TestUnmarshalEntityStateRefusesWhatGraphIngestRefuses`, with
  `TestStateRefusalEntityIDs` for the helper

### Requirement: Readers of a stored entity apply the one decode rule

graph-ingest's validated read of an entity (the entity, batch and prefix verbs, reconcile, append and delete), its
boot sweep of `ENTITY_STATES`, and its re-check of a stored value after a failed read-modify-write SHALL apply the
decode rule; so SHALL `pkg/lifecycle`'s `Watch` and `WatchEvents`, and `graph.ExactEntityReader`.

#### Scenario: An exact read of bytes that do not decode

- **WHEN** `graph.ExactEntityReader` reads bytes that do not decode as an entity
- **THEN** it refuses them with reason `unreadable_entity_state`

### Requirement: The write seam's read is the one exception

The write seam's own read of the value it changes SHALL decode without the canonical contract and check only the key
(ADR-110 Decision 6; "The write path refuses a stored value it cannot change"), and when it refuses, the refusal SHALL
be the one the decode rule gives for those bytes.

#### Scenario: The write seam reads a value under another key

- **WHEN** the bytes under key K hold entity J, and a write to K reads them
- **THEN** the write seam refuses them with reason `noncanonical_entity_id` and entity K

### Requirement: A watch and a mutation reply carry the decode refusal

A watch SHALL return the refusal as its error and SHALL NOT deliver the entity. A mutation reply that refuses for a
stored value SHALL carry the refusal without adding a classification.

#### Scenario: A watched value without a source

- **WHEN** a lifecycle `Watch` receives a value under key K whose statement has no `Source`
- **THEN** the watch returns an error with code `graph_state_reset_required`, reason `missing_statement_metadata` and
  entity K, and its callback is not called for that value

#### Scenario: A reconcile refused for its stored value

- **WHEN** a reconcile names entity K, whose stored value holds a statement with no `Source`
- **THEN** the error returned holds one `*errs.ClassifiedError` above its `*graph.StateContractError`,
  with code `graph_state_reset_required` and reason
  `missing_statement_metadata`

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
