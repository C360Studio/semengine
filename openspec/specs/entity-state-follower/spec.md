# entity-state-follower Specification

## Purpose
The entity-state follower (`graph/follower`) watches `ENTITY_STATES` on behalf of one index, tracks how far that index
has applied what it saw, publishes the index's readiness, and declares a lost feed. graph-index is its first adopter
(ADR-108 Decision 2; archived change `2026-10-27-setup-04a-04-graph-roots-graph-index`, design D3).

## Requirements

### Requirement: Open waits for ENTITY_STATES within a bound

`follower.Open` SHALL try `ENTITY_STATES` up to `StartupAttempts` times, `StartupInterval` apart (zeros mean 30 and
500 ms). Each lookup SHALL use a 5 s context. A held write may delay it past 5 s and the end of `Open`'s context.
A failed wait SHALL leave nothing open and return the context error if it ended the wait, else a transient error naming
the bucket and last lookup error. Missing inputs or negative waits SHALL fail as invalid before waiting. The status key
sets the gauges' subsystem.

#### Scenario: A missing input

- **WHEN** `Open` is given a nil context, a nil client, an empty status key, a nil `Deliver` or a nil `Failed`
- **THEN** it returns an invalid-class error at once and waits for nothing
- **AND** the test that verifies this is `TestOpenRefusesMissingInputs`

#### Scenario: The bucket never appears

- **WHEN** `Open` is called and `ENTITY_STATES` does not exist
- **THEN** `Open` returns a transient error naming `ENTITY_STATES` after the bounded wait, and no watcher exists
- **AND** the test that verifies this is `TestFollowerOpenRefusesAbsentBucket`

#### Scenario: The client is not connected

- **WHEN** `Open` is called with a client that is not connected and every lookup fails
- **THEN** `Open` returns a transient error that matches `natsclient.ErrNotConnected`

#### Scenario: The server does not answer a lookup

- **WHEN** a lookup that no held write delays gets no answer for 5 s, as when the server denies it, and attempts remain
- **THEN** that lookup ends and `Open` makes the next one, also when `Open`'s context has a later deadline

#### Scenario: The context ends during the wait

- **WHEN** `Open`'s context is cancelled, or its deadline expires, while `ENTITY_STATES` does not exist
- **THEN** `Open` returns no follower and an error matching the context's error with `errors.Is`, `context.Canceled`
  for cancellation and `context.DeadlineExceeded` for the expired deadline, for which `errs.IsTransient` holds and
  which does not report the bucket as unavailable
- **AND** the test that verifies this is `TestFollowerOpenReturnsTheContextsEnd`

#### Scenario: A zero wait takes the default

- **WHEN** `Open` is given a zero `StartupAttempts` and a zero `StartupInterval`
- **THEN** it waits for the bucket at most 30 times, 500 milliseconds apart
- **AND** the test that verifies this is `TestStartupWaitDefaults`

#### Scenario: A negative wait

- **WHEN** `Open` is given a negative `StartupAttempts` or `StartupInterval`
- **THEN** it returns an invalid-class error at once and waits for nothing
- **AND** the test that verifies this is `TestOpenRefusesMissingInputs`

### Requirement: Run stops when its context ends and leaves nothing

`Follower.Run` SHALL run on the caller's goroutine until its context ends, then return with no watcher, ticker or
goroutine of its own left. It SHALL refuse a nil context. It SHALL publish the envelope once at once and then every
`readiness.DefaultHeartbeat`, on a goroutine `Run` joins, so a blocked `Deliver` never delays a heartbeat.

#### Scenario: Run's context ends

- **WHEN** `Run`'s context is cancelled
- **THEN** `Run` returns nil and no goroutine it started is still running
- **AND** the test that verifies this is `TestFollowerRunReturnsAndLeavesNothing`

### Requirement: Run returns only after the watch's delivery closes

