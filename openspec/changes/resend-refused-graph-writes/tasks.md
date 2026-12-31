# Tasks: resend-refused-graph-writes

One pull request, #1233. Line numbers are at `main` `14d55d9c`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Judged: <https://github.com/C360Studio/semengine/pull/1233#issuecomment-8262936137>.
  The deltas and the design were corrected after review round 1, so the approval is needed again.

## 1. The change

- [x] 1.1 Both cases of the issue as integration tests in `processor/rule/graph_retry_integration_test.go`, seen to fail
  on the unchanged code: `TestGraphIngestRestartedAloneLosesNoWrite` and
  `TestFirstGraphWriterAppliedLiveKeepsItsWrite`. Check: `notes/evidence.md`, "The two cases".
- [x] 1.2 The refusal before graph-ingest's start has completed can be told from every other (D2):
  `graph/exact_entity.go` and `internal/graphmutation/client.go:162-167` mark it, and the wrapper
  `meteredCanonicalMutation` (`processor/graph-ingest/canonical_mutations.go:37-69`) gives every other transient error a
  code. `ClassifyMutationError` returns what it does today; its comment, which says such an error is never retried,
  names the exception. Check: the tests the `graph-transport-boundary` delta names, seen to fail first where the
  behaviour is new.
- [x] 1.3 `processor/rule`: the wait (D1, D3 to D6), a new file, wired in `Processor.start` (`processor.go:387-435`) and
  `awaitGraphIngest` (`graph_wait.go:44-83`). The triple writer waits at its append and inside its attempt loop
  (`triple_writer.go:62-141`), not around a whole call; the reconcile action inside its loop (`outputs.go:132-143`); the
  lifecycle actions wrap the manager where the executor hands it to them
  (`executor.go:110-114`) and the lookup where it is made (`lifecycle_substitution.go:108-114`), so
  `ExecutionContext.Lifecycle` stays the product's. The three doc comments of D3. Check: the tests of 1.1 and of the
  table below pass, each seen to fail first where the behaviour is new.
- [x] 1.4 Each new assertion shown able to fail with `task mutate:check`, among the wrong changes: a request that may
  have arrived is sent again; the limit counts for each request; a stop does not end the wait; the wait goes around the
  triple writer's whole loop. Check: the verdicts in `notes/1.md`.
- [x] 1.5 Documents, only what is then false or missing: `processor/rule/docs/operations.md:61-78` ("When a graph write
  is still lost", with the core NATS buffer's limit and the order of waiting writes to one named subject), `:359-360` and
  its log table, `entity-watching.md` ("Retries"), `configuration.md:61-62` and `max_live_deliveries` (one sentence),
  `docs/contract.md:166-174`, the doc comments of `Processor.Start` and `awaitGraphIngest`, and the ledger rows. Check:
  `task docs:check`, `task ledger:diff`.
- [x] 1.6 The pull request body carries the release note, the reply that gains code `internal` included. Check: the body.
- [ ] 1.7 Check: `task verify` passes on a clean tree. At `523ca55c`, after the fixes of review round 1, every gate but
  `spec:check` passed; that one fails until 0.1 is ticked again.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive resend-refused-graph-writes` in one documents-only commit, syncing the spec deltas.
  Check: `task spec:check`.

## Tests the tasks name

| Behaviour | Test drives |
| --- | --- |
| each kind of write | graph-ingest down, one firing for each of `add_triple`, `remove_triple`, `update_triple`, `reconcile_predicates`, `lifecycle_transition` with and without a named workflow, `lifecycle_complete`, `lifecycle_fail`, a product action's `AddTriple`, and the skip at a cap; graph-ingest starts; the write is stored and the action before it ran once |
| the lifecycle lookup of a rule's conditions | an entity rule with a lifecycle condition is evaluated while graph-ingest is down: it fires once graph-ingest answers |
| D2, what is sent again | table on the fake clock: no responder, not connected and not started are sent again; a timeout, an unreadable reply, a coded transient refusal, a revision mismatch and an ended context are not |
| D3, attempts | `TestTripleWriterRetries`, remove and update: four mismatches, no responder on the next read, recovery, a fifth mismatch; the last mismatch returns after exactly five conditional writes, though a sixth would succeed. The same with the fifth write, not its read, refused. The reconcile action in `TestReconcileRun`: five calls that meet a mismatch, one refused call among them |
| D3a, a repeated call | a workflow action whose read is answered and whose write is refused: one write in the end; a reconciler of two writes whose second is refused: the group ends as wanted; a product action finds the manager the product registered |
| D4, the limit | fake clock: two waiting requests and one limit; a third after it is sent once; nothing is sent at or after the limit, whenever a request joined; a success, and a refusal in a reply, each let a later outage wait again, a refusal made in this process, a lost connection and a reply from before the outage do not; a start that gave up counts as past the limit. `TestTripleWriterSeesEachReply`, and with a real graph-ingest `TestEachOperationTellsTheWaitOfItsReply`: a refusal made here after an answered read lets it wait again, for the triple writer, the reconciler and the lifecycle manager |
| D5, a stop | real server, graph-ingest down: `Stop` begins while a write waits, and returns; the failure is counted and the record saved. Fake clock: the work's context ends during a wait |
| D6, what is said | the two Warn lines, once each for one outage |

Generated checks are not used: the wait has three states and one input, the last request's outcome, and the table
drives every step between them.
