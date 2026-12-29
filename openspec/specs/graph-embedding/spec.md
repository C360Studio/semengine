# graph-embedding Specification

## Purpose
The graph-embedding component follows `ENTITY_STATES` and gives every entity an embedding from the embedder a product
registers with it; it does not run at tier 0, where no embedder exists. This capability states when its readiness reports an entity done, how it counts and clears
failures, which configuration it accepts, and what its health reports.

## Requirements

### Requirement: Readiness waits for the second hop

graph-embedding SHALL report an `ENTITY_STATES` revision applied on its `graph-embedding` readiness key only when the
entity's embedding for that revision has reached a terminal outcome (generated, failed, or removed), or hop 1 has
ended it.

#### Scenario: A pending record is not caught up

- **WHEN** an entity revision has a pending record and the Worker has not reported it
- **THEN** the envelope's indexed revision is below that revision (`TestReadinessWaitsForHopTwo`)

### Requirement: A lost Worker watch is a stuck state

When `embedding.Worker.Run` returns while the component is running, graph-embedding SHALL report `Healthy` false with
the stuck state `embedding worker watch lost` until the process restarts.

#### Scenario: The watch is lost

- **WHEN** the Worker's watch ends while the component runs
- **THEN** `Health` is not healthy and names the state (`TestHealthNamesLostWorkerWatch`)

### Requirement: The failed map never moves backwards

graph-embedding SHALL count an entity as failed only for a failure whose source revision is at or above the entity's
latest terminal outcome. A failure with no source revision (a failed entity read, or a failed delete of an
absent entity) SHALL be cleared only by a later successful hop-1 convergence of that entity: a pending record
written, a guarded result that finds it already generated, or the record removed.

#### Scenario: A late failure for an older revision

- **WHEN** revision 7 is generated and then a failure for revision 5 is reported
- **THEN** the entity is not counted failed (`TestFailedMapHistoryMatchesModel`)

#### Scenario: A failure with no source revision

- **WHEN** an entity read fails during repair, and the Worker then reports a generated outcome for that entity
- **THEN** the entity is still counted failed, with reason `entity_read_failed`, until a repair converges the entity
  (`TestStrandedWithoutRevisionClearsOnlyOnConvergence`)

#### Scenario: A repair whose read succeeds but whose write fails

- **WHEN** a stranded entity's repair reads it successfully and the pending write then fails
- **THEN** the entity is still counted failed (`TestRepairConvergesStranded`)

### Requirement: The embedding verbs are served from Start until Stop

graph-embedding SHALL serve `search` and `similar` on the subjects their `graph.QueryVerbs()` rows name, and on no
other subject, from `Start` until `Stop` returns.

#### Scenario: After Stop

- **WHEN** `Stop` has returned
- **THEN** a request on either subject finds no responder (`TestNoResponderAfterStop`)

### Requirement: The embedding verbs answer in the envelope

Each answer SHALL be a `graph.QueryResponse` with producer `graph-embedding` and `indexed_revision` 0, whose `data` is a
`graph.SemanticData` (`embedder_type` naming the registered embedder) or a `graph.SimilarData`. Its `results` SHALL be a
JSON array, its `unreadable_records` the count of undecodable `EMBEDDING_INDEX` records in the request's `scope` (all of
them with no `scope`, and on `similar`), and its `failed_records` the number of entities whose latest embedding failed.

#### Scenario: An empty index

- **WHEN** a `search` request arrives after the first build with no generated record
- **THEN** the reply's `data.results` is `[]` and `indexed_revision` is 0 (`TestSearchAnswersEnveloped`)

### Requirement: Requests are decoded strictly

A `search` or `similar` request holding a key its type does not define, or data after the JSON object, SHALL be
refused `invalid_request` naming what was refused.

#### Scenario: An unknown key

- **WHEN** a `search` request holds a key `SemanticRequest` does not define
- **THEN** it is refused `invalid_request` naming the key (`TestHandlersDecodeStrictly`)