After stopping the watch, `Run` SHALL wait until the watch's delivery closes, for at most 5 s, then return nil, or
the watch's `Stop` error when it says more than that the watch was already gone. When the 5 s run out, it SHALL return
an error saying the delivery did not close after `Stop`. Changed: the wait had no bound (#454).

#### Scenario: A backlogged watch at cancellation

- **WHEN** `Run`'s context is cancelled while nats.go's watch delivery is blocked on a full updates buffer
- **THEN** `Run` returns nil only after that delivery has ended
- **AND** the test that verifies this is `TestFollowerRunReturnsAndLeavesNothing`

#### Scenario: The watch's delivery never closes

- **WHEN** the watch is stopped and its update channel stays open, as at nats.go v1.55.0 when the watch's context
  ends, or its connection closes, after nats.go subscribes and before it installs the handler that closes the channel
  (no goroutine is then left to join; on every other path the wait ends when nats.go's delivery ends)
- **THEN** the wait returns, after 5 s of its clock, an error saying the delivery did not close after `Stop`
- **AND** the test that verifies this is `TestStopWatchGivesUpOnADeliveryThatNeverCloses`

### Requirement: Every delivered revision reaches the watermark first

The follower SHALL pass each delivered revision, update or delete, to its watermark before it calls `Deliver` with it.
`Indexed` SHALL return the watermark's floor, which follows the watermark's rules for accepted revisions.

#### Scenario: A delivered revision not yet completed

- **WHEN** revision R of key K is delivered and accepted, and no `Complete(K, R2)` with R2 at or above R has been called
- **THEN** `Indexed` is below R

### Requirement: The initial build completes at the snapshot's revision

At the end-of-snapshot marker the follower SHALL fix the bootstrap target at the highest revision observed. The
bootstrap latch SHALL set once the floor reaches that target, or the envelope reads ready, and SHALL never clear.

#### Scenario: Writes continue during the replay

- **WHEN** writes keep arriving after the marker and the floor reaches the fixed target
- **THEN** the latch is set although the live target is higher
- **AND** the tests that verify this are `TestFollowerSnapshotEndSetsBootstrapTarget` and `TestLatchBootstrap_ContinuousWrite`

### Requirement: A lost feed is declared

When the watch cannot start, its update channel closes while `Run`'s context is live, the watermark refuses a
delivered revision, or a heartbeat finds `ENTITY_STATES`'s backing stream created after the one `Open` bound, the
follower SHALL report the lost feed through `Stuck`, `degraded` in the next envelope and `index_not_ready` from
`QueryReady`, and SHALL keep publishing. The state SHALL hold until the process restarts.

#### Scenario: The update channel closes

- **WHEN** `ENTITY_STATES` is deleted while `Run` runs
- **THEN** `Stuck` names the lost feed and the next envelope's state is `degraded`
- **AND** the test that verifies this is `TestFollowerDeclaresLostFeed`

#### Scenario: The bucket is recreated

- **WHEN** `ENTITY_STATES` is deleted and created again while `Run` runs
- **THEN** within one heartbeat `Stuck` names the lost feed, although the update channel stays open

#### Scenario: A revision delivered out of order

- **WHEN** the watch delivers revision 5 and then revision 3
- **THEN** `Stuck` names the lost feed and `QueryReady` returns `index_not_ready`
- **AND** the test that verifies this is `TestFollowerDeclaresLostFeedOnOutOfOrderDelivery`

### Requirement: A restored stream is a declared limit

The follower's documentation SHALL declare that a backing stream restored with the creation time `Open` read may go
undetected as a lost feed: a declared limit, not a promise, as in `graph-ingest-recovery`.

#### Scenario: Delete and restore inside one stall window

- **WHEN** `ENTITY_STATES` is deleted and restored with its original creation time before the watch resumes
- **THEN** a lost feed is not promised to be reported

### Requirement: The envelope

The follower's envelope SHALL be `ComputeIndexStatus` over the floor, the commit time `IndexedAt` returns with it and
the bucket's last sequence, with these overrides: a target of 0 after the snapshot marker reads ready; a `Failed()`
count above zero, or a recorded damaged entity, reads not ready, `degraded`, and is carried in `failed_count`, which
is `Failed()`'s count plus the damaged count; a failed target read reads `degraded`, which `Stuck` SHALL name
until a read succeeds.

#### Scenario: Unresolved writes

- **WHEN** `Failed()` returns 2 and the floor has reached the target
- **THEN** the envelope reads `ready` false, state `degraded`, `failed_count` 2

#### Scenario: A damaged entity

- **WHEN** `Failed()` returns 0, one damaged entity is recorded and the floor has reached the target
- **THEN** the envelope reads `ready` false, state `degraded`, `failed_count` 1 and `failed_reasons`
  `{"damaged_entity": 1}` (`TestEnvelopeCountsDamagedEntities`)

#### Scenario: A failed target read

- **WHEN** the follower's read of `ENTITY_STATES`' last sequence fails, as it does while NATS is down
- **THEN** the envelope reads `degraded`, `Stuck` names the failed status read and the feed is not lost, and after
  the next successful read `Stuck` no longer names it

### Requirement: Failure reasons

When the `Failed()` count is above zero, the envelope SHALL carry in `failed_reasons` the per-reason counts the same
`Failed()` call returned with the count, and, while any damaged entity is recorded, `damaged_entity` with their
number; with neither it SHALL carry no reasons. The envelope SHALL carry no entity ID.
`Failed()` SHALL return a map the follower owns (the plug-in keeps no reference to it). The envelope SHALL NOT carry
`first_failure_at`.

#### Scenario: Failures with reasons

- **WHEN** `Failed()` returns count 3 and reasons `{"timeout": 2, "delete_failed": 1}` while outcomes are reported
  concurrently
- **THEN** the published envelope has `failed_count` 3 and those `failed_reasons`, under `-race`
  (`TestEnvelopeCarriesFailedReasons`)

#### Scenario: A plug-in with no reasons

- **WHEN** `Failed()` returns a count and `nil` reasons, as graph-index does, and no damaged entity is recorded
- **THEN** the envelope has no `failed_reasons` (`TestGraphIndexEnvelopeUnchanged`)

### Requirement: Degraded when nothing completes

The envelope SHALL read `degraded` when the floor has been behind the target for 30 s with no `Complete` call; time
spent caught up (an empty graph after the snapshot included) SHALL NOT count, and a held low revision with later
completions within 30 s SHALL NOT read `degraded`.

#### Scenario: A held low revision while later revisions complete

- **WHEN** one revision is not completed for more than 30 s while later revisions keep completing
- **THEN** the envelope reads `ready` false and is not `degraded` (`TestHeldLowRevisionWithProgress`)

#### Scenario: Nothing completes

- **WHEN** the floor is behind and no revision completes for more than 30 s
- **THEN** the envelope reads `degraded` (`TestNoCompletionsReadsDegraded`)

#### Scenario: Falling behind after a long time caught up

- **WHEN** the floor has been at the target for more than 30 s with no completion and a new write arrives
- **THEN** the first reading behind is `building`, not `degraded` (`TestNoCompletionsReadsDegraded`)

### Requirement: A plug-in may narrow which failures withhold queries

`follower.Config` SHALL have an optional `Withhold func() int64`. When it is set, after the first build `QueryReady`
SHALL refuse transient `index_not_ready` for failures only while `Withhold` returns above 0; before the first build
the gate SHALL keep reading the envelope, which reads `Failed`. When it is nil, `QueryReady` SHALL use the count
`Failed` returns, as before. The envelope and `Stuck` SHALL keep reading `Failed`.

#### Scenario: A failure the plug-in does not withhold on

- **WHEN** `Failed` returns count 1 and `Withhold` returns 0 after the first build
- **THEN** `QueryReady` returns nil, while the envelope reads `failed_count` 1 and `Stuck` names it
  (`TestWithholdNarrowsQueryReady`)

#### Scenario: No Withhold

- **WHEN** `Withhold` is nil and `Failed` returns count 1
- **THEN** `QueryReady` refuses transient `index_not_ready`, as for graph-index (`TestGraphIndexWithholdUnchanged`)

### Requirement: An entry carries the delivered value

`Entry.Value` SHALL be the value the watch delivered for `Entry.Revision`, and nil for a delete or purge marker. It
SHALL be valid only for the duration of `Deliver`; a plug-in that keeps it copies it. A plug-in that re-reads current
truth at apply time SHALL NOT apply `Value` (ADR-108 D4); a plug-in that applies `Value` SHALL ignore a delivery at or
below the revision it last applied for that key.

#### Scenario: Two writes to one key

- **WHEN** a key is written twice and both revisions are delivered
- **THEN** each entry's `Value` is the bytes written at its revision (`TestEntryCarriesDeliveredValue`)

### Requirement: A keys-only follower delivers no values

A plug-in that sets the `Config` keys-only field SHALL receive every entry with `Value` nil and `Bytes` 0, while `Key`,
`Revision` and `Deleted` stay as they are without it, and SHALL read the entity itself.

#### Scenario: Keys only

- **WHEN** the keys-only field is set, and a key is written, deleted and purged
- **THEN** each entry has `Value` nil and `Bytes` 0, the delete and the purge arrive with `Deleted` true, revisions
  ascend, and the initial build completes (`TestKeysOnlyEntriesCarryNoValue`)

### Requirement: The follower checks delivery order

Delivery order is what the watch delivers: nats.go does not promise ascending revisions across keys. The follower
SHALL check each revision against the highest observed and, on a revision at or below it, declare the feed lost and
still deliver the entry with its value.

#### Scenario: A revision out of order

- **WHEN** the watch delivers revision 5 and then revision 3
- **THEN** `Stuck` names the lost feed, and the second entry is delivered with revision 3's value
  (`TestFollowerDeclaresLostFeedOnOutOfOrderDelivery`, extended)

### Requirement: Stuck names unresolved failures without assuming their kind

When `Failed` returns a count above zero, `Stuck` SHALL name the count as unresolved failures and, when `Failed`
returns reasons, each reason with its count.

#### Scenario: A plug-in with reasons

- **WHEN** `Failed` returns 2 with reasons `{"refused_entity": 2}`
- **THEN** `Stuck` holds one sentence naming 2 unresolved failures and `refused_entity` 2 (`TestStuckNamesReasons`)

### Requirement: A damaged entity is recorded per key and cleared by its repair

The follower SHALL record a damaged entity when the plug-in reports one: the key, the revision the plug-in read and
the refusal `graph.UnmarshalEntityState` returned, one entry per key at the highest reported revision. It SHALL drop
the entry when the plug-in completes a higher revision of that key, or when a delete or purge of that key is delivered
above it. No report SHALL stop the follower or refuse every query.

#### Scenario: Report, then repair

- **WHEN** the plug-in reports key B damaged at revision 5, then completes B at revision 5, then at revision 7
- **THEN** B is recorded after the first two calls and not after the third
  (`TestDamagedEntityClearsOnHigherCompletion`)

#### Scenario: A delete clears it

- **WHEN** B is recorded at revision 5 and a delete of B is delivered at revision 6
- **THEN** B is no longer recorded (`TestDamagedEntityClearsOnDelete`)

#### Scenario: Any history

- **WHEN** generated sequences over a few keys are applied: reports, completions at the reported revision, below it
  and above it, and deletes
- **THEN** a key is recorded exactly when some report of it is at or above every later completion and delete of it,
  checked against a reference model with the seed and the completed runs recorded (`TestPropDamagedSetFollowsLatestEvent`)

#### Scenario: A completion below the report

- **WHEN** the plug-in reports B at revision 7, the revision its read found, and then completes revision 6, the one
  delivered
- **THEN** B stays recorded (`TestDamagedEntityClearsOnHigherCompletion`)

### Requirement: A failed read can hide a damaged entity until its repair

A plug-in that completes a higher revision of a damaged key without reading a valid value for it, after a failed read,
clears the entry; it SHALL be recorded again when the plug-in's repair reads the value. This is a declared limit.

#### Scenario: A failed read, then the repair

- **WHEN** B is recorded at revision 5, the plug-in completes revision 6 after a failed read, then its repair reads
  B's damaged value at revision 6 and reports it
- **THEN** B is not recorded after the completion and is recorded after the report
  (`TestDamagedEntityClearsOnHigherCompletion`)

### Requirement: A report says whether it is new

A report SHALL return whether it newly recorded the key. The plug-in SHALL count one error in `ErrorCount` for each
report that newly records a key, and none for a report of a key already recorded.

#### Scenario: The same damage read twice

- **WHEN** the plug-in reports B, then reports B again at the same revision after a repair pass reads it
- **THEN** the first report returns true and the second false, and `ErrorCount` rose by 1
  (`TestDamagedEntityCountsOneError`)

### Requirement: A damaged entity never withholds a query

A recorded damaged entity SHALL NOT make `QueryReady` refuse, before or after the first build, and SHALL NOT count in
`Withhold`. The plug-in completes a damaged revision, so the first build completes with damage stored.

#### Scenario: Damage stored at start

- **WHEN** `ENTITY_STATES` holds a value that does not decode when `Run` starts, and the plug-in reports and completes
  it
- **THEN** `QueryReady` returns nil once the floor reaches the snapshot's revision
  (`TestFollowerServesPastDamagedReplay`)

### Requirement: The plug-in reads what is damaged

The follower SHALL answer, at any time, the number of recorded damaged entities, all of them or those an ID filter
keeps, and, for one ID, the refusal recorded for it or nil.

#### Scenario: Count and refusal

- **WHEN** B and C are recorded and the filter keeps IDs under B's prefix only
- **THEN** the count is 2 unfiltered and 1 filtered, B's refusal is fatal `graph_state_reset_required` naming B, and
  A's is nil (`TestDamagedCountAndRefusal`)

### Requirement: Stuck names the damaged entities

While any damaged entity is recorded, `Stuck` SHALL hold one sentence with the count, the first 10 IDs in sorted order
each with its reason, the number not named, and the repair: write a valid value for the key or delete it.

#### Scenario: Eleven damaged entities

- **WHEN** 11 entities are recorded
- **THEN** `Stuck` names 11, the first 10 IDs with reasons, 1 more, and the repair (`TestStuckNamesDamagedEntities`)

### Requirement: An entry says whether it came from the replay

Each `Entry` SHALL carry `Replay bool`, true when the watch delivered it before the end-of-replay marker and false
after, with or without the keys-only field. Plug-ins that do not read it SHALL see no other change.

#### Scenario: Replay then live

- **WHEN** two keys are stored, the follower runs, the end-of-replay marker is observed consumed, and a third key is
  then written
- **THEN** the two stored keys' entries have `Replay` true and the third's false, for a follower with values and for
  a keys-only follower
- **AND** the test that verifies this is `TestEntryMarksReplay`

### Requirement: A completion can keep recorded damage

`Follower.CompleteUnread(key, revision)` SHALL advance the watermark for `revision` and count the completion without
clearing damage recorded for `key`; `Complete` keeps clearing damage below the completed revision.

#### Scenario: An unread completion

- **WHEN** `key` is reported damaged at revision 10 and `CompleteUnread(key, 11)` is called
- **THEN** the watermark covers revision 11 and `Stuck` still names `key`; a later `Complete(key, 12)` clears it
- **AND** the test that verifies this is `TestCompleteUnreadKeepsDamage`

### Requirement: An owner's query verbs are served from the verb table

`follower.ServeQueries` SHALL subscribe one handler to the subject of every `graph.QueryVerbs` entry whose responder
is the one given, in table order, and to no other subject. Before any subscription it SHALL refuse, class invalid, a
responder no verb names, a handler name not among its verbs and a verb with no handler, naming each. When a
subscription fails, it SHALL return that error with every subscription made. Then it SHALL log one "query handlers
registered" record listing the subjects.

#### Scenario: Every declared verb is served

- **WHEN** `ServeQueries` is called with a handler for each verb declared for a responder
- **THEN** a request on each declared subject reaches its handler, the logged subjects equal the table's subjects for
  that responder, and one subscription per subject is returned
- **AND** the tests that verify this are `TestServeQueriesServesTheDeclaredVerbs`,
  `TestGraphLexicalServesExactlyTheDeclaredVerbs`, `TestGraphIndexServesExactlyTheDeclaredVerbs` and
  `TestVerbsServeTableSubjects`

#### Scenario: A declared verb with no handler

- **WHEN** `ServeQueries` is called with no handler for one declared verb
- **THEN** it returns an error naming the verb and its subject and no subscription, and a request on another declared
  subject of that responder gets no responder
- **AND** the test that verifies this is `TestServeQueriesRefusesAMissingHandler`

#### Scenario: A subscribe fails part way

- **WHEN** a subscription fails after earlier subjects of the responder were subscribed
- **THEN** `ServeQueries` returns that error together with every subscription already made
- **AND** the test that verifies this is `TestServeQueriesReturnsSubscriptionsMadeBeforeAFailure`

#### Scenario: A responder no verb names

- **WHEN** `ServeQueries` is called with a responder that no `graph.QueryVerbs` entry names
- **THEN** it returns an invalid-class error naming the responder and no subscription
- **AND** the test that verifies this is `TestServeQueriesRefusesAnUnknownResponder`

#### Scenario: A handler no verb declares

- **WHEN** `ServeQueries` is called with a handler for each verb of a responder and one more handler under a name that
  is not one of that responder's verbs
- **THEN** it returns an invalid-class error naming that handler and the responder, and no subscription, and a request
  on a declared subject of that responder gets no responder; when several handler names are not the responder's
  verbs, which one the error names is unspecified
- **AND** the test that verifies this is `TestServeQueriesRefusesAnUndeclaredHandler`

### Requirement: The follower's input port has one definition

`follower.InputPort` SHALL return the input definition named `entity_watch`, a kv-watch of every `ENTITY_STATES` key
with no history.

#### Scenario: The default input

- **WHEN** a component's default configuration takes `InputPort()`
- **THEN** `CheckInputs` accepts it
- **AND** the test that verifies this is `TestCheckInputs`

### Requirement: CheckInputs admits one full watch of ENTITY_STATES

`follower.CheckInputs` SHALL accept a list of input definitions holding exactly one kv-watch of every
`ENTITY_STATES` key with no history, under any name, plus only the inputs the caller's admit function accepts; a nil
admit function SHALL accept none. Any other input SHALL be refused with an invalid-configuration error naming the
port, and a list with no full watch SHALL be refused, naming `ENTITY_STATES`.

#### Scenario: The one input

- **WHEN** `CheckInputs` is given `InputPort()`, or the same watch under another name
- **THEN** it returns nil
- **AND** the test that verifies this is `TestCheckInputs`

#### Scenario: An input the follower does not read

- **WHEN** `CheckInputs` is given an input that does not resolve, a second full watch, a watch with a key filter or
  history, a watch of another bucket, or a store read with a nil admit function
- **THEN** it returns an invalid-configuration error naming that port
- **AND** the test that verifies this is `TestCheckInputs`

### Requirement: A query position checks readiness, then the revision, then counts

`(*Follower).QueryPosition` SHALL, in this order: refuse as `QueryReady` refuses; read the indexed revision; refuse a
`min_revision` above it (class transient, code `revision_not_reached`, `indexed_revision` in the detail); and count
the damaged entities the given filter keeps, all when it is nil. It SHALL return a position holding that revision and
count.

#### Scenario: A min_revision above the floor

- **WHEN** a position is asked with `min_revision` 6 at indexed revision 5
- **THEN** it is refused, class transient, code `revision_not_reached`, detail `indexed_revision` 5
- **AND** the tests that verify this are `TestQueryPositionRefuses`, graph-index's `TestMinRevisionBoundary` and
  graph-lexical's `TestSearchMinRevisionBoundary`

#### Scenario: Not ready wins over an unmet min_revision

- **WHEN** a position is asked with `min_revision` above the indexed revision while `QueryReady` refuses
- **THEN** it returns `QueryReady`'s refusal (`index_not_ready`), not `revision_not_reached`
- **AND** the tests that verify this are `TestQueryPositionRefuses` and graph-index's `TestMinRevisionBoundary`
  (`not-ready-first`)

### Requirement: A query reply claims only what it read

`Position.Reply` SHALL answer the data in the `graph.QueryResponse` envelope with the follower's status key
(`Config.Key`) as the wire's `producer` and the position's revision, and `damaged_entities` the larger of the position's
count and the same filter's count at reply. A `Position` not made by `QueryPosition` SHALL be refused with
`graph.InternalQueryError`. graph-index's verbs and graph-lexical's `search` SHALL answer through it, each with a status
key equal to its responder name.

#### Scenario: The revision is the one read before the handler's read

- **WHEN** a follower with status key K takes a position at indexed revision 5 and the floor reaches 7 before the
  reply
- **THEN** the reply's `indexed_revision` is 5 and its `producer` is K
- **AND** the tests that verify this are `TestQueryPositionOrder`, graph-index's
  `TestQueryResponseCarriesIndexedRevisionAndProducer` and graph-lexical's `TestSearchWithheldUntilBuilt`

#### Scenario: Damage counted before and after the read

- **WHEN** X is recorded damaged before the position is taken and cleared before the reply, or Y is recorded after
  the position is taken and before the reply
- **THEN** the reply's `damaged_entities` is 1 in each case
- **AND** the test that verifies this is `TestQueryPositionOrder`

#### Scenario: A filter counts only what it keeps

- **WHEN** A under a prefix and B outside it are recorded damaged, a position is taken with a filter keeping that
  prefix, A is cleared, and C outside the prefix is recorded before the reply
- **THEN** `damaged_entities` is 1: A, counted before; neither B nor C
- **AND** the test that verifies this is `TestQueryPositionOrder`

#### Scenario: A zero position

- **WHEN** `Reply` is called on a `Position` that `QueryPosition` did not return
- **THEN** it returns class transient, code `internal`, and no reply
- **AND** the test that verifies this is `TestQueryPositionRefuses`
