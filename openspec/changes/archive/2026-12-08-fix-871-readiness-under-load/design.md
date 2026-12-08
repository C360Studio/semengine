# Design: fix-871-readiness-under-load

## Context

SemBoids' qualification runs on `v0.1.0-alpha.11` (evidence archive on C360Studio/semboids#55 at `eeb3c01`, runs
`target-churn-1`, `target-churn-2`, read for this design) scraped graph-ingest and graph-index every 5 s under a 1 Hz
graph load. Both `readiness` gauges read 0 in all 14 scrapes of each run; at 0 Hz they read 1.

**Findings, measured from that archive:**

1. **graph-ingest's `lag` counts messages, not revisions.** graph-ingest is a backlog producer: `lag` is NumPending plus
   NumAckPending summed over its bound JetStream consumers (`processor/graph-ingest/readiness.go:188-248`,
   `graph/readiness/index_status.go:180`). The gauge's help says "in the producer's OWN unit" (`gauges.go:54`); the
   revision reading applies to follower producers only. SemBoids binds one consumer, `graph-ingest-entity-wildcard` on
   `ENTITY`: its `flock.json` at `84eb826` has one `jetstream` input; `graph_mutations` is a request port.
2. **At each heartbeat that lag is about one second of publishes.** ENTITY deliveries between scrapes divided by 5,
   against the lag at the second scrape: churn-1 scrapes 000→001, 235/s and lag 221; 012→013, 510/s and lag 496.
   The lag rises with the boid population (200 → 520), which is the size of each 1 Hz burst.
3. **Each burst drains in about 0.1–0.2 s.** In every `/jsz` sample the consumer's last delivery is at the same
   sub-second phase (`hh:mm:ss.31` in churn-1, `.98` in churn-2) and its ack floor catches it 75–185 ms later; every
   external sample, taken about 0.75 s after a burst, reads 0 pending and 0 ack-pending.
4. **So every heartbeat sampled the inside of a burst.** `ready` is "nothing outstanding at this instant"
   (`graph/readiness/index_status.go:180`). The heartbeat is 5 s (`readiness.DefaultHeartbeat`,
   `watcher.go:86`) and the load period 1 s, a divisor, so the heartbeat meets the load at a fixed phase for the whole
   run: every tick or none lands in a burst. That it landed in the burst in both churn runs (and in the issue's
   no-churn run, which has no archive) points at both tickers starting in the same process start; the ticks'
   sub-second phase is not logged, so that part is not measured.
5. **graph-index, the follower:** early in both runs its lag is also about one second of revisions (churn-1 000→001:
   240 revisions/s, lag 180). Late in both it falls genuinely behind: churn-1 010→013 applied 6,165 revisions while
   7,350 were written; churn-2's lag went 450 → 3,804 → 2,570. That is catch-up at about 500 boids on that host
   (load average 7 on 12 cores), not an accounting fault, and the gauge below would show it.

**The issue's hypothesis does not hold.** Lifecycle writes go to `ENTITY_STATES`, which graph-ingest's lag does not
count, and the lag tracks the burst size, not a running total of lifecycle creates. The sampled evidence is
consistent with burst and heartbeat aliasing and shows no sign of a watermark defect; it does not prove the unlogged
phase or exclude every accounting defect.

**What is already decided.** ADR-109 Decision 4: "A streaming graph is never done catching up"; `ready` is coverage,
reported, never a gate; catch-up is `lag` and `staleness_ms`. The envelope's own doc says "Under continuous write Ready
is false essentially always" (`graph/index_status.go:21`). `staleness_ms` is the age of the oldest write not yet
applied, invariant to write rate (`graph/index_status.go:84-108`). It is in the `GRAPH_STATUS` envelope, but
`Gauges.Set` (`graph/readiness/gauges.go:152`), the one projection to Prometheus, does not project it. SemBoids reads
Prometheus, so it has no keeping-up signal. That gap is the defect.

## Goals and non-goals

Goal: a scrape tells a producer that keeps up from one that falls behind. Non-goals: changing `ready`, `lag`, the
state or the envelope; graph-index's throughput (finding 5); moving the heartbeat's phase (jitter would make the
reading random, not useful); #110's items.

## Decisions

**D1. Keep `ready`; export staleness (Open Question 1, ruled A).** `ready` keeps its decided meaning. The engine
reports sampled coverage and staleness; the consumer chooses its bound and observation period (ADR-084 Decision 1: lag
never defers a consumer that declared no bound). Consumers may assess keeping up from the reported staleness over a
period and bound they choose. This sampled age retains the producer's existing approximation and clock-skew limits; a
small value does not certify all outstanding work or health. Expected readings at the measured 1 Hz load: about one
load period or less (for graph-ingest the newest applied message is from the previous burst; for a follower, the
oldest unapplied write is at most one burst plus `coalesce_ms` old).

