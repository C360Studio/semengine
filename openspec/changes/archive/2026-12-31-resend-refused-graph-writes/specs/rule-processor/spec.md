# rule-processor delta

## ADDED Requirements

### Requirement: A graph request graph-ingest did not take is sent again

When a graph operation a rule makes through the processor fails with proof that graph-ingest did nothing for its
request, the processor SHALL make that operation again until graph-ingest takes it or the wait ends. No earlier action
of the list SHALL run again, later ones SHALL run after it, and the action SHALL count once towards its firing cap.

#### Scenario: graph-ingest restarts alone

- **WHEN** the rules run throughout, graph-ingest stops, 20 entities that match a rule wait on its stream, and it
  starts again
- **THEN** each of the 20 holds the statement the rule writes, and the `publish` before it in the list ran once for each
- **AND** the test that verifies this is `TestGraphIngestRestartedAloneLosesNoWrite`

#### Scenario: A first graph-writing rule applied live

- **WHEN** no rule could write the graph at `Start`, the first one that can is applied while graph-ingest is down, and
  it fires before graph-ingest answers
- **THEN** once graph-ingest answers, the entity holds the rule's statement, and an earlier `publish` of the list ran once
- **AND** the test that verifies this is `TestFirstGraphWriterAppliedLiveKeepsItsWrite`

### Requirement: What proves that graph-ingest did nothing

The proof SHALL be one of: the client was not connected, no responder took the request, or graph-ingest refused it
because its start had not completed, an error that matches `errs.ErrNotStarted`. That error SHALL be proof also where
the typed client reports the commit as unknown. An operation that failed in any other way, one whose request may have
arrived included, SHALL NOT be made again for it.

#### Scenario: A request that may have arrived

- **WHEN** a write's request gets no reply before its timeout
- **THEN** it is sent once and fails, as `TestGraphRetry` verifies
- **AND** the failed action is logged and counted, as `TestFailedActionContinues` verifies for every failed action

### Requirement: Which graph operations wait

The operations SHALL be the triple, reconcile and workflow actions, a product action's `AddTriple`, the
`rule.action.capped` statement, and the engine's lookup of an entity's lifecycle state. A request a product action makes
over its own connection, or by calling the lifecycle manager it is given, is not one. That manager SHALL be the one the
product registered.

#### Scenario: Each kind of graph write

- **WHEN** a rule holding a `publish` and then a triple, reconcile or workflow action, or a product action that calls
  `AddTriple`, fires while graph-ingest is down, and graph-ingest then starts
- **THEN** the write is stored, and the `publish` ran once
- **AND** the test that verifies this is `TestEachGraphWriteWaitsForGraphIngest`

#### Scenario: A lookup for a rule's conditions

- **WHEN** an entity rule whose condition reads the lifecycle phase is evaluated while graph-ingest is down, and
  graph-ingest then starts
- **THEN** the rule fires once
- **AND** the test that verifies this is `TestLifecycleLookupWaitsForGraphIngest`

#### Scenario: A product action asks for its manager

- **WHEN** a product action runs in a pack registered with a lifecycle manager
- **THEN** `ExecutionContext.Lifecycle` is that manager
- **AND** the test that verifies this is `TestProductActionGetsItsOwnManager`

### Requirement: A call the processor repeats is safe to repeat

The doc comments of `rule.LifecycleManager`, `projection.PredicateReconciler` and `SetPredicateReconciler` SHALL say
that the processor can make a call again for one action, and that a repeated call must be safe: it commits at most one
graph write, or writes that end in the same state when they are made again. One call of the engine's own lifecycle
manager or mutation client SHALL commit at most one graph write. It can send more than one, after a mismatch.

#### Scenario: The write after a read is refused

- **WHEN** a workflow action's read is answered, its write finds no responder, and graph-ingest then answers
- **THEN** the entity moves once, by one committed write
- **AND** the test that verifies this is `TestEachGraphWriteWaitsForGraphIngest`

#### Scenario: A product's reconciler that writes twice

- **WHEN** a product's reconciler writes the group, its second request, which clears another source's statement, finds
  no responder, and graph-ingest then answers
- **THEN** the entity holds the rule's statement once and not the other source's
- **AND** the test that verifies this is `TestReconcilerOfTwoWritesIsRepeated`

