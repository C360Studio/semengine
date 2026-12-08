# Design: port-870-graph-index-temporal

Issues #870, #110 (item 3), #109. Base `3540c525`. Pin `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`. Ledger row: new,
`processor/graph-index-temporal`, disposition `adapt`. Inventory: `inventory.md` (no independent inventory review
yet); probes: `notes/probes.md`.

## Context

- **The pin** (`inventory.md` §1-3): 4,025 Go lines (1,573 production). Its own shell and watch loop
  (`component.go:168-806`); every entity of one hour in one stored value, rewritten whole on each update, plus a
  reverse map (`:976-1182`); a bare-array reply (`query.go:41-87`). Tests pass shuffled and under `-race` (P1).
  Defects: one hour's value fails at 10,812 entities and the entity is silently lost, `Healthy` false until restart
  (P4); limit cut by write order, unmarked (P5); `day` answers nothing (P6); NaN, infinite and huge numbers indexed at
  absurd or unreachable times (P8); sub-second times lost (P9); loose requests (P10); an unusable observation silently
  replaced by write time (P12); a sticky free-text `reset_required` status (P15); unknown config keys (P17).
- **Already here**: the `range` row and `TemporalHit`, `TemporalData`, `TemporalRangeRequest`
  (`graph/query_verbs.go:111-112`, `graph/query_search_types.go:94-115`), the two bucket constants and catalog rows
  (`graph/constants.go:24-29`, `graph/kvcatalog/kvcatalog.go:180-183`, no reader), graph-query's `temporal_enabled`
  forward (`processor/graph-query/query.go:37`, `:164-165`), the follower pieces, and the spatial port as the model.
- **Status words** (`inventory.md` §5): `component.Lifecycle.Health` is the only writer of `HealthStatus.Status` and
  writes `running`, `degraded` or `stopped`; two components compare the word `"stopped"`; carried tests call
  `healthy`/`degraded`/`unhealthy` its valid values. `reset_required` is already gone as a state (ADR-109 amendment).