### Requirement: The embedding verbs claim no revision

Both request types SHALL accept `min_revision`. A `min_revision` of 0 SHALL be answered with `indexed_revision` 0; a
`min_revision` above 0 SHALL be refused class invalid, `invalid_request`, never answered.

#### Scenario: A caller asks for its write

- **WHEN** a `search` request, sent directly or through graph-query's `semantic` forward, holds `min_revision` 7
- **THEN** it is refused class invalid, `invalid_request` (`TestMinRevisionAboveZeroRefused`,
  `TestSemanticForwardsMinRevision`)

### Requirement: The limit is bounded

On both verbs a `limit` of 0 SHALL mean 10, a `limit` from 1 to 100 SHALL be used as sent, and any other value
SHALL be refused `invalid_request` naming `limit` and the bound.

#### Scenario: Limit edges

- **WHEN** `limit` is 0, 1, 100, 101 or -1
- **THEN** 0 returns at most 10 hits, 1 and 100 at most that many, and 101 and -1 are refused (`TestSearchLimitEdges`)

### Requirement: Hits are ranked before the limit

Every hit SHALL score above 0. The full match set SHALL be sorted by similarity, then by entity ID, before the limit
applies. The entity `similar` names SHALL never be one of its own hits.

#### Scenario: A query of stopwords only

- **WHEN** `query` embeds to the zero vector, as a query of stopwords only does under the test embedder
- **THEN** the reply's `results` is `[]` (`TestSearchQueryEdges`)

#### Scenario: Ties across the limit

- **WHEN** several entities tie on similarity across the limit
- **THEN** the hits kept are those with the smallest entity IDs among the tied, the same on every run
  (`TestTopKAtTie`)

### Requirement: Search checks its query and scope first

`search` SHALL refuse a blank `query`, and any `scope` element that is not empty and fails
`types.ValidateEntityIDPrefix`, with `invalid_request` before the query is embedded. An empty `scope` element SHALL
match every entity, and `scope` SHALL filter candidates before they are ranked.

#### Scenario: A malformed scope

- **WHEN** `scope` holds a prefix that fails `types.ValidateEntityIDPrefix`
- **THEN** the request is refused `invalid_request` and the embedder's statistics are unchanged
  (`TestSearchScopeEdges`)

#### Scenario: A scope that matches nothing

- **WHEN** `scope` names a prefix no generated record falls under
- **THEN** the reply's `results` is `[]` (`TestSearchScopeEdges`)

### Requirement: Similar needs a generated source vector

`similar` SHALL refuse a malformed `entity_id` with `invalid_request`. It SHALL refuse class invalid, code
`embedding_unavailable`, when the entity has no record, its record is not generated, or its record has no vector. A
source record that cannot be decoded SHALL be refused class invalid with no code.

#### Scenario: Similar to an unknown entity

- **WHEN** `similar` names a well-formed entity ID with no record, or one whose record is pending
- **THEN** it is refused class invalid, code `embedding_unavailable` (`TestSimilarEdges`)

### Requirement: The embedding verbs are withheld until they can answer

Before answering, each verb SHALL ask the follower's `QueryReady`: a lost feed, an incomplete first build or a held
hop-1 failure (`delete_failed`, `pending_write_failed`, `entity_read_failed`) SHALL be refused transient
`index_not_ready`. A Worker failure SHALL NOT withhold an answer, nor SHALL a damaged entity. A vector cache that has
not applied its initial snapshot, or whose watch is lost, SHALL be refused transient `index_not_ready`.

#### Scenario: Before the first build

- **WHEN** a request arrives before the follower's first build is complete
- **THEN** it is refused transient `index_not_ready`, and the same request answers once the build completes
  (`TestQueriesWithheldUntilReady`)

#### Scenario: A hop-1 failure

- **WHEN** the failed map holds one `entity_read_failed` entry after the first build
- **THEN** both verbs are refused transient `index_not_ready` until that entity converges
  (`TestQueriesWithheldUntilReady`)