### Requirement: The wait for a graph request is limited for each outage

The wait SHALL end `startup_attempts` × `startup_interval_ms` after the outage's first refusal, or after 15 s for a pack
with no entity input, for all requests of the pack together. From then on each request SHALL be sent once. A reply from
graph-ingest, a refusal other than "not started" included, SHALL end the outage, and nothing else. A pack
whose `Start` gave up SHALL begin past the limit. One Warn SHALL be logged when an outage begins to hold requests and
one when its limit has passed.

#### Scenario: graph-ingest stays away

- **WHEN** two writes are refused for longer than the limit, and a third follows
- **THEN** the first two fail when the limit passes, with nothing sent after it, and the third fails after one request,
  as `TestGraphRetry` verifies
- **AND** a write that fails past the limit is logged and counted, as `TestStartGivenUpSendsWritesOnce` verifies

#### Scenario: A later outage

- **WHEN** graph-ingest replies to a request after an outage that passed its limit, once with success and once with
  `entity_not_found`, and a later write is refused
- **THEN** the later write waits again
- **AND** the test that verifies this is `TestGraphRetry`

#### Scenario: A reply the operation's error does not show

- **WHEN** past the limit graph-ingest answers an operation's read, the operation is then refused in this process, as a
  remove of another source's statement or a transition the workflow does not have, and a later write is refused
- **THEN** the later write waits again; after an operation refused before anything was sent it does not
- **AND** the test that verifies this is `TestEachOperationTellsTheWaitOfItsReply`

#### Scenario: A failure without a reply

- **WHEN** a waiting request is sent again and its connection is lost, and a later write is refused past the limit
- **THEN** the later write is sent once
- **AND** the test that verifies this is `TestGraphRetry`

#### Scenario: A start without graph-ingest

- **WHEN** `Start` waited its limit in vain and a rule then writes the graph
- **THEN** the write fails after one request
- **AND** the test that verifies this is `TestStartGivenUpSendsWritesOnce`

### Requirement: A graph request stops waiting when input stops

Once the processor has stopped taking input, a waiting graph request SHALL fail with its last error, and none SHALL
begin to wait, so `Stop` does not wait for graph-ingest. A waiting request SHALL also fail once the context of its work
ends.

#### Scenario: Stopping during an outage

- **WHEN** a rule's write waits for graph-ingest and `Stop` begins
- **THEN** the write fails, logged and counted, the record is saved, and `Stop` returns
- **AND** the test that verifies this is `TestStopEndsTheWaitForGraphIngest`

#### Scenario: A delivery that ends

- **WHEN** a waiting request's context ends
- **THEN** the request fails without another attempt
- **AND** the test that verifies this is `TestGraphRetry`

## MODIFIED Requirements

### Requirement: A pack that can write the graph waits for graph-ingest at Start

When an enabled rule of the live set `Start` finds can write the graph, `Start` SHALL take no input and start no cron
rule before graph-ingest has answered a request. Only a reply from graph-ingest SHALL count as an answer, and not one
that refuses the request as transient. A request that gets no reply SHALL NOT count, whatever the class of its error.

#### Scenario: graph-ingest answers later than the rule processor starts

- **WHEN** the processor starts over a stored entity its graph-writing rule matches, while graph-ingest has no
  responder and then refuses requests as not started
- **THEN** no rule fires until graph-ingest answers, and the rule then fires once for the entity

#### Scenario: A firing cap reached before a restart

- **WHEN** graph integration is on, a rule with `rerun_on_recovery` whose only action is a `publish` with
  `max_iterations` 1 has published for an entity, and the processor restarts before graph-ingest answers
- **THEN** once graph-ingest answers, the entity holds the `rule.action.capped` statement once, and nothing is published
  again

#### Scenario: A stored rule writes the graph

- **WHEN** the pack's file rules cannot write the graph, a rule stored for it can, and the config manager and then the
  processor start before graph-ingest answers
- **THEN** no rule fires until graph-ingest answers, and the stored rule's statement is then written

#### Scenario: A first graph-writing rule applied live

- **WHEN** no enabled rule could write the graph when `Start` checked the live set, and the first writer was applied
  after that check, before graph-ingest answers
- **THEN** `Start` does not wait for it; its writes wait as "A graph request graph-ingest did not take is sent again" says
