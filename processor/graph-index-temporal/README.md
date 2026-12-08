# graph-index-temporal

An index of when entities happened. It follows `ENTITY_STATES` through `graph/follower`, keeps every entity's time in
memory, and answers one query verb: the entities whose time lies in a range. It needs no external provider, so a
tier 0 composition can run it.

The index is rebuilt from `ENTITY_STATES` on every start and writes no bucket. Callers reach temporal data only
through the query verb below, never by reading an index.

## The time rule

Each entity is indexed at one time, chosen in this order:

1. **The observation predicate.** An entity holding `time.observation.recorded` (`vocabulary.TimeObservationRecorded`)
   is indexed at the latest of its usable values: *event time*, when the thing was observed. Emit this predicate to
   have an entity found by when it happened.
2. **The write time.** An entity holding no such value is indexed at its `UpdatedAt`, when it was last written.

A *usable* value is either a string that `time.Time` decodes from JSON (RFC 3339, such as
`2026-12-08T09:30:00.25+01:00`) or a finite number of Unix seconds, its fraction kept. Either must fall in years 0 to
9999 in UTC, the zone the index keeps and the reply writes, so that every time it holds can be written in a reply.
NaN, the infinities, a number such as `1e19`, a year past 9999, `true`, `null` and a date with no time of day are not
usable.

An entity has an *unusable time* when it holds the predicate but none of its values is usable, or when it holds no
predicate and its `UpdatedAt` is zero. Such an entity is in no answer and is counted in every reply's
`unusable_times`, because its time is unknown and is never guessed: an entity whose observations are all unusable is
not placed at its write time instead.

When an entity holds a usable observation beside an unusable one, the unusable one is ignored and the entity is
indexed at its usable one. So a malformed later observation leaves the entity at its earlier time. Each such entity is
counted in the gauge `ignored_observations`, so the skip is visible.

A moved entity is answered only at its new time, and a deleted one leaves the index.

## Query verb

The verb `graph.temporal.query.range` is on `graph.temporal.query.*`, declared in `graph.QueryVerbs()` with responder
`graph-index-temporal`, and replies with a `graph.QueryResponse` whose data is a `graph.TemporalData`. graph-query
forwards its `temporal` verb to it when its `temporal_enabled` key is true.

The request is a `graph.TemporalRangeRequest`: `start_time`, `end_time` (RFC 3339), `limit` and `min_revision`. It
matches an entity whose time t satisfies `start_time` <= t <= `end_time`, both ends included, to the nanosecond.

A request is decoded strictly: an unknown key is refused by name. Every refusal of the request itself is class
invalid, code `invalid_request`, before the index is asked, whatever its state.

- **Times.** `start_time` and `end_time` are required: one that is absent, `null` or the zero time is refused, naming
  the key. A `start_time` after `end_time` is refused. No range is too wide: a query's cost follows the entities held,
  not the range.
- **Limit.** 0 means 100; 1 to 1,000 is used as given; anything else is refused.
- **Time bound.** No handler answers with results once 5 s have passed since it was called, or once its caller's
  context has ended; it is refused transient `internal`, naming the bound. The handler checks last, after building its
  reply; the scan also stops early, checking every 4,096 entities. Waiting for the index's read lock, sorting and
  building the reply do not watch the bound, so a refused query can run a little past 5 s.

A query is answered only once the initial build has caught up; before that, and while the feed is lost, it is refused
transient `index_not_ready`. A `min_revision` above the indexed revision is refused transient `revision_not_reached`,
with the indexed revision in the detail, and never waited for. The reply's `indexed_revision` is read before the index,
so it is a lower bound on what the reply reflects.

## What a reply says it left out

- `results` holds the `limit` matches with the earliest times, ties by smallest entity ID, in that order, each with its
  `entity_id` and its indexed `time` in UTC.
- `truncated` is true exactly when more entities matched than `results` holds.
- `unusable_times` counts every entity with an unusable time, whatever the range.
- The envelope's `damaged_entities` counts the entities whose stored value does not decode.

`truncated` false and both counts 0 together say nothing was left out. A damaged entity or an unusable time never
withholds an answer: the rest are answered and the count says what is missing.

`time` shows the order; it is not a paging cursor. A next range starting at the last `time` repeats the entities at
that time, and one starting just after it skips any the reply left out at that time.

## Configuration

| Key | Default | Meaning |
| --- | --- | --- |
| `ports` | the two inputs below | port configuration |
| `startup_attempts` | 0, the follower's 30 | attempts to wait for `ENTITY_STATES` at start |
| `startup_interval_ms` | 0, the follower's 500 | milliseconds between those attempts |

Any other key is refused at construction, naming it, among them `time_resolution`, `workers` and `batch_size`. A
negative startup wait is refused. The inputs are the follower's `entity_watch` (a kv-watch of every `ENTITY_STATES`
key) and the required nats-request input `temporal_queries` on `graph.temporal.query.*`, interface `graph.temporal` v1.
A configuration without that input, with it changed, or with `ports.outputs` is refused. The declared input lets the
composition check see the verb's responder, so two instances in one configuration are refused at boot.

## Readiness and metrics

The component publishes its readiness envelope to `GRAPH_STATUS` under `graph-index-temporal`, the responder its verb
names. Beside the follower's readiness gauges it reports, on the injected metrics registry:

- `semengine_graph_index_temporal_indexed`, labelled `source`: `observed` for entities indexed by an observation,
  `write_fallback` for those indexed at their write time. The second shows how many producers still write no
  observation.
- `semengine_graph_index_temporal_unusable_times`: entities with an unusable time.
- `semengine_graph_index_temporal_ignored_observations`: entities indexed at a usable observation that also hold one
  the index cannot use.

## Limits

- Memory holds one revision for every `ENTITY_STATES` key delivered since start, deleted keys included, and a time
  for every live entity with an observation or a write time; it grows until restart, and each instance holds its own.
  At 1,000,000 keys, each with a time, the index added about 242 MiB.
- Every start replays every stored value, so time to ready grows with the store: about 4.5 s at 1,000,000 keys on an
  Apple M3 Pro with NATS in Docker.
- A query tests every timed entity, with no ordering by time, and new deliveries wait while it scans.
- A reply holds at most 1,000 entities and offers no cursor, so a caller cannot page past a cut range, and more than
  1,000 entities at one time can never all be returned.