#### Scenario: A document whose text cannot be extracted

- **WHEN** the failed map holds one `content_error` entry and no hop-1 failure
- **THEN** `search` answers from the other vectors with `failed_records` 1 (`TestWorkerFailureAnswersAndCounts`)

### Requirement: A lost cache watch is a stuck state

A vector cache watch lost while the component runs SHALL be named in `Health` as
`vector cache watch lost; restart the process`, and `Healthy` SHALL be false until the process restarts.

#### Scenario: The cache's watch is lost

- **WHEN** `EMBEDDING_INDEX` is deleted while the component runs
- **THEN** `Health` names the lost cache watch, `Healthy` is false, and both verbs are refused `index_not_ready`
  (`TestHealthNamesLostCacheWatch`)

### Requirement: A body store that hangs frees the Worker's lane

graph-embedding SHALL read an offloaded body through `graph/entitytext`, which gives the read a context that ends 10
seconds after it began; a store that fails after that context has ended returns a deadline error, and a store that
ignores its context is not bounded by it. On a failed read the entity's record SHALL be failed with reason
`content_error`, as any body read failure is today, without withholding the verbs, and the lane SHALL go on to its
next record.

#### Scenario: One hung read on a lane

- **WHEN** a lane holds two pending records whose bodies sit on a store that blocks the first read until its context
  ends, then returns an error that wraps no context error, and serves the second
- **THEN** the first record is failed `content_error` and the second is generated, 10 seconds later
  (`TestHungStoreFreesWorkerLane`, under `testing/synctest`)

### Requirement: graph-embedding runs only with a product's embedder

graph-embedding SHALL embed with the `embedding.Embedder` a product registers through `RegisterWithEmbedder` under a
non-empty name, which SHALL be the type part of the dedup identity. A factory registered by plain `Register` SHALL
refuse construction, class invalid, naming `RegisterWithEmbedder` and tier 1. graph-embedding SHALL refuse at
construction an unknown config key, `embedder_type` among them, and a negative startup wait, naming the key, and SHALL
import no provider module.

#### Scenario: No embedder registered

- **WHEN** graph-embedding is created from a registry filled by `Register`
- **THEN** construction fails invalid, naming `RegisterWithEmbedder` and tier 1 (`TestRegisterWithoutEmbedderRefuses`)

#### Scenario: A product's embedder

- **WHEN** a product registers graph-embedding with its embedder and an entity with text is written
- **THEN** the entity's record is generated from that embedder's vector, `search` embeds the query with it and
  replies the registered name as `embedder_type` (`TestProductEmbedderIsUsed`)

#### Scenario: A removed key

- **WHEN** the config holds `batch_size` or `embedder_type`
- **THEN** construction fails naming the key (`TestConfigRefusesUnknownKey`)

#### Scenario: A negative startup wait

- **WHEN** the config holds `"startup_attempts": -1` or `"startup_interval_ms": -1`
- **THEN** construction fails invalid, naming that key (`TestConfigRefusesNegativeStartupWait`)

### Requirement: The embedder lives from Start to Stop

graph-embedding SHALL build its embedder in `Start` and close it once in `Stop`. A `Start` that fails after building
it SHALL close it, or report both errors and keep it for `Stop`.

#### Scenario: The embedder's lifetime

- **WHEN** a component is built and never started, started and stopped, or its `Start` fails after the build
- **THEN** no embedder is built, one is closed once, or it is closed (else kept and closed by `Stop`)
  (`TestEmbedderClosedOnStop`)

### Requirement: An embedder that hangs frees the Worker's lane

The Worker SHALL give each embedder call a deadline 30 seconds after it begins. A call that fails after that deadline
SHALL fail the record `timeout`, whether or not the embedder's error wraps the deadline, and the lane SHALL go on to
its next record.

#### Scenario: One hung call on a lane

- **WHEN** a lane holds two pending records, the embedder blocks the first call until its context ends, then serves
  the second
