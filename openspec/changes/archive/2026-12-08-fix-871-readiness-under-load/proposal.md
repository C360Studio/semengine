# Proposal: fix-871-readiness-under-load

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:5c6c8549551f

Track: `design` (changes the `graph-readiness` capability's exported metrics, and the issue asks the owner what
`ready` means under load). Closes #871. Milestone `v0.1.0-alpha.15`.

## Why

SemBoids scraped graph-ingest's and graph-index's readiness gauges under a steady 1 Hz load and read `0`
(`building`) in every scrape, though graph-ingest's input was fully drained between bursts. A consumer reading the
scrape cannot tell "keeping up" from "falling behind", which blocks SemBoids' cold-start criterion.

The diagnosis (design § Context) finds no accounting defect. `ready` is a reading taken at one instant: "nothing is
outstanding right now". Under any continuous load an instant inside a burst reads `building`, and here every heartbeat
landed inside a burst because the 5 s heartbeat is a multiple of the 1 s load period. The issue's hypothesis
(lifecycle writes raising graph-ingest's target) does not hold: graph-ingest's `lag` counts messages on its one input
consumer, and at each heartbeat it equals about one second of publishes.

ADR-109 Decision 4 already says what to use instead: `ready` is coverage at the instant, and catch-up is reported as
`lag` and `staleness_ms` (the age of the oldest write not yet applied). The envelope in `GRAPH_STATUS` carries
`staleness_ms`, but the Prometheus gauges do not, so a scrape has no keeping-up signal. That gap is what this fixes.

## What changes

- Every readiness producer (graph-ingest and every producer built on `graph/follower`, graph-index among them)
  exports `semengine_<producer>_staleness_seconds`, the envelope's `staleness_ms` in seconds, from the one projection
  site `readiness.Gauges.Set`.
- The `readiness` gauge's help text and the READMEs say what it means: 1 when the latest producer observation reports
  caught-up coverage, otherwise 0, and it may remain 0 under continuous load; `staleness_seconds` is for assessing lag
  in time, against a bound and period the consumer picks.

What a caller sees change: one new gauge per producer. `ready`, `lag`, the state, the `GRAPH_STATUS` envelope and every
query reply stay as they are.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- `ready` keeps meaning "fully caught up at this instant", as ADR-109 Decision 4 has it; "keeping up" is a separate
  signal, the staleness gauge, and the consumer picks its own bound on it. SemBoids would then judge its cold start by
  staleness staying under its bound, a change in SemBoids (design Open Question 1, option A).
- The new gauge is in seconds (`_staleness_seconds`), Prometheus' base unit, not milliseconds as the envelope's field
  is. It reads 0 when the producer is caught up and NaN when the age is not known, from the moment it is built, so an
  unknown age never reads as fresh: NaN does not satisfy `staleness_seconds < bound` (design D2, Open Question 2).
- graph-index falling genuinely behind late in SemBoids' churn runs (about 500 boids) is reported by the new gauge and
  is not fixed here (design § Context, finding 5).

## Impact

`graph/readiness` (`gauges.go` and its test), the `graph-readiness` spec, the READMEs of graph-ingest, graph-index and
graph-embedding. No envelope, subject, stored format or `go.mod` change. Overlap: #902 (#870, temporal) adds a
follower producer, which gets the gauge through `graph/follower` with no change; it touches none of this change's
files today. Merge order follows the milestone: #902 first, then this branch merges `main` and adds the gauge to any
README #902 added that lists the readiness gauges.
