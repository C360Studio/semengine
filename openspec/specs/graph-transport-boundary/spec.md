# graph-transport-boundary Specification

## Purpose
This capability fixes where graph-ingest meets NATS. The request subjects it serves are declared once (the query
verbs in the `graph` package's verb table, the mutation subjects in `internal/graphmutation`), and a contract test
refuses any other spelling of them. graph-ingest answers exactly those verbs and does no request work before `Start`
completes; the `graph` package imports no NATS client; query replies are not wrapped in a message envelope, and the
entity query's reply carries the revision it read; and the readiness status a producer writes to `GRAPH_STATUS`
carries no legacy fields.

## Requirements

### Requirement: Reserved request subjects have one declaration

Each reserved request subject SHALL be declared once: graph-ingest's (`graph.ingest.query.*`), graph-index's
(`graph.index.query.*`), graph-query's (`graph.query.*`, only the verbs it serves), every derived-index verb
(embedding, spatial, temporal) and graph-lexical's (`graph.lexical.query.*`) in the `graph` verb table, and the
mutation family (`graph.mutation.>`) in `internal/graphmutation`. A verb a consumer serves under `graph.query.*` that
the table does not declare SHALL not be reserved.

#### Scenario: graph-ingest's verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `entity`, `batch`, `prefix`, `prefixIDs` and `appliedSequence` on `graph.ingest.query.*`, each
  with responder `graph-ingest`, bare, `prefixIDs` with a `graph.PrefixIDsResponse` and `appliedSequence` with a
  `graph.AppliedSequenceResponse` (`TestQueryVerbsDeclareEachRespondersVerbs`)

#### Scenario: graph-index's verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `outgoing`, `incoming`, `alias`, `predicate`, `predicateList`, `predicateStats`,
  `predicateCompound` and `byName` on `graph.index.query.*`, each with responder `graph-index`

#### Scenario: graph-query's verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `entity`, `batch`, `prefix`, `prefixIDs`, `entityByAlias`, `relationships`, `byName`,
  `predicate`, `pathSearch`, `hierarchyStats`, `summary`, `semantic`, `similar`, `spatial`, `temporal`,
  `localSearch`, `globalSearch`, `searchGraph` and `mergedSearch` on `graph.query.*`, each with responder
  `graph-query`, `prefixIDs` bare with a `graph.PrefixIDsResponse`, `predicate` enveloped with a `graph.PredicateData`,
  `localSearch` enveloped with a `graph.LocalSearchData`, `globalSearch` and `searchGraph` with a
  `graph.GlobalSearchData`, and `mergedSearch` enveloped with a `graph.MergedSearchData`

#### Scenario: The forwarded derived-index verbs are in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `search` and `similar` on `graph.embedding.query.*` with responder `graph-embedding`, `bounds` and
  `polygon` on `graph.spatial.query.*` with responder `graph-index-spatial`, each enveloped with a `graph.SpatialData`,
  and `range` on `graph.temporal.query.*` with responder `graph-index-temporal`
  (`TestQueryVerbsDeclareEachRespondersVerbs`)

#### Scenario: graph-lexical's verb is in the table

- **WHEN** `graph.QueryVerbs()` is read
- **THEN** it holds `search` on `graph.lexical.query.*` with responder `graph-lexical`, enveloped with a
  `graph.LexicalSearchData` (`TestQueryVerbsDeclareEachRespondersVerbs`)

### Requirement: The verb table declares each reply

Each verb table entry SHALL name verb, subject, responder, whether its reply is enveloped, and its reply type. Entity,
batch and predicate requests SHALL be Go types declared in `graph` (`EntityRequest`, `EntityBatchRequest`,
`PredicateRequest`).

#### Scenario: Caller and responder share the request type

- **WHEN** a caller sends an entity request and graph-ingest answers it
- **THEN** both use the `graph.EntityRequest` type declared in `graph`

#### Scenario: The predicate request has one declaration

- **WHEN** the gateway sends a predicate request and graph-index answers it
- **THEN** both use `graph.PredicateRequest` (`TestPredicateRequestWireNames`, graph-index predicate tests)

### Requirement: Servers and clients take subjects from the declarations

Every server and client in the module SHALL take the reserved request subjects from their declarations.

#### Scenario: A client needs a reserved subject

- **WHEN** a server or client in the module needs a verb's subject or the mutation family
- **THEN** it reads it from the verb table or from `internal/graphmutation`, not from a literal

### Requirement: A contract test refuses other spellings of a reserved subject

A contract test run by `task test:unit` SHALL fail, naming the file and line, when a non-test Go file other than the two
declaring files spells one of these subjects, or the `graph.mutation.` prefix, as a string literal; a sensitivity test
SHALL plant such a literal in a temporary module and require the failure.

#### Scenario: A literal spelling is added

- **WHEN** a non-test file outside the declarations spells `graph.ingest.query.entity` as a string literal
- **THEN** the contract test fails naming the file and line

#### Scenario: The declarations and tests are not reported

- **WHEN** the subjects appear in a declaring file, in a `_test.go` file, or in a comment
- **THEN** the contract test reports nothing for them

### Requirement: The responder serves exactly its declared verbs

Each responder, graph-ingest, graph-index and graph-query, SHALL subscribe to the subjects of the verb table's entries
whose responder it is, and to no other request subject, and SHALL fail `Start` naming a declared verb it has no handler
for. When `Start` returns, the server SHALL route each of those subjects to it from any connection (ruled on #144).

#### Scenario: Subscriptions match the table

- **WHEN** a responder has started and its test adapter lists its request subscriptions
- **THEN** the listed subjects equal the table's subjects for that responder
- **AND** the tests that verify this are `TestGraphIngestServesExactlyTheDeclaredVerbs` and
  `TestGraphIndexServesExactlyTheDeclaredVerbs`
- **AND** graph-query's proof, `TestGraphQueryServesExactlyTheDeclaredVerbs`, is count and behaviour rather than a list:
  it holds one recorded subscription per row declared for it, each of those subjects gets its refusal naming the row
  behind it, and a `graph.query.*` subject outside the table has no responder until a consumer subscribes, which a
  wildcard subscription would answer
- **AND** neither proof catches a subscription to one more literal subject that the responder does not record

#### Scenario: Routable when Start returns

- **WHEN** a responder's `Start` has returned and another connection sends a request on each listed subject
- **THEN** every request reaches a responder; none gets "no responders"

### Requirement: The graph root imports no transport

The `graph` package SHALL import no NATS client package, directly or through its dependencies. A contract test run by
`task test:unit` SHALL fail, naming the package path, when `go list -deps ./graph` lists `natsclient` or a
`github.com/nats-io` path; a sensitivity test SHALL require the failure for a temporary module whose package reaches
such a path.

#### Scenario: A transport import reaches the root

- **WHEN** a file of the `graph` package imports a package that imports `natsclient`
- **THEN** the contract test fails naming the path it found

### Requirement: Authority reads are not enveloped

Replies on `graph.ingest.query.*` are authority reads and SHALL NOT be enveloped: the entity verb's reply SHALL carry
the key-value revision it read, under the JSON key `kv_revision`. The module SHALL provide no function that decides
from a reply's content whether it is enveloped.

#### Scenario: An entity read carries its revision

- **WHEN** the entity verb's reply for entity E is a bare `graph.ExactEntity` with revision R
- **THEN** the reply's JSON holds R under `kv_revision`, and the reader returns E and revision R

### Requirement: The readiness envelope carries no legacy fields

`graph.IndexStatusResponse`, the value a producer writes to its `GRAPH_STATUS` key, SHALL carry no `published_at`,
`phase`, `revision` or `last_synced` field; `indexed_revision` is the one spelling of the revision. graph-ingest SHALL
publish `bootstrap_complete` true on every envelope, its boot work having finished before `Start` returned.

#### Scenario: A published envelope

- **WHEN** a producer publishes its status
- **THEN** the stored JSON has no `published_at`, `phase`, `revision` or `last_synced` key

#### Scenario: graph-ingest with a backlog standing

- **WHEN** graph-ingest has started and messages are outstanding on its bound consumer
- **THEN** its envelope has `bootstrap_complete` true and `ready` false

### Requirement: Prefix queries support literal prefixes and wildcard patterns

`graph.PrefixQueryRequest` on `graph.ingest.query.prefix` SHALL accept either a 1–6 position literal `Prefix`
(`prefix`), an exact 6-position wildcard `Pattern` (`pattern`, where each position is a canonical literal segment or
`*`), or neither (matching all entities). When `Pattern` is empty, `json.Marshal` SHALL omit `"pattern"` from the JSON
wire representation.

#### Scenario: A six-position wildcard pattern matches entities across systems

- **WHEN** `ENTITY_STATES` holds entities under multiple `system` segments and a caller requests
  `graph.PrefixQueryRequest{Pattern: "o.p.*.intel.platform.*"}` on `graph.ingest.query.prefix`
- **THEN** graph-ingest returns only the entities matching `o.p.*.intel.platform.*` in lexicographic ID order

### Requirement: Prefix and Pattern are mutually exclusive

Setting both `Prefix` and `Pattern` on the same request SHALL be rejected before any KV operation with a classified
invalid error (`errs.ErrorInvalid`, code `invalid_request`).

#### Scenario: Prefix and Pattern are mutually exclusive

- **WHEN** a caller sends a `graph.PrefixQueryRequest` with both `Prefix` and `Pattern` non-empty
- **THEN** graph-ingest rejects the request before any KV read with a classified invalid error (`code:
  "invalid_request"`)

### Requirement: A pattern is validated before any KV operation

A non-empty `Pattern` SHALL be validated before any KV operation via `pkg/types.ValidateEntityIDPattern` (failing with
`errs.ErrorInvalid`, code `entity_id_pattern_invalid` when malformed).

#### Scenario: An invalid pattern is rejected before any KV read

- **WHEN** a caller sends a `graph.PrefixQueryRequest` whose `Pattern` has fewer or more than six positions, contains
  `>`, or contains a malformed segment
- **THEN** graph-ingest rejects the request before any KV read with a classified invalid error (`code:
  "entity_id_pattern_invalid"`)

### Requirement: A pattern query lists keys by filter

A non-empty `Pattern` SHALL list matching keys via `KVStore.KeysByFilter` and SHALL NOT fall back to an exact-key `Get`
when zero keys match.

#### Scenario: A pattern with no matches skips exact-key fallback

- **WHEN** a caller sends a valid `Pattern` that matches zero keys in `ENTITY_STATES`
- **THEN** graph-ingest returns an empty `Entities` result (`{"entities":null,"total":0}`) with no `NextCursor` and
  performs no exact-key `Get` call on the bucket

### Requirement: A pattern query pages like a prefix query

A non-empty `Pattern` SHALL apply the same lexicographic key sorting, cursor continuation, limit clamping, and
`max_payload` byte-fitting as literal prefix queries.

#### Scenario: A pattern query pages across sorted matches

- **WHEN** the keys matching `Pattern` exceed `Limit` or the `max_payload` byte budget and the caller pages using each
  response's `NextCursor` until `NextCursor` is empty
- **THEN** the concatenated pages contain the exact sorted set of matching entities with no gaps or duplicates

### Requirement: Mutation replies carry four outcomes

A mutation reply's `outcome` SHALL be one of `applied`, `unchanged`, `entity_not_found` or `failed`. Every other
failure SHALL travel as a classified error, never as an outcome.

#### Scenario: A failure that is not an outcome

- **WHEN** a create request is refused with code `invalid_request`
- **THEN** the refusal travels as a classified error, and the reply carries no outcome for it

### Requirement: Mutation replies are counted by outcome

graph-ingest SHALL count each canonical mutation reply once on `graph_mutation_outcomes_total`, and an append once per
subject result. The `outcome` label SHALL be the reply's outcome, or the failure's classified code for a `failed`
subject or a refused request, or `internal` when the error carries no code (ruling L, #91 comment 6062681355).

#### Scenario: A create with an unregistered message type

- **WHEN** a create request is refused with code `message_type_unregistered`
- **THEN** `graph_mutation_outcomes_total{operation="entity.create",outcome="message_type_unregistered"}` increases
  by one

#### Scenario: A create refused as an invalid request

- **WHEN** a create request with no entity is refused with code `invalid_request`
- **THEN** `graph_mutation_outcomes_total{operation="entity.create",outcome="invalid_request"}` increases by one

#### Scenario: An append to three subjects

- **WHEN** an append applies to one subject, finds a second absent, and leaves a third unchanged
- **THEN** `graph_mutation_outcomes_total{operation="triple.append"}` increases by one under each of `applied`,
  `entity_not_found` and `unchanged`

### Requirement: A refused mutation request is counted and logged

A refused request SHALL also count once on `mutation_rejections_total` and log one warning line; a refusal that carries
detail logs that detail, and an authority refusal logs no entity identity.

#### Scenario: A revision mismatch

- **WHEN** a reconcile request names an expected revision the entity no longer has
- **THEN** graph-ingest logs exactly one warning line, which carries the expected revision, and
  `graph_mutation_outcomes_total{operation="entity.reconcile",outcome="revision_mismatch"}` increases by one

### Requirement: Query refusals carry a code

Once `Start` has completed, every refusal graph-ingest's query handlers return on `graph.ingest.query.entity`,
`graph.ingest.query.batch`, `graph.ingest.query.prefix`, `graph.ingest.query.prefixIDs` and
`graph.ingest.query.appliedSequence` SHALL carry a classified code. A request that arrives before `Start` completes
is answered as "graph-ingest refuses request work until Start completes" says, with no code. Giving a refusal a code
SHALL NOT change its class.

#### Scenario: A failed key listing

- **WHEN** listing keys for a prefix query or a prefix ID listing fails
- **THEN** graph-ingest refuses it with class transient and code `internal`

### Requirement: Query refusal codes

The codes of query refusals SHALL be: `invalid_request` for a malformed request, entity ID or cursor;
`entity_not_found`; the `pkg/types` entity-ID code for a malformed prefix or pattern; `response_too_large` when no page
fits the server's maximum payload; `graph_state_reset_required` for a refused stored value; and `internal` for any
other failure.

#### Scenario: A malformed batch request

- **WHEN** a batch request is not valid JSON
- **THEN** graph-ingest refuses it with class invalid and code `invalid_request`

### Requirement: An empty batch request gets an empty response

A batch request with no IDs SHALL be answered with an empty `graph.EntityBatchResponse`.

#### Scenario: A batch request with no IDs

- **WHEN** a batch request carries no IDs
- **THEN** graph-ingest answers with an empty `graph.EntityBatchResponse`, not a refusal

### Requirement: One decision on graph-mutation ports

Whether a component port is a graph-mutation port, and whether it has the valid shape, SHALL be decided in
`internal/graphmutation` (`ClassifyPort`), and `internal/flowgraph` and graph-ingest SHALL both use that decision. A
port SHALL be a member when its interface type is `semengine.graph.mutation`, or when any one of its NATS subjects
starts with `graph.mutation.`.

#### Scenario: A port is a member by interface or by subject

- **WHEN** a port's interface type is `semengine.graph.mutation`, or any one of its NATS subjects starts with
  `graph.mutation.`
- **THEN** `ClassifyPort` reports it a member

### Requirement: A graph-mutation port has one valid shape

A member SHALL be valid only when it is a required `nats-request` port whose subjects are exactly `graph.mutation.>` and
whose interface is `semengine.graph.mutation` `v1`.

#### Scenario: The valid provider

- **WHEN** a port is a required `nats-request` port on `graph.mutation.>` with interface `semengine.graph.mutation`
  `v1`
- **THEN** `ClassifyPort` reports it a member and valid, and both callers accept it

### Requirement: Flowgraph refuses an invalid member

Flowgraph SHALL refuse a member that is not valid, on an input or an output, with an error wrapping
`errs.ErrInvalidConfig` that names the component and the port.

#### Scenario: A nats port on a graph.mutation subject

- **WHEN** a flow declares a `nats` output on `graph.mutation.entity.create` beside one valid provider
- **THEN** flowgraph refuses it with `component requester port legacy is not a required nats-request
  semengine.graph.mutation v1 port on graph.mutation.>`

### Requirement: graph-ingest refuses an invalid member input

graph-ingest SHALL refuse a member input that is not valid, in `Config.Validate` and when it builds its mutation routes.
When that input is its first member input, the refusal SHALL name the port; a member input after the first is refused
as ambiguous. Each caller keeps its own refusal texts, direction rule and provider count.

#### Scenario: A JetStream input with one graph.mutation subject

- **WHEN** graph-ingest's configuration declares the valid provider and a JetStream input on stream `EVENTS` whose
  subjects are `events.>` and `graph.mutation.entity.create`
- **THEN** `Config.Validate` refuses it with an invalid-class error containing `graph mutation provider port is
  ambiguous`

#### Scenario: A graph-ingest input with the wrong interface version

- **WHEN** graph-ingest's configuration declares a JetStream input `entity_stream` on `entity.>` and a required
  `nats-request` input `mutations` on `graph.mutation.>` with interface `semengine.graph.mutation` `v2`
- **THEN** `Config.Validate` refuses it with an invalid-class error containing `graph mutation provider port
  "mutations" must be a required semengine.graph.mutation v1 nats-request input on graph.mutation.>`

### Requirement: No stream captures a reserved request subject

`composition.Analyze` SHALL report one `reserved_subject_capture` error for each stream subject filter that shares at
least one concrete subject with a reserved request subject: overlap, not cover. A filter that shares no concrete
subject with a reserved subject SHALL NOT be reported.

#### Scenario: A wide, exact or crossing filter captures a request subject

- **WHEN** an explicit stream declares `graph.>`, or `graph.ingest.query.entity`, or a JetStream output declares
  `*.mutation.create`
- **THEN** each filter yields one `reserved_subject_capture` error naming its stream, the filter, and
  `graph.ingest.query.entity` (the first two) or `graph.mutation.>` (the third)
  (`TestValidateRefusesStreamCapturingReservedSubject`)

#### Scenario: Neighbouring namespaces are not refused

- **WHEN** streams declare `graph.ingest.events.>`, `graph.ingestion.>`, `graph.mutations.created` and
  `graph.ingest.query`
- **THEN** no `reserved_subject_capture` finding is reported (`TestValidateDoesNotRefuseNeighbouringSubjects`)

### Requirement: Stream filters checked for capture

`composition.Analyze` SHALL check these stream subject filters:

- each subject of an explicit `streams` entry, with finding component `config`, the stream named by its key;
- each stream subject of a JetStream output port, with the instance and port as finding component, the stream named
  by the port's stream name or, when it has none, by `config.DeriveStreamName` of its first subject, as provisioning
  names it.

#### Scenario: A JetStream output without a stream name

- **WHEN** a JetStream output port has no stream name and one of its subjects captures a reserved subject
- **THEN** the finding names the stream `config.DeriveStreamName` gives for the port's first subject, and its component
  is the instance and port

### Requirement: Reserved subjects are read from their declarations

The reserved subjects SHALL be the subjects of `graph.QueryVerbs()` and the mutation subject family `graph.mutation.>`,
read from their declarations.

#### Scenario: Reserved subjects follow the declarations

- **WHEN** a stream filter overlaps a subject in `graph.QueryVerbs()` or the family `graph.mutation.>`
- **THEN** `composition.Analyze` reports it, without a second list of subjects in `composition`

### Requirement: A capture finding names the first reserved subject

The finding SHALL name the stream, the filter and the first reserved subject captured: query verbs in table order, then
the mutation family.

#### Scenario: The overlap judgment matches enumeration

- **WHEN** every filter of one to four tokens over a fixed token set with `*` and `>` is checked against each reserved
  subject
- **THEN** a filter is reported exactly when a concrete subject enumerated from a reserved subject matches it, naming
  the first such reserved subject in order (`TestReservedSubjectOverlapMatchesEnumeration`)

### Requirement: Index replies carry the revision they reflect

Every successful reply on `graph.index.query.*` SHALL be a `graph.QueryResponse` carrying `data`, `indexed_revision`,
`producer` and `timestamp`, where every `ENTITY_STATES` revision at or below `indexed_revision` is reflected in `data`.
`graph.NewQueryResponse` SHALL refuse an empty producer.

#### Scenario: A reply's revision is a lower bound

- **WHEN** graph-index answers a request with `indexed_revision` R
- **THEN** every write to `ENTITY_STATES` at revision R or below is reflected in the reply
- **AND** the test that verifies this is `TestQueryResponseCarriesIndexedRevisionAndProducer`; the read order that
  makes R a lower bound is checked in review and recorded as an uncovered case

### Requirement: graph-ingest refuses request work until Start completes

graph-ingest's query and mutation handlers SHALL do no work until `Start` has completed. Until then a request SHALL
get a transient error matching `errs.ErrNotStarted` from the handler, and SHALL read no entity, change no state and
record no mutation outcome or rejection; the requester receives the refusal as a transient error with no code.

#### Scenario: A query before Start completes

- **WHEN** a batch query for a stored entity reaches graph-ingest's handler after its query subscriptions are
  registered and before `Start` has completed
- **THEN** the handler returns a transient error matching `errs.ErrNotStarted` without reading the entity
- **AND** once `Start` has completed, the same query is answered

#### Scenario: A mutation before Start completes

- **WHEN** a create mutation reaches graph-ingest's handler after its mutation subscriptions are registered and
  before `Start` has completed
- **THEN** the handler returns a transient error matching `errs.ErrNotStarted`, the entity is not stored, and no
  mutation outcome or rejection is recorded
- **AND** once `Start` has completed, the same mutation stores the entity

### Requirement: The verb table declares each reply's shape

An entry's `Enveloped` SHALL be true when any answer of the verb can use a graph-index or other derived-index reply, and
false when its responder is an authority or every answer comes from an authority alone. `Reply` SHALL be the type of the
reply body, or of `data` when enveloped. A caller SHALL decode by verb; nothing SHALL decide a reply's shape from its
content.

#### Scenario: The table matches the wire

- **WHEN** each declared verb of graph-query answers a request, from a real responder where its test stack composes
  one and from literal JSON on a stub for the four forwards to the embedding, spatial and temporal verbs
- **THEN** its reply decodes by its entry with unknown fields refused
- **AND** `entity` and `hierarchyStats` decode bare and `entityByAlias` enveloped
  (`TestGraphQueryRepliesDecodeByTheTable`)

### Requirement: An enveloped reply names the smallest revision

A success on an enveloped verb SHALL be a `graph.QueryResponse` whose `indexed_revision` is the smallest among the
derived-index replies the answer was built from, or 0 when the answer was built from none, which claims nothing.

#### Scenario: One index reply

- **WHEN** `relationships` is built from one graph-index reply at revision R
- **THEN** its `indexed_revision` is R (`TestRelationshipsEnvelopeKeepsIndexRevision`)

#### Scenario: Several index replies

- **WHEN** `pathSearch` is built from graph-index replies at revisions R1 and R2, R1 below R2
- **THEN** its `indexed_revision` is R1 (`TestPathSearchRevisionIsTheSmallest`)

#### Scenario: No index reply

- **WHEN** `summary` with `exclude_predicates` answers
- **THEN** its `indexed_revision` is 0 (`TestAuthorityOnlyAnswerClaimsNoRevision`)

### Requirement: A prefix page names its total

A `graph.ingest.query.prefix` reply SHALL carry `total`, the number of distinct keys in the key listing the page was cut
from, before the cursor and before any limit, on every path. It SHALL be counted in the byte fit. It is true as listed,
and pages cut from one kept listing name the same `total`. A key the listing repeats SHALL appear once in `total` and at
most once across pages.

#### Scenario: A later page

- **WHEN** a group of N entities is read on its second page, or on a page the byte fit trimmed
- **THEN** `total` is N (`TestPrefixPageNamesItsTotal`)

#### Scenario: The listing repeats a key

- **WHEN** the key listing holds one key twice
- **THEN** the page holds that entity once, and `total` counts it once

### Requirement: A prefix ID listing reads no stored value

`graph.ingest.query.prefixIDs` SHALL take a `graph.PrefixQueryRequest` and answer a bare `graph.PrefixIDsResponse`:
`ids`, the page's keys in lexicographic order, never `null`; `total`, as a `graph.ingest.query.prefix` reply names
it; and `next_cursor`, omitted when no key follows the page. It SHALL read no stored value except the existence check
of an exact six-part prefix, so a damaged key SHALL be listed, and no damaged entity SHALL be recorded.

#### Scenario: A damaged entity is listed

- **WHEN** a prefix holds A, B and C, B's stored value does not decode, and `prefixIDs` lists the prefix
- **THEN** the reply is `ids` [A, B, C] with `total` 3, B is not recorded as damaged, and
  `graph.ingest.query.prefix` on the same prefix still refuses with `graph_state_reset_required`
  (`TestPrefixIDsListsDamagedEntity`)

### Requirement: A prefix ID listing pages as the prefix verb does

`graph.ingest.query.prefixIDs` SHALL check the request, list, sort, drop repeated keys, count, apply the cursor and
clamp the limit as `graph.ingest.query.prefix` does. Its page SHALL be the longest leading run of the selected keys
whose whole encoded reply fits the server's maximum payload, with `next_cursor` its last ID when keys follow. A
cursor SHALL be promised only on the verb that gave it.

#### Scenario: Walking the cursor

- **WHEN** keys, limits and maximum payloads are generated (seed recorded) and the cursor is followed to the end
- **THEN** the pages joined hold each sorted distinct key once, every `total` is the key count, every reply fits, and
  each page is the longest run that fits (`TestPrefixIDsCursorWalkMatchesSortedKeys`)

#### Scenario: A first key that cannot fit

- **WHEN** the maximum payload is smaller than a reply holding the first key
- **THEN** graph-ingest refuses with class invalid and code `response_too_large`

### Requirement: A batch reply accounts for every requested ID

graph-ingest SHALL answer `graph.ingest.query.batch` with every requested entity it can read in `entities` and every
other requested ID in `missing`, with one reason from the closed set: `not_found` for a key the read did not find,
`error` for an empty ID, which is never read, and `damaged` for a stored value the stored-value rule refuses.

#### Scenario: One damaged entity among good ones

- **WHEN** A and C are stored, B holds bytes the stored-value rule refuses, and a batch asks for A, B, C and an absent
  ID
- **THEN** the reply holds A and C, and `missing` lists B as `damaged` and the absent ID as `not_found`; the entity
  verb on B refuses fatal `graph_state_reset_required` (`TestIntegration_BatchQuery_NamesDamagedEntities`)

### Requirement: A damaged entity does not refuse a batch

A damaged entity SHALL NOT make the batch a refusal, even when every requested ID is damaged; it SHALL still be
recorded as the entity verb records it. Any other read fault SHALL fail the whole batch, class transient, code
`internal`. The prefix page SHALL keep refusing a page that holds a damaged entity.

#### Scenario: Every requested entity damaged

- **WHEN** a batch asks only for damaged entities
- **THEN** the reply holds no entities and lists each in `missing` as `damaged`, and is not a refusal
  (`TestIntegration_BatchQuery_AllDamaged`)

#### Scenario: Damage beside another read fault

- **WHEN** one requested entity is damaged and another's read fails for any other reason
- **THEN** the batch is refused with class transient and code `internal` (`TestBatchDamageBesideFaultIsTransient`)

### Requirement: An enveloped reply counts the damaged entities it left out

`graph.QueryResponse` SHALL carry `damaged_entities`, omitted at 0: the number of damaged entities (stored values
`graph.UnmarshalEntityState` refuses) the producer held and left out when it answered. graph-index, graph-embedding
and graph-lexical SHALL set it on every reply. graph-query SHALL set its own enveloped replies to the largest
`damaged_entities` among the enveloped replies the answer was built from, 0 when built from none, and SHALL forward the
replies it forwards unchanged.

#### Scenario: A producer with damage

- **WHEN** graph-index answers while one damaged entity is recorded
- **THEN** the reply carries `damaged_entities` 1, and a reply with none recorded carries no such key
  (`TestQueryResponseDamagedEntitiesOmittedAtZero`, `TestDamagedEntityLeftOutAndNamed`)

#### Scenario: Several index replies

- **WHEN** `pathSearch` is built from graph-index replies carrying `damaged_entities` 2 and 3
- **THEN** its reply carries 3 (`TestComposedReplyCarriesLargestDamagedCount`)

### Requirement: A damaged-entity refusal names the entities in detail

Every fatal `graph_state_reset_required` refusal graph-ingest's query verbs answer SHALL carry `detail.entity_ids`, the
IDs of the damaged entities it refuses for, sorted, each once and uncapped: the one entity an entity read names, and
every damaged entity of the page a prefix read fetched. `graph.StateRefusalEntityIDs` SHALL return those IDs from the
error `RequestClassified` returns, and nil for an error that is not such a refusal.

#### Scenario: A damaged entity read over the wire

- **WHEN** B's stored value does not decode and the entity verb is asked for B through `RequestClassified`
- **THEN** the error's code is `graph_state_reset_required` and `graph.StateRefusalEntityIDs` returns [B]
- **AND** the test that verifies this is `TestIntegration_DamagedRefusalNamesEntitiesInDetail`

#### Scenario: A prefix page with two damaged entities

- **WHEN** a prefix holds A, B and C and B and C do not decode
- **THEN** the prefix verb is refused and `graph.StateRefusalEntityIDs` returns [B, C]
- **AND** the test that verifies this is `TestIntegration_DamagedRefusalNamesEntitiesInDetail`

### Requirement: Reached holds only in the stream's current generation

The reply's `reached` SHALL be true only when the entity's applied-sequence record for the named stream holds the
generation the server reports for that stream while the request is answered, and a sequence at or above the requested
one. Every other case, an absent record included, SHALL answer `reached` false, not a refusal. The answer SHALL speak
only for the entity's inputs on that stream, and SHALL be read from the durable record, never a lane's cache.

#### Scenario: The fence input was applied

- **WHEN** inputs of entity E are published to stream X, the last at sequence F, and F has been applied
- **THEN** a request for E, X and F answers `reached` true, and a request for E, X and F+1 answers false
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Reached`

#### Scenario: Nothing recorded

- **WHEN** no input of entity E was applied from stream X, or E's record for X has been removed
- **THEN** a request for E and X answers `reached` false
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Reached`

#### Scenario: A late input leaves the answer

- **WHEN** an input of E below F is delivered after F was applied
- **THEN** a request for E, X and F still answers `reached` true
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Reached`

#### Scenario: The stream was created again

- **WHEN** stream X is deleted and created again while graph-ingest runs, and E's record holds the old generation at a
  sequence at or above F
- **THEN** a request for E, X and F answers `reached` false, and keeps answering false until graph-ingest restarts and
  applies an input of E from the new stream
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_StreamRecreated`

### Requirement: Applied-sequence refusals

graph-ingest SHALL refuse an applied-sequence request with class invalid and code `invalid_request` when the request,
its entity ID or its stream is malformed, its sequence is zero, or it names a stream graph-ingest did not bind in this
`Start`; and with class transient and code `internal` when reading the record or the stream fails, or the stored
record cannot be decoded, the detail then naming the record's key.

#### Scenario: A stream graph-ingest does not consume

- **WHEN** a request names a stream no graph-ingest input port binds
- **THEN** it is refused with class invalid and code `invalid_request`
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Refusals`

#### Scenario: A record that cannot be decoded

- **WHEN** E's stored record for X is three bytes long
- **THEN** a request for E and X is refused with class transient and code `internal`, naming the key
- **AND** the test that verifies this is `TestIntegration_AppliedSequence_Refusals`

### Requirement: One strict query request decoder

`graph.DecodeQueryRequest` SHALL decode a request into the given value and SHALL refuse, with class invalid and code
`invalid_request` naming what it refused: a key the value's type does not define, malformed JSON, and data after the
JSON object. graph-lexical's `search` and graph-embedding's `search` and `similar` SHALL refuse requests as it does.

#### Scenario: An unknown key

- **WHEN** `DecodeQueryRequest` decodes `{"query":"x","min_revison":3}` into a `LexicalSearchRequest`
- **THEN** it returns class invalid, code `invalid_request`, naming `min_revison`
- **AND** the tests that verify this are `TestDecodeQueryRequest` and graph-embedding's `TestHandlersDecodeStrictly`

### Requirement: One refusal for a bad query request

`graph.InvalidQueryRequest` SHALL return the given error with class invalid, code `invalid_request` and the message
"invalid request: " followed by it, keeping it in the chain. `graph.DecodeQueryRequest` SHALL refuse through it, and
it SHALL replace the local `invalidRequest` of graph-index, graph-lexical and graph-embedding; graph-index's
`invalidPredicateQuery` ("invalid predicate query: ") stays its own.

#### Scenario: Class, code and message of a bad request

- **WHEN** `InvalidQueryRequest` is called with an error E
- **THEN** the result is class invalid, code `invalid_request`, message "invalid request: E", and `errors.Is` finds E
- **AND** the test that verifies this is `TestQueryRefusals`

### Requirement: One refusal for an internal query failure

`graph.InternalQueryError` SHALL return the given error with class transient, code `internal` and the message
"internal error: " followed by it, keeping it in the chain. It SHALL replace the local `internalError` of
graph-index, graph-lexical and graph-embedding.

#### Scenario: Class, code and message of an internal failure

- **WHEN** `InternalQueryError` is called with an error E
- **THEN** the result is class transient, code `internal`, message "internal error: E", and `errors.Is` finds E
- **AND** the test that verifies this is `TestQueryRefusals`

### Requirement: graph-index and graph-ingest decode requests strictly

Every verb `graph.QueryVerbs()` declares with responder `graph-index` or `graph-ingest` SHALL refuse a request as
`graph.DecodeQueryRequest` does, before any read. A `predicateList` request with no body SHALL still list every
predicate.

#### Scenario: An unknown key on any of their verbs

- **WHEN** an otherwise valid request on any verb of either responder also holds `min_revison`, or is followed by a
  second JSON value
- **THEN** it is refused class invalid, code `invalid_request`, naming the key or the trailing data
- **AND** the test that verifies this is `TestQueryRequestsDecodeStrictly` in each package

#### Scenario: A predicate list with no body

- **WHEN** a `predicateList` request has no body
- **THEN** it lists every predicate, as `{}` does
- **AND** the test that verifies this is `TestPredicateListEmptyBodyListsAll`

### Requirement: Authority reads accept and ignore `min_revision`

graph-ingest's `entity`, `batch`, `prefix` and `prefixIDs` SHALL accept `min_revision` and SHALL ignore it: they read
the authority, which has no index to catch up. `appliedSequence` SHALL refuse it as an unknown key.

#### Scenario: A revision no write has reached

- **WHEN** a request on `graph.query.entity`, `batch`, `prefix` or `prefixIDs` names a `min_revision` above every write
- **THEN** it is answered as the same request without `min_revision` is
- **AND** the test that verifies this is `TestAuthorityReadsIgnoreMinRevision`

### Requirement: Prefix pages hold every entity that exists throughout

When a caller follows the cursor of `graph.ingest.query.prefix` or `graph.ingest.query.prefixIDs` from the first page to
the end, an entity under the prefix that exists from the first page's request to the last page's reply SHALL be on
exactly one page. An entity created or deleted in between MAY be on one page or on none.

#### Scenario: Entities are overwritten while a caller pages

- **WHEN** a caller follows the cursor to the end while every entity under the prefix is overwritten
- **THEN** each entity is on exactly one page, for `prefix` and for `prefixIDs`
  (`TestIntegration_PrefixPagesHoldEveryEntityThroughout`)

### Requirement: A continued prefix page is cut from the kept listing

graph-ingest SHALL keep at most one sorted key listing for each verb, `prefix` or `prefixIDs`, and each prefix or pattern
asked for. A request with a cursor SHALL be answered from its pair's listing, without listing keys again, while that
listing is available. Otherwise it SHALL list the keys and go on strictly after its cursor. The cursor's format SHALL NOT
depend on whether a listing is kept.

#### Scenario: A walk to the end

- **WHEN** a caller follows the cursor of `prefix` or `prefixIDs`, by prefix or by pattern, to the end, and its listing
  stays available
- **THEN** the keys are listed once (`TestIntegration_ContinuedPagesListOnce`)

#### Scenario: Both verbs walk one prefix at once

- **WHEN** both verbs start listing one prefix, the first to finish asks for its next page while the other is still
  listing, both walks continue to the end, and both listings fit and stay available
- **THEN** the keys are listed once for each verb (`TestStaggeredVerbsListOnceEach`)

#### Scenario: The kept listing is lost

- **WHEN** graph-ingest restarts, or the listing is dropped, between two pages
- **THEN** the next page goes on from the same cursor, and each entity that existed throughout is on exactly one page
  (`TestIntegration_WalkGoesOnAfterRestart`)

### Requirement: A first prefix page always lists the keys

A `prefix` or `prefixIDs` request without a cursor SHALL list the keys, whether or not a listing is kept. It SHALL
replace the listing kept for its verb and prefix or pattern, and that one SHALL NOT be used again, even when the new one
cannot be kept. So no later page is cut from a listing older than its caller's first page.

#### Scenario: A first page after a write

- **WHEN** a listing is kept for a prefix, an entity is created under it, and a request without a cursor follows
- **THEN** the reply counts and shows the entity (`TestFirstPageListsAgain`)

#### Scenario: The new listing cannot be kept

- **WHEN** a listing is kept, and a first page of the same verb and prefix lists more than the budget holds
- **THEN** the next page lists the keys again and does not use the earlier listing (`TestKeptListings`)

### Requirement: Kept listings have an age and a budget

A listing SHALL be available for at most one minute from its start. The kept listings of both verbs together SHALL stay
within an accounting budget of 64 MiB, each key counted as its length plus 48 bytes; to make room, the oldest SHALL be
dropped. A listing that alone is over the budget, or that names fewer than two keys, SHALL NOT be kept.

#### Scenario: A listing grows too old

- **WHEN** a minute has passed since a kept listing started
- **THEN** no page uses it, and it is freed without another request (`TestExpiredListingIsFreed`)

#### Scenario: A prefix over the budget

- **WHEN** the keys under a prefix count for more than 64 MiB and a caller pages it
- **THEN** every page is answered, and each one lists the keys (`TestListingOverBudgetIsNotKept`)

### Requirement: Continued pages may miss changes made after the first page

An entity created after the kept listing started MAY be missing from later pages. `graph.ingest.query.prefixIDs` MAY
return the ID of an entity deleted since. `graph.ingest.query.prefix` SHALL leave such an entity out, and a page whose
entities were all deleted SHALL hold none and SHALL still carry `next_cursor` when keys follow. An entity that a page of
`prefix` holds SHALL be as stored when the page was read.

#### Scenario: Entities are deleted after the first page

- **WHEN** every entity of the second page is deleted after the first page was served, and a third page follows
- **THEN** `prefix` answers the second page with no entities and a `next_cursor`, and following it reaches the end
  (`TestIntegration_PageAfterDeletes`)

### Requirement: A transient refusal with no code means that nothing was done

graph-ingest SHALL send a transient refusal with no code only for a request that arrives before its `Start` has
completed. The one wrapper every mutation passes SHALL give code `internal` to any other transient error that has none.
`graph.ExactEntityReader` and the internal mutation client SHALL return the refusal with no code as an error that
matches `errs.ErrNotStarted` and is still transient, and no other reply as one that matches it.

#### Scenario: A request before Start completes

- **WHEN** a read or a mutation is answered with class transient and no code
- **THEN** the caller's error matches `errs.ErrNotStarted` and `errs.IsTransient` reports true
- **AND** the tests that verify this are `TestExactEntityReaderNamesANotStartedRefusal` and
  `TestClientNamesANotStartedRefusal`

#### Scenario: Another transient refusal

- **WHEN** a read or a mutation is answered with class transient and code `internal`
- **THEN** the caller's error does not match `errs.ErrNotStarted`

#### Scenario: A mutation handler that forgets its code

- **WHEN** a mutation's handler returns a transient error with no code, such as the bare error of an ended context
- **THEN** the refusal is transient with code `internal`, and is counted and logged once under that code
- **AND** the test that verifies this is `TestTransientMutationRefusalAlwaysCarriesACode`

### Requirement: A not-started refusal keeps the typed client's commit state

For a write that graph-ingest refuses because its `Start` has not completed, `projection.ClassifyMutationError` SHALL
still report commit-unknown and class fatal, and its error SHALL match `errs.ErrNotStarted`.

#### Scenario: A typed write before Start completes

- **WHEN** a typed client's write is answered with class transient and no code
- **THEN** its `MutationError` has `Commit` `CommitUnknown` and class fatal, and matches `errs.ErrNotStarted`
- **AND** the test that verifies this is `TestNotStartedWriteStaysCommitUnknown`
