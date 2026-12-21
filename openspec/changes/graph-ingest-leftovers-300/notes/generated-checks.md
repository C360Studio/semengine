# Notes: generated checks and the rulings in code

## Generated checks: decision

This change touches histories that `docs/testing.md`, "Decide whether generated checks are needed", names: the order of
validation and the redelivery guard (replay), a retry loop, and the repair order of a delete against a concurrent
write. It adds no generated check. Fixed examples cover each, for these reasons.

- **Replay and late inputs.** The order rule is unchanged: `applyIngest` still validates, then judges the guard, then
  applies late or fresh (`processor/graph-ingest/keyed_ingest.go:276-331`). `TestPropLateInputsMatchInOrderApplication`
  (`late_input_prop_test.go:180`) already generates delivery orders, repeats and late inputs for valid candidates
  through `processIngest` and checks them against an in-order oracle; it passes unchanged. What this change moves is
  where an invalid candidate is refused, which has one interacting case: a malformed input whose sequence the guard
  already holds. Without validation first the guard would Ack it as a redelivery. That one case is the named example
  `TestIngestEntity_InvalidPredicate_NothingPersisted` (`structural_predicate_gate_test.go:286`), shown able to fail
  by the mutant that skips the validation. A generator over valid histories cannot reach it, and malformed inputs
  never reach the guard, so no ordering among them matters.
- **Retry.** `waitForStream` (`consume.go:185`) now hands its loop to `pkg/retry.DoWithResult`; it keeps no state
  between attempts and has one outcome per attempt (found or not). The schedule, cancellation between and during
  attempts, and no wait after the last are `pkg/retry`'s, proven there (`retry_test.go:39` all attempts fail, `:62`
  context cancellation, `:90` backoff timing, `:117` max delay, `:141` with result;
  `retry_edge_cases_test.go:37` ended context). The integration tests that start before their stream exists exercise
  the call site.
- **Delete against a concurrent write.** The only order that matters is a write landing between the handler's read and
  its delete. `TestCanonicalDeleteFenceHoldsAgainstAWriteAfterItsRead` (`canonical_mutations_test.go:768`) puts that
  write there deterministically and now also requires no processing error; the lost reply after the server deleted
  the key is `TestIntegration_UnconfirmedDeleteClearsPoison` (`unconfirmed_write_integration_test.go:112`), which
  requires one. Both are shown able to fail (round-1 mutations, below). A pre-read mismatch, a missing key and a
  poisoned key take separate branches already covered by named tests; none depends on order beyond that one window.

## Rulings in code

| Ruling (judged at `sha256:87ee50c75609`) | Code |
| --- | --- |
| D1: `Component.CreateEntity` removed | gone from `processor/graph-ingest/ingest.go`; ledger row "Removed:" (`docs/admission-ledger.yaml`, graph-ingest row) |
| D1: `birthEntity` returns the atomic create's revision, no clone | `ingest.go:562`, its `return committedRev, nil` |
| D1: encoded `createEntity` unchanged | `entity_writes.go:125` (not in the diff) |
| D1: hierarchy store refuses a nil context, discards the revision | `component.go:50-56` |
| D1: both hierarchy tests compare the returned revision and fail on a second write | `hierarchy_sync_integration_test.go:121`, `:207`; mutation in `notes/1.1.md` |
| D2: prepare once in `applyIngest`, merge directly, keep the logs | `keyed_ingest.go:281`, `:322-331`; `ingestEntity` gone |
| D2: predicate test against a seeded real lane guard, Terminate before any write | `structural_predicate_gate_test.go:286-318`; mutation in `notes/2.1.md` |
| D2: `retry.DoWithResult`, 30 attempts, same backoff, no wait after the last | `consume.go:185-212` |
| D2: delete handler calls `deleteEntity`, mismatch accounting kept | `canonical_mutations.go:448-462` |
| D2: one revision-bounded poison clear | `poison_inventory.go:164` |
| D2: inner `NonRetryable` removed; both message fixtures kept | `entity_writes.go` append callback; `keyed_ingest_test.go:27`, `statement_metadata_test.go:31` unchanged |
| D3: cache issue filed and linked before close | #1079; PR body |

## Round 1 mutations

Run with `task mutate:check`, one run each:

- `c.lifecycle.CountError()` added in the initializer of the delete's mismatch check
  (`canonical_mutations.go:452`): `TestCanonicalDeleteFenceHoldsAgainstAWriteAfterItsRead`, `-expect-text "after a
  lost race, want 0"`: verdict `detection`.
- The delete's `c.lifecycle.CountError()` removed (`canonical_mutations.go:457`), with `GOFLAGS=-tags=integration`:
  `TestIntegration_UnconfirmedDeleteClearsPoison`, `-expect-text "a delete whose reply was lost is one processing
  error"`: verdict `detection`.
