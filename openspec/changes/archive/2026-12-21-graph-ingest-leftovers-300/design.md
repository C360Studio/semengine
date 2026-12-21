# Design: graph-ingest-leftovers-300

## Context

Issue #300 lists #139's sections B, C, D, F, G and H; the evidence is in #139 at PR #93's line numbers. Each item measured
on `main` at `de04db2b` (paths under `processor/graph-ingest/` unless named):

| Item | State on `main` |
| --- | --- |
| B (metering wrappers, outcome record, query codes) | Done, PR #307 (`572c0ee7`) |
| G, D "file seams" (split `component.go`) | Done, PR #411 (`39a17a95`); `component.go` is 687 lines |
| C1 three boot flags; C3 `handlesMu` (rulings H, I) | Done: no `entityWatchLost`, `handlesMu` or `running` field |
| C2 entity query cache | Remains: `component.go:71`, `:125-140`; `query.go:605-884`. Owner: measure first |
| D fact lane validated twice | Remains: `keyed_ingest.go:281` runs `prepareFactProjection`, then `:320` `ingestEntity` (`ingest.go:75-104`) runs it again and a predicate check its comment says "cannot fire" |
| D two append functions | Done: only `addTriplesLane` (`ingest.go:772`) |
| D dropped revisions | Done (#139 status of 2026-10-09) |
| D `waitForStream` re-implements `pkg/retry` | Remains: `consume.go:184-219` |
| D config defaults (ruling K) | Done: `config.go:69-85`; `Validate` only checks |
| D status counters | Done: `Health`, `DataFlow` read `component.Lifecycle` (`component.go:374-391`) |
| D profile literal and loops | Done: `graph.SourceIndexingProfile` at `ingest.go:305`; one remove, one append helper |
| D repeated shapes (`errs.Wrap*` op names, pre-write sequence, metric constructors) | Remain; optional |
| D plain functions as methods | Done in PR 10; `ingestGuardMem` is read only in `keyed_ingest.go`, as designed |
| D inner `WithTimeout`s | Remain: `query.go:69` (5 s), `:113`, `:230`, `:397` (10 s) |
| D `marshalFittingPrefixPage` | Remains: sizes summed per count (`query.go:510-530`), each entity marshalled twice (`:493`, `:571`) |
| D `DebugStatus` has no reader | Moot: `service/component_manager_http.go:512` reads it |
| F1 append outcome in four maps plus a checker | Remains: `canonical_mutations.go:338-410` |
| F2, F3 replace rule in graph-ingest, 95-line CAS callback | Remain: `canonical_mutations.go:573-612`; `entity_writes.go:165-337` |
| F4 single-caller `deleteEntityAtRevision` | Remains: `ingest.go:694-720`; its one caller `canonical_mutations.go:448` already validated, authorized and checked the revision |
| F5 two refusal types for one rule | Moot: the stream lane stamps from the envelope (`statementRefusal`); the mutation lane uses `graph.ValidateStatementMetadata` (`entity_writes.go:72-77`) |
| F6 "wrote nothing" two ways; F8 `readFound` | Remain: `entity_writes.go:434-514`; `ingest.go:480-506` |
| F9 three poison-clear functions | Remain: `poison_inventory.go:158-191`, one body |
| F12 unreachable fallback; double `NonRetryable`; two fake messages | Fallback not shown unreachable: a subject error need not be classified (`canonical_mutations.go:495-502`), so it stays as the fail-closed default. `entity_writes.go:464` wraps what `natsclient/kv.go:414` wraps again. `keyedIngestTestMsg` (`keyed_ingest_test.go:27`) and `streamLaneMsg` (`statement_metadata_test.go:31`) do different jobs and stay |
| H exported `CreateEntity` | Remains: `ingest.go:408-418` wraps `createEntityWithReceipt` (`:605-692`) and drops its clone and revision; production caller `hierarchyStore.CreateEntity` (`component.go:48`); tests read the revision (`hierarchy_sync_integration_test.go:107`, `:192`) |
| #139 I: a gate test that cannot fail | Remains: `structural_predicate_gate_test.go:284-305` calls `ingestEntity`, whose first step refuses the input before the gate |

Consumers at their local heads call only `graphingest.Register` and `DefaultConfig`. At the pin `8b99efe9` the only
caller of an in-process `CreateEntity` outside graph-ingest is `graph/inference/hierarchy.go:496`, here
`hierarchyStore`.

## Goals / Non-Goals

- Goal: no exported write path past the mutation protocol; close #300 with each item done or left with a reason.
- Non-goal: any change to the mutation or query wire, metrics, readiness or the cache.

## Decisions

### D1. The exported in-process create goes (recommended)

- **Option A (recommended).** Remove `Component.CreateEntity`. The in-process operation becomes
  `birthEntity(ctx, entity) (uint64, error)`, returning the existing atomic create revision without cloning. The
  encoded `createEntity` (`entity_writes.go:125`, shared with `canonical_mutations.go:212`) stays unchanged.
  `hierarchyStore.CreateEntity` refuses a nil context and returns the error, discarding the revision. Both
  hierarchy tests (`hierarchy_sync_integration_test.go:107`, `:192`) compare the returned birth revision with the
  following `Get` and must fail on an intervening second write. No new observer or extra read. Cost: a rename
  across about 64 test call sites. Forecloses: a product creating entities in-process past the mutation protocol.
- **Option B.** Keep it, add a contract line. Keeps a second write entry for products that the entity-write rule
  tells them not to use.

Adopter seam: a caller that type-asserted the component to call `CreateEntity` no longer compiles. Two
replacements behave differently: `pkg/projection.MutationClient.Create` is contract-bound and infers no hierarchy
(`graph-entity-writes` spec, `:331-359`; `pkg/projection/mutation_client.go:113-130`); a Graphable published on
the stream lane gets hierarchy at birth when `enable_hierarchy` is set. None is known.

### D2. Which optional leftovers land here (recommended: five small ones)

- **Option A (recommended).** Prepare once in `applyIngest` before the guard and call `mergeEntityOnLane`
  directly for a fresh input, keeping its failure log; `ingestEntity` goes and projection tests drive the
  preparation boundary or `applyIngest` (`fact_lane_guards_test.go:54-68` relies on filling an empty subject). The
  predicate test seeds a matching applied sequence in a real lane guard and expects Terminate and the predicate
  error before any write: without the preparation the guard would Ack the duplicate (`keyed_ingest.go:102-112`,
  `:281-320`). `waitForStream` uses `retry.DoWithResult` to return the stream's creation time, with the same 30
  attempts and backoff between attempts, returning after the final failure (the loop today also waits 2 s after
  failure 30; `pkg/retry/retry.go:124-177` does not). F4 with the existing mismatch accounting; F9 as one
  revision-bounded `clearEntityPoison(id, proofRev)`; F12's double wrap. Both focused test message fixtures stay
  (`keyed_ingest_test.go:27-72` records calls and heartbeat failures; `statement_metadata_test.go:31-61` carries
  payload, sequence, subject and a settlement channel). Proof: existing tests, plus a mutation check on the
  predicate test.
- **Option B.** Only D1; every other item is left with its reason.

Left under either option, optional under Bounded port scope: F1, F6, F8 reshape the append and replace results
inside the CAS and accounting path, where a mistake is silent; F2, F3 move the replace rule into `graph`, a second
capability; D's repeated shapes are churn without a behaviour; the inner timeouts only shorten the transport's
30 s budget and no consumer has asked for longer; the prefix page's double marshal is unmeasured cost. F12's
fallback stays (Context).

### D3. The cache gets its own issue; #300 closes (recommended)

- **Option A (recommended).** File a `backlog` issue with #300 section C, the owner's 2026-10-18 ruling (measure
  against a workload first) and the `cacheGen` growth note (`component.go:125-140`); this pull request closes #300.
- **Option B.** #300 stays open with section C only.

## Risks / Trade-offs

- D1 breaks compilation for an unknown in-process caller; the upgrade list names the removal.
- D2's retry swap keeps the schedule and drops the wait after the last failure; it stops on the context, as the
  loop did.

## Migration Plan

None for stored state. The pull request body lists `Component.CreateEntity` for the upgrade page.

## Open Questions

- D1, D2, D3: by approval, recommended options as above.
