# Design: remove-readiness-watcher-635

## Context

The judge ruled on #635 (comment 7916700816): drop `Watcher`, `NewWatcher`, `Run`, `Read` and `WaitForFirst`;
retire the Watcher's spec and ledger wording; keep the `GRAPH_STATUS` envelope, publication, keys, heartbeat,
`Reading` and the in-process readiness gate. At `de04db2b` no production code calls the five. Their test callers
are `graph/readiness/watcher_test.go` and one publisher test: `TestPublisher_ValueIsPlainEnvelopeJSON`
(`publisher_test.go:110-124`) decodes the published value through `watcher_test.go`'s harness (`newHarness`,
`fakeEntry`) and `h.watcher.Read()`, so it stops compiling when `watcher_test.go` goes.

`graph/readiness/watcher.go` holds more than the Watcher: the package doc, the key constants, `RuleKey`,
`DefaultHeartbeat`, `BucketSource`, `Reading`, and the unexported `freshnessMultiplier`, `rebindDelay` and
`freshnessWindow`. Production callers of what stays: `DefaultHeartbeat` (`graph/follower/follower.go:384`,
`processor/graph-ingest/readiness.go:20`, `storage/objectstore/input_check.go:16`), `Reading`
(`graph/follower/follower.go:506`), the keys and `RuleKey` (each producer).

## Goals / Non-Goals

- Goal: remove the five exports and everything only they use; say exactly what the wiring requirement still holds.
- Non-goal: any change to the envelope, the publisher, the gauges, the keys, the heartbeat or the gate.
- Non-goal: a replacement watcher. The ruling says none is needed.

## Decisions

### D1. `BucketSource` goes with the Watcher (recommended)

`BucketSource` is exported, and its only use is `NewWatcher`'s first argument (`watcher.go:111-113`, `:186`); its doc
says "The Watcher takes this one method". Nothing else in this repository names it.

- **Option A, remove (recommended).** It describes the Watcher's input and nothing else. Cost: one interface.
- **Option B, keep.** An exported interface with no reader, which is the surface this milestone removes.

### D2. `Reading` keeps its fields; the comments stop describing the Watcher (recommended)

The ruling keeps `Reading`. `EvaluateReadinessGate` reads `Fresh` and `Status`; `Known`, `Age` and `Err` are for a
reader's defer log, and only the Watcher filled them here. A reader in another process builds its own `Reading`
(semmachina's boot check, cited in the ruling), so the fields stay and their comments say what any reader puts there:
`Fresh`, that the reader vouches the envelope is the producer's current one, false meaning unknown; `Known`, that one
has arrived; `Age`, how long ago, by the reader's clock; `Err`, the reader's last failure. The three-heartbeat
freshness rule leaves the comment with the Watcher that applied it (ADR-109 Decision 3 drops it from the contract).

- **Option A, keep the fields (recommended).** No consumer that builds a `Reading` breaks.
- **Option B, drop `Known`, `Age`, `Err`.** Smaller type; any consumer that sets them breaks, for no gain to the gate.

### What the wiring requirement still holds

`NewPublisher` refuses a nil bucket or an empty key, returning no publisher; `Publish` refuses a nil context before
writing. Neither substitutes a default. The scenarios "A publisher with no key" (`TestNewPublisherRefusesIncompleteWiring`)
and "A publish with a nil context" (`TestPublishRefusesNilContext`) stay; "A watcher with no heartbeat" and "Waiting
for the first envelope with a nil context" go with the calls they name. OpenSpec cannot drop a scenario from a
modified requirement, so the delta removes "Readiness wiring is refused, not ignored" and adds the rest back as
"Publisher wiring is refused, not ignored".

### Tests

The Watcher's tests go with it, `TestFreshnessWindow` included. No test is added: nothing that remains changes
behaviour, and the build is what shows no caller is left.

One remaining test changes. In `TestPublisher_ValueIsPlainEnvelopeJSON`, the watcher harness and its synctest block
are replaced by `json.Unmarshal` of `writer.value` into a `graph.IndexStatusResponse`: the test fails on a decode
error and compares the whole result with `tt.status` for both cases. Its key check and forbidden-wrapper check stay,
and the imports it no longer uses go. No substitute watcher, fake delivery or timing is needed. Every other remaining
test is unchanged.

## Risks / Trade-offs

- A consumer branch not yet on `main` could call a removed symbol; it breaks at its next bump, and the pull request's
  upgrade list names each removal.
- `docs/adr/083` and `docs/adr/109` still name the Watcher. ADRs record why a decision was made at the time and are not
  edited; ADR-109 Decision 3 already says nothing in SemEngine reads it.

## Merge order

PR #1069 (#930) edits other rows of `docs/admission-ledger.yaml`. The milestone order puts #930 first; whichever lands
second merges `origin/main`, and the rows do not overlap.

## Migration Plan

None. No stored value changes; a consumer that wants a cached view of a key watches `GRAPH_STATUS` itself.

## Open Questions

- D1: remove `BucketSource` (recommended), or keep it.
- D2: keep `Reading`'s five fields with rewritten comments (recommended), or drop `Known`, `Age` and `Err`.