- **THEN** the first record is failed `timeout` and the second is generated, 30 seconds later
  (`TestHungEmbedderFreesWorkerLane`, under `testing/synctest`)

#### Scenario: An error that does not wrap the deadline

- **WHEN** the embedder returns a plain error once its call's deadline has passed
- **THEN** the record is failed `timeout`, not `embedder_error` (`TestHungEmbedderFreesWorkerLane`)

### Requirement: A damaged entity is left out and counted

When hop 1 reads a stored value `graph.UnmarshalEntityState` refuses, graph-embedding SHALL report it to the follower,
remove the entity's `EMBEDDING_INDEX` record, and complete the revision. Both verbs SHALL carry `damaged_entities`:
`search` the damaged entities within its `scope`, all when it has none; `similar` all of them. A valid value or a
delete for the key SHALL be applied as for any entity, with no restart.

#### Scenario: Damage stored at start and repaired

- **WHEN** A is embedded, B is stored damaged before the component starts, and later B is written with a valid value
- **THEN** after the first build `search` answers A with `damaged_entities` 1; after the repair B is a hit and the
  count is gone (`TestDamagedEntityLeftOutOfSearch`)

#### Scenario: A valid entity overwritten with damage

- **WHEN** B is embedded and then overwritten with bytes that do not decode
- **THEN** B is no longer a hit and `search` counts 1 (`TestDamagedEntityLeftOutOfSearch`)

### Requirement: Similar to a damaged entity is refused

`similar` whose `entity_id` is damaged SHALL be refused fatal `graph_state_reset_required` with the refusal the
follower recorded, as graph-ingest's entity read refuses it.

#### Scenario: Similar to B

- **WHEN** B is damaged
- **THEN** `similar` with `entity_id` B is refused fatal `graph_state_reset_required`
  (`TestDamagedEntityLeftOutOfSearch`)

### Requirement: Provider failures are retried

On each repair pass graph-embedding SHALL re-drive Worker failures whose reason `embedding.RetryableReason` accepts,
converging the entity on its current `ENTITY_STATES` value as a delivery does; no other failure SHALL be re-driven.
An entity queued after its failure, or seeded failed at Start, SHALL wait for the Worker's outcome before another
re-drive, and SHALL stay counted failed until it,
unless hop 1's own read or write of it fails meanwhile (a known limit, #734).

#### Scenario: A failure the lane leaves alone

- **WHEN** an entity fails `dimension_mismatch` and repair passes run
- **THEN** the embedder is not called for it and it stays failed (`TestRepairRetriesProviderFailures`)

#### Scenario: A retry still waiting

- **WHEN** passes run while a re-driven entity's embedding is still in progress
- **THEN** no second call is made for that entity (`TestRepairWaitsForRedrivenOutcome`)

#### Scenario: A failure seeded at Start

- **WHEN** a pass runs while the Worker's first snapshot is still retrying a failed record found at Start
- **THEN** the lane does not re-drive it and it stays failed with its reason (`TestStartSeedsFailedMap`)

### Requirement: Retries are paced by the provider's answer

A pass SHALL re-drive every retryable failure that is not waiting when, since the previous pass, the Worker stored a
vector for an entity that was failed. Otherwise it SHALL re-drive one: the next after the last re-driven, in entity
ID order. A skipped or deleted outcome SHALL NOT count as a stored vector.

#### Scenario: The provider is still down

- **WHEN** four entities hold retryable failures and no vector was stored since the previous pass
- **THEN** each pass picks one, a different one each time, wrapping in entity ID order (`TestRetryTargets`)

#### Scenario: The provider answers again

- **WHEN** a vector was stored for a failed entity since the previous pass
- **THEN** the pass picks every retryable failure that is not waiting, and the next pass picks one again unless
  another vector was stored (`TestRetryTargets`)

#### Scenario: An outcome without a vector

- **WHEN** the only outcome since the previous pass for a failed entity is skipped or deleted
- **THEN** the pass picks one (`TestRetryTargets`)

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