- **Fable read** (task 1.2; claude, Fable 5.2, at f4913fa4, PR #902 comment 7518445818): no blocking finding;
  agrees with D1, D6 (one type, three constants, no list function or decode check until something reads the word),
  D7 and D8. Folded: paging on ties (D3), the ignored-observation count (D2, D5), the question asked about D6 (Open
  Questions, Migration Plan), merge order (Issues), the `TemporalRangeRequest` comment (task 3.1), the number-range
  check (task 4.2). Not taken: one spelling for the key (optional); the port follows spatial's two literals and a test.
- **Consumers** (`inventory.md` §9): semconnect registers and composes the component with keys this port refuses and
  calls no verb; consumer components build `HealthStatus` from a `string` variable.

## Goals / Non-Goals

Goals: the #870 Definition of Done, #110 item 3, temporal's half of #109; P4-P17 fixed. Non-goals: a "recent" or
"time bucket" verb (advertised at the pin, never built); fusion's temporal sub-query (fusion here carries none); the
readiness meaning #871 asks about (PR #903).

## Decisions

**D1. Where the index lives.** The owner's rule (2026-12-07, on #869): an index is internal to the graph family;
callers outside it use the query verbs, never an index bucket. **(in memory, rebuilt on every start, recommended)** As
spatial's: each entity's indexed time, filled from the follower's deliveries (apply `Entry.Value`, ignore a delivery at
or below the revision held for the key), removed on a delete or a damaged value; both buckets, their constants and
catalog rows go. No write can fail or drift, so P4 cannot happen, and no reverse map, retry or repair loop exists.
Cost: every start replays every stored value, and every entity is indexed (graph-ingest stamps `UpdatedAt` on each
write), so memory holds a time and a revision per `ENTITY_STATES` key, more than spatial's measured 120 bytes per key.
Marked `// shortcut:`, trigger: a measured time to ready that delays readiness (task 4.2 measures at 1,000,000 keys).
Combined with graph-lexical and spatial, which hold the same per-key revision in memory, a process running all three
holds three maps of every key and replays the store three times at each start. Extracting the shared revision guard
(the third copy, #888) is optional under Bounded port scope and not scheduled here. Changes ADR-108 Decision 6's
"buckets unchanged" (owner question). **(carry the buckets, fixed)** P4 forces a new key
shape, one key per entity (ADR-065's composite keys); writes through `UpdateWithRetryRead` or plain puts, the reverse
map kept in step, graph-index's failed set and repair loop, a sweep of rows the replay did not see, two `kv-write`
outputs and the `component-registration` bucket requirements. About twice the code, writes that can fail and a copy
that can drift; faster to start only if built keys-only. **(nothing)** P4-P17 carried. Seam: none for a caller.

**D2. Which time an entity is indexed at.** **(recommended)** The pin's precedence and its rule for several values,
with no guessing: an entity holding `time.observation.recorded` (a new `vocabulary.TimeObservationRecorded`, read by
this component) is indexed at the latest of its usable values, as the pin does (pin `component.go:937-952`, P13), and
has an *unusable time* when none is usable: left out, counted (D3). A usable value is an RFC 3339 string as
`time.Time` decodes it, or a finite number of Unix seconds, fraction kept; either inside years 0 to 9999 in UTC, the
zone the index keeps and the reply writes, so the time can be written in a reply (stdlib probe). An entity without the
predicate is indexed at `UpdatedAt`; one whose `UpdatedAt` is zero too (no writer here leaves it so: graph-ingest
stamps every write) is counted unusable rather than dropped silently. Pin changes: an entity whose observations are
all unusable no longer falls back to write time (P12), NaN and infinities are not indexed (P8), fractions kept (P8,
P9). Kept from the pin: an unusable value beside a usable one is ignored, so a malformed later observation leaves the
entity at its earlier usable one (P18); one source holds several values by appending or by replacing with a set
(`openspec/specs/graph-entity-writes/spec.md:26-42`), and the latest usable one wins. The skip is declared: an
entity indexed by a usable observation while holding an unusable one is counted in the gauge `ignored_observations`
(D5).
**(every value usable, else unusable)** Stricter, as spatial
treats two latitudes; it drops entities the pin answers. **(pin as is)** Silent
fallback and absurd times stay. **(write time only, as `TemporalRangeRequest`'s doc says "changed")** Drops event time,
which the pin added deliberately. Seam: a producer that writes nothing is indexed at write time, as at the pin; the
gauge split (D5) shows how many.

**D3. What a reply says.** **(recommended)** `results` are the `limit` matches earliest first, ties by entity ID, each
with its indexed `time` (new `TemporalHit.Time`), which shows the order and promises no paging. Both bounds are
inclusive and there is no cursor: a next range starting at the last time repeats the entities at it, one starting after
it skips the rest at it, and when more than 1,000 entities share one time the rest can never be returned. Today every
write has its own time and no consumer writes the observation predicate; `// shortcut:` in the handler, trigger: the
first caller that pages (the upgrade is a cursor on time and entity ID, which the order supports). `truncated` when more
matched; the envelope's `damaged_entities`; and a new `TemporalData.UnusableTimes` (`unusable_times`, not `omitempty`),
every entity with an unusable time or none, whatever the range: such an entity cannot be placed in any range. The verb
stays ready while it counts (ADR-084 D4, pin `:116`). **(as spatial: smallest IDs, no time)** No new hit field; a caller
narrows a cut range by halving it blind. Seam: `truncated` false, `unusable_times` 0 and `damaged_entities` 0 together
say nothing was left out.

**D4. Request rules.** `graph.DecodeQueryRequest`, then checks, then `QueryPosition`, then the read, then
`Position.Reply`. `start_time` and `end_time` are required: absent or `null` decodes to the zero time (stdlib probe), so
a zero time is refused naming the key; a start after the end is refused; both ends are inclusive, to the nanosecond.
`limit`: 0 means 100, 1 to 1,000 used, else refused, as spatial's. Every refusal is invalid `invalid_request`, before
the position. No range is too wide: a query's cost follows the held entities, not the range. A handler never answers
with results 5 s after its call (pin 10 s, `query.go:45`) or after its caller's context ends: it is refused transient
`internal`. As spatial's does, the read stops early when it sees the context has ended
(`processor/graph-index-spatial/index.go:200-216`), and one final check after the reply is built, the last step,
refuses whatever ended the context later, so a test can reach it; the read lock, the sort and building the reply may
run past the bound. Any grouping or prefilter the developer adds must answer exactly as the
plain rule `start <= t <= end`, shown at one nanosecond either side of each bound and of each group edge. A query may
delay deliveries for its own duration; task 4.2 measures that wait (`// shortcut:`, trigger: a wait that delays
readiness).

**D5. Component shape.** As spatial's (`component/README.md` § New component): `component.Lifecycle`;
`follower.Open` with `Key: readiness.KeyGraphIndexTemporal` (new, `"graph-index-temporal"`; ADR-108 Decision 7);
`Failed` (0, nil); `follower.ServeQueries` with `graph.ResponderGraphIndexTemporal`. The key and the responder are two
constants that must be equal, since the reply's producer comes from `Config.Key`: one package constant `key` feeds
`Config.Key` and the registration name, `TestKeyIsResponder` asserts `readiness.KeyGraphIndexTemporal ==
graph.ResponderGraphIndexTemporal`, and `TestReplyProducerIsResponder` checks a real reply and the published key.
`component.DecodeConfig`; keys `ports`, `startup_attempts`, `startup_interval_ms`; `time_resolution`, `workers` and
`batch_size` refused by name; negative waits and any `ports.outputs` refused. Inputs: `follower.InputPort()` and the
required `nats-request` input `temporal_queries` on `graph.temporal.query.*` (`graph.temporal` v1), so composition
refuses a second instance (#885's fix). `Health` over `Stuck` (no error-count term, ADR-109 D2). Gauges on the
injected registry: `indexed` with label `source` (`observed`, `write_fallback`; the pin's split, kept as the ledger
for retiring the fallback, pin `README.md:112-113`), `unusable_times` and `ignored_observations` (D2).

**D6. The status vocabulary (#110 item 3).** **(a named type, recommended)** `component.HealthState` with
`HealthRunning`, `HealthDegraded`, `HealthStopped` (`running`, `degraded`, `stopped`, the words on the wire today);
`HealthStatus.Status` takes that type; `Lifecycle.Health` and the two `"stopped"` comparisons use the constants. The
model is `graph.IndexState` and its closed set (`graph/index_status.go:139-160`). Wire unchanged. A component that
keeps its status word in a `string` variable no longer compiles; an untyped literal still does, so "only `Lifecycle`
builds `HealthStatus`" stays a review rule. One type and three constants only: the word's readers here are two
components asking their own shell whether it is stopped, so no list function or decode check until something reads
it. The consumer edits it forces are a migration note (owner rule 2026-11-02, PR #504; Migration Plan).
**(constants, field stays `string`)** The same list and the same in-repo writer; no edit outside, and
no compile signal for a variable holding another word. **(reuse `health`'s words)** Changes the wire and calls a
stopped component `unhealthy`. **(nothing)** The list lives only in a doc comment. Seam: a component author who
delegates to `Lifecycle` (every one here) changes nothing; one who builds its own report gets a compile error naming
the field's type.

**D7. A degraded component on `/components/health`.** **(503, as today, recommended)** `FromComponentHealth` keeps
reading `Healthy` alone; a stuck component reads `unhealthy` with its stuck states as the message, and the endpoint
agrees with `/readyz`, which is 503 for the same component (ADR-109 D2). The component's own word stays on its report
(`health.component.<name>`). What the owner keeps or changes is pin ADR-079's consequence that operators alert on
"degraded Health" (pin `:70`): under this option they alert on `unhealthy` and read the stuck states in the message,
and cannot tell degraded from stopped by the word (the loss recorded on #110 from #318). **(200, word `degraded`)** The
body names the state, but the endpoint says the process is fine while `/readyz` says not ready, and a probe on it stops
seeing a lost feed, which only a restart clears. **(503 with the word `degraded`)** Needs a special rule: `degraded`
would mean 503 here and 200 on `/health` and `/services/health`. Seam: an operator alerting on `/components/health` sees
no change under the recommendation.

**D8. One pull request** (recommended): about 650 production and 1,300 test lines for the port, plus about 60 and 150
for D6, one lifecycle owner and one small vocabulary change the #870 Definition of Done ties to it. It closes
issues #870, #110 and #109. **(two)** D6 alone after #871, as the milestone list orders #110; it costs a second
change and review, and #870's Definition of Done would need the owner's edit.

**D9. Decision records and shape sweep.** ADR-108 Decision 6 kept (two types, no `workers`, names and subjects) but its
buckets (owner question; an amendment note beside spatial's); Decision 7 kept. ADR-110 Decision 7's temporal sites go
with the writes. ADR-109 D2 applied. Pin ADR-073 names temporal's reverse map as the template for self-cleaning a
composite-keyed store: the template is gone here, the need with it (not carried). ADR-079 Decision 3 (a projection owner
keeps a sticky whole-view reset) is superseded here by ADR-109's 2026-11-19 amendment
(`docs/adr/109-ready-after-boot.md:5-11`): a damaged entity is per key and clears; its operator consequence is D7's
question. ADR-068 D1, ADR-065: moot. ADR-081: on the follower. ADR-084 D4: kept. Sweep (`inventory.md` §3), required:
the predicate literal becomes the vocabulary constant (D2); the copied shell, watch loop, test hook and
`entityStatesWatcher` go (ADR-108, back-door rule); dead config and `TemporalResult` go (surface audit); the metrics'
global fallback goes (`metric-registry` spec); the advertised-absent text is not carried; the Health spelling is D6.
Moot under D1: the key grammar's three spellings and the value's three decoders. Kept exports: `Register` (semconnect
`cmd/cs-graph-backend/main.go:127`), `CreateGraphIndexTemporal`, `DeclarePorts`, `Config`, `DefaultConfig`, `Component`.
No pin test is carried as written (shell, buckets, fake transport, `time.Sleep`, `t.Skip`); the time-rule cases return.

## Issues

Closed by this PR: #870, #110 (task 2), #109 (task 4.3). Comments (task 6.1): #141, temporal's sites retired by D1;
issue #892, temporal owns no bucket; #196 and #195, temporal's part done; #888, the per-key revision guard written a
third time. #885 and #889 stay open, applied or not waited on as spatial did. #871/#903: no file overlap; whichever is ready
first merges first; the other merges `main`.

## Risks / Trade-offs

- Memory per key held since start, deleted keys included, per instance; the start grows with the store; task 4.2
  measures. The revision guard is the third copy (#888).
- An entity whose observations are all unusable leaves every answer, where the pin placed it at write time; a
  malformed later observation beside a usable one is still ignored, as at the pin.
- Pin data in live `TEMPORAL_INDEX*` buckets is ignored; deployments wipe and rebuild (owner, 2026-10-11).

## Migration Plan

semconnect: in both config files drop `ports.outputs`, `time_resolution`, `workers` and `batch_size`, and add the
`temporal_queries` input (or drop `ports`). D6 (`inventory.md` §9): 17 edits, none in a component that delegates to
`Lifecycle`: 14 builders in semsource, 1 in semboids and 1 in semconnect declare their `string` status variable as
`component.HealthState`; ADR-108 calls outside adoption of the shell never an obligation
(`docs/adr/108-processor-shell.md:203`), and this makes these edits compulsory at the next SemEngine bump. semsource
must drop `TEMPORAL_INDEX` and `TEMPORAL_INDEX_REVERSE` from its cutover list (`internal/cutover/buckets.go:31-32`):
`TestFrameworkBucketsAreClassified` (`buckets_test.go:19-40`) fails on a listed bucket the catalog no longer has.
semconnect converts the word in `gateway/cs-api/handlers.go:347`. Listed in the PR body.

## Open Questions

1. **Owner:** in memory (D1) or carry the buckets? Recommended: memory, at the cost of a third in-memory map of every
   key and a third replay at each start beside graph-lexical and spatial.
2. **Owner:** the status words, one fixed list: `running`, `degraded`, `stopped` (D6)? Recommended: yes.
3. **Owner:** 503 or 200 for a degraded component (D7)? Recommended: 503.
4. Results earliest first with their time (D3); all-unusable observations counted rather than replaced by write time,
   a mix kept as the pin reads it (D2); one PR (D8): recommended as written.
