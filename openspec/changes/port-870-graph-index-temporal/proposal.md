# Proposal: port-870-graph-index-temporal

Approved-by:

Track: `design` (adds the `graph-index-temporal` capability; changes `component-lifecycle` and
`component-registration`). Closes #870, #110 and #109. Milestone `v0.1.0-alpha.15`, first unit
(#870 -> #871 -> #110 -> #109).

## Why

graph-query's `temporal` verb has no responder. At the pin the index is 4,025 lines with its own component shell and
eight defects; worst, one hour's entities share one stored value that stops accepting writes at about 10,800, so later
entities vanish from every answer. It is also the last writer of a free-text health status (#110's last item).

## What changes

- `processor/graph-index-temporal` lands as a plug-in on `graph/follower` with `component.Lifecycle`, answering
  `graph.temporal.query.range` once its build has caught up, publishing its own readiness key, with strict
  configuration (`time_resolution`, `workers` and `batch_size` refused).
- The index is kept in memory and rebuilt on every start, as spatial's is, so `TEMPORAL_INDEX`,
  `TEMPORAL_INDEX_REVERSE` and their catalog rows go (D1).
- An entity is indexed at its observation time, else its write time; an observation that cannot be read is counted,
  not guessed (D2). A reply lists matches earliest first with their times and says what it left out (D3).
- A request needs both times, start not after end, at most 1,000 results, bounded at 5 seconds (D4); `component`
  gains one named list of health words (D6).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The temporal index lives in memory and is rebuilt at every start** (recommended), instead of in two storage
  buckets. Your rule of 2026-12-07 makes indexes internal, so this can be reversed later with no change callers see.
  No index write can fail, so entities can no longer vanish when one hour holds too many. The cost: every start reads
  every stored entity again, and memory holds every entity, since every entity has a write time. This changes one
  line of the processor-shell decision record (D1).
- **An entity is placed at its observation time when it has one, else at its last write** (recommended), as at the
  pin; an observation that cannot be read, or is not a real date, now leaves the entity out and is counted, where the
  pin silently used the write time or a date in 1970 (D2).
- **An answer lists the earliest matches first, each with its time, and counts what it left out** (recommended): a
  flag when the limit cut it, the entities whose stored value does not decode, and a new count of entities whose
  observation cannot be read (D3).
- **A request must give both times, start not after end, and at most 1,000 results** (recommended), 100 when none is
  named; a search past 5 seconds is refused (D4).
- **Three old settings are refused at start** (the time resolution, the worker count and the batch size), and two
  copies of the temporal index in one configuration are refused (D5).
- **A component's health word is one of three: running, degraded or stopped** (recommended), declared once as a named
  list, so a component that builds its own report from free text no longer compiles; the words on the wire do not
  change (D6). This is the last item of #110.
- **A degraded component still answers 503 on the component health endpoint** (recommended), as today, agreeing with
  the readiness endpoint; the alternative, 200 with the word degraded, would say the process is fine while readiness
  says it is not (D7).
- **One pull request carries the port and the health words** (recommended), as #870 asks (D8).

## Impact

New package (about 650 production and 1,300 test lines), one admission-ledger row, the `graph-index-temporal` spec;
`component` (one type, three constants, one field's type); `graph` (one hit field, one reply field, two constants
removed); `graph/readiness`, `vocabulary` (one constant each); `graph/kvcatalog` (two rows removed); graph-ingest and
objectstore (one comparison each); docs naming the responder absent. semconnect edits two config files; consumer
components with a `string` status variable change its type. No `go.mod` change. Merge order: before #903.