**D2. `semengine_<subsystem>_staleness_seconds` (Open Question 2, ruled NaN).** `Gauges.Set` sets it for both gauge
sets
(`NewGauges`, `NewRevisionGauges`), so graph-ingest and every `graph/follower` producer export it with no change at the
producer. Value: 0 when the envelope is `ready`; `staleness_ms / 1000` when `staleness_ms > 0`; NaN otherwise, which
is the envelope's "not known" (`graph/index_status.go:102`: "publishing a bare 0 as 'caught up' is the one way to
turn an unknown age back into a false claim"). The gauge is initialised to NaN when it is built, so before the first
`Set` its default 0 cannot claim freshness. NaN does not satisfy `staleness_seconds < bound`. A consumer accepts only a
present sample satisfying its bound; unknown or missing data is not a pass.

**D3. Say what `readiness` means where it is read.** Its help text becomes "1 when the latest producer observation
reports caught-up coverage, otherwise 0. It may remain 0 under continuous load; use staleness_seconds to assess lag in
time." The observation is the heartbeat's, not the scrape's, and the existing bootstrap and unknown-target rules are
unchanged. The three READMEs that list the readiness gauges add the staleness gauge with the same sentence.

**Proof.** In `graph/readiness/gauges_test.go`: `TestGaugesProjectStaleness`, for both sets: an envelope with
`staleness_ms` 2500 reads 2.5; a `ready` envelope reads 0; a not-ready envelope with `staleness_ms` 0 reads NaN; and,
gathered after registration with no `Set` yet, it reads NaN. It also checks the transitions known → ready → unknown on
one set, and that the `readiness` help names `staleness_seconds`. It fails before the change (no series).
`TestGauges_FullyQualifiedNamesPreserveTheWireContract` and `TestRevisionGaugesExportTheRevisions` gain
`semengine_graph_index_staleness_seconds` in their name lists. Generated checks are not used: the projection is three
branches on two inputs plus the initial value, each named above. Shown able to fail: each case is run against the code
without its branch before the branch is written.

## Options for Open Question 1

- **A (chosen):** keep `ready`, export staleness, the consumer picks its bound (D1). It is what ADR-109 decided,
  needs no new rule in the engine, and is one gauge.
- **B (rejected):** `ready` holds while lag stays bounded and not growing over a window. It changes a published
  field's meaning for every reader (semsource's MCP gateway shows it to agents, ADR-109 Decision 3) and amends ADR-109
  Decision 4 and ADR-066's coverage meaning; the window and bound would be the engine's choice for every consumer.
- **C (rejected):** a separate engine-computed `keeping_up` gauge. The engine still picks the bound, which ADR-084
  Decision 1 leaves to the consumer; it is the staleness gauge plus a threshold the consumer can apply itself.

## Risks

- Staleness compares a NATS server commit time with the local clock; under skew it is off by the skew, as ADR-083
  Decision 3 accepts.
- graph-ingest's staleness is the age of the newest applied message, a floor on the oldest outstanding one
  (`processor/graph-ingest/readiness.go:332-357`), not an inventory of the oldest outstanding message; a floor need not
  rise for every possible backlog pattern.
- The gauge is set once per heartbeat (5 s); a scrape reads the last heartbeat's value, as for every readiness gauge.
- An alert written only as `staleness_seconds > bound` does not fire on NaN; a consumer's acceptance check must
  require a present sample under its bound (D2).

## Overlap and merge order

PR #902 (#870, temporal) builds a new `graph/follower` producer, which gets the gauge with no change of its own; it
changes no file this change does today. The milestone merges #902 first; this branch then merges `main` and adds the
gauge to any README #902 added that lists the readiness gauges.

## Open Questions

1. **Owner:** what `ready` means under steady load. Recommended: option A, keep "caught up at this instant" and export
   staleness as the keeping-up signal, the consumer choosing its bound. Others: B (redefine `ready` over a window), C (an
   engine-computed keeping-up gauge). See "Options for Open Question 1". **Ruled A** by the hold-my-beer judge (codex,
   gpt-6-astra, high) on PR #903, comment 7517555999, with the wording of D1 and D3 above.
2. **Owner:** the unknown age on the gauge. Recommended: NaN, so it can never read as fresh (D2). Other: 0, matching the
   envelope's encoding, with the help text saying a 0 beside `readiness` 0 means "not known". **Ruled NaN** in the same
   comment, with the gauge initialised to NaN before its first `Set` and the comparison wording of D2.
