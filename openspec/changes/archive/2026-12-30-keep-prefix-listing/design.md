# Design: keep-prefix-listing

Premises are at base `6d2e47c0`, nats.go v1.56.0, nats-server v2.15.4, and #821's design at `fabe520e`
(`openspec/changes/complete-key-listing/`). Evidence on PR #1222:
[output](https://github.com/C360Studio/semengine/pull/1222#issuecomment-8198127647),
[probe source](https://github.com/C360Studio/semengine/pull/1222#issuecomment-8198128177), and the
[second round](https://github.com/C360Studio/semengine/pull/1222#issuecomment-8198381709), after the first ruling.

## Context

- `prefix` and `prefixIDs` both call `listPrefixKeys` (`processor/graph-ingest/query.go:231`, `:398`). It lists every
  key (`:323` for a pattern, `:335` for a prefix), sorts them (`:355`), counts `total` (`:359`) and then moves past the
  cursor. The cursor is the last key served, encoded (`encodeCursor`).
- NATS has no "keys after X" read (`graph/query_prefix_types.go:33-36`).
- One listing of 66,198 keys took 229 ms here (median). The rest of a page, reading about 127 entities, took 17 ms.
- **Each verb is served one request at a time, and the two verbs side by side.** Each has one subscription
  (`query.go:55`); natsclient promises one handler call at a time for a subscription (`natsclient/README.md:75-84`,
  `TestRequestHandlerRunsOneRequestAtATime`). Probed on the component: of 100 queued requests a verb, never two at once.
  A slow page also holds up that verb's other callers.
- **Who pages.** Read on 2026-12-29: semsource `3ee1c5ce` (`graph/prefixlist`), semteams `6d329c7f` (lessons),
  semsparql `e7f827c4`, semmachina `4812ac1d` (four callers). All go on until `next_cursor` is empty and none stops at
  an empty page. SemSource also fails on an entity it has already seen. In this repository graph-query and graph-gateway
  pass the cursor through. A code search found no caller in semconnect, semboids or bbops.
- No other issue about this code is in this release. #1079 asks whether the entity cache pays for itself; not changed.

## Goals / Non-Goals

**Goals:** a later page costs about one page while its listing stays kept; #821's page promise (its D4) holds; memory has
a budget.
**Non-Goals:** the cost of the first page; a snapshot; `natsclient`; how entities are read; SemSource's code.

## Decisions

**D1. graph-ingest keeps the first page's sorted keys, and later pages are cut from them.**

| Option | Listing cost of one whole read | Why not |
| --- | --- | --- |
| *Recommended: keep the listing* | 1 listing, 0.2 s, while it stays kept | |
| List only the cursor's own type, and everything once where a page passes to the next type | 5.0 million keys, 24 s | A prefix that is one large type costs as much as today. `total` still needs a full count. |
| Ask the server for its names on every page | 522 × 55 ms, 29 s, 3 GB | Still keys times pages. The names include deleted keys (#821, D1). |
| Page in the order of writing, from a sequence | about a page | An overwritten entity moves to the end: it is on two pages, or on none. Breaks the promise; SemSource fails on a repeat. |
| Keep the key set current with every write | none | Every deployment pays the memory all the time, and every write path has to keep it right. |
| A new verb that streams a prefix once | 1 listing | New surface, and SemSource gains nothing until it moves. |
| The caller lists IDs and reads them with `batch` | 67 listings | Every consumer has to change. |

**D2. At most one listing is kept for each verb and filter, and a first page always lists afresh.** The filter is the one
sent to NATS. A first page drops the listing kept for its pair before it lists, also when its own result then cannot be
kept. A later page uses its pair's unexpired listing when there is one. Otherwise it lists afresh, goes on strictly after
the cursor, and what it listed is kept.

That is enough for the promise. A verb is served one request at a time, so listings of one pair never overlap, and the one
kept is the last one started. It therefore started after the first page of every caller that can use it. A cursor is
promised only on the verb that gave it (`graph/query_prefix_types.go:14-17`), so no walk crosses pairs. One lock covers
the kept listings, since both verbs and the status loop reach them; it is never held while keys are listed.

A walk whose listing stays available needs one listing. Two overlapping walks of different verbs on one filter need one
each, when both listings fit and stay available. A model of four callers confirms both laws over 300,000 histories each:
no page uses a listing older than its caller's first page, and when each listing has at least two keys, all fit together
and none expires, there are as many listings as first pages. Both laws rely on serial handling within each verb, as the
model shows and the type's comment explains.

- *Recommended.* The cursor stays a key, so one from before an upgrade or a restart works. The cost is that a filter used
  by both verbs counts twice.
- *One listing for both verbs, kept by whoever started last.* The first proposal. Two walks started close together can
  drop each other's listing for as long as their listings overlap: in the ruling's order, 50 listings for 50 pages, for
  both verbs. On the real store it cost one listing too many in two runs of two.
- *One listing for each caller, named in the cursor.* The cursor format changes, and a listing nobody finishes stays until
  its age runs out.
- *A first page may use a kept listing.* Fewer listings, but a caller would not see what it has just written.

**D3. A listing is kept for one minute from its start, within an accounting budget of 64 MiB for both verbs together.**
Each key counts as its length plus 48 bytes. This is an estimate, not a cap on the heap: SemSource's listing counts as
7.5 MB and grew the heap by 7.6 MB. When a new listing does not fit, the oldest others are dropped. One that alone is over
the budget is not kept. A listing of fewer than two keys has no second page and is not kept. Every other listing is, also
when one page held it all.

**When a listing expires, is dropped or is over the budget, a later page pays for a fresh listing.** Walks whose listings
do not fit together can push each other out and list on every page. That is today's cost, not more. The README says so.

Age is checked at each use; the status loop, every 5 s (`readiness.go:157-163`), frees what has expired. No new goroutine
and nothing for `Stop` to end.

- *Recommended: one minute, fixed.* At 17 ms a page, a minute is about 3,500 pages, 440,000 entities of SemSource's size.
  On a slower machine a long read costs one listing a minute. It also limits how far behind a page can be (D4).
- *Kept while it is used.* One listing for any read. A caller that asks again and again from its last cursor, to see what
  is new, would then never see it.
- *A setting, or a counter of later pages that list again.* Nobody has asked for either. The tests and the cost probe count
  the listings.

**D4. What a page shows of a change made after the first page.** Entities are still read when their page is asked for, so
an overwritten one is always current. Only which IDs are considered is up to a minute old:

- *Created:* may be missing until the next first page. Today it shows if it sorts after the cursor. #821's D4 allows both.
- *Deleted:* `prefixIDs` can return its ID, because it reads no entity (measured: ten of ten). `prefix` leaves it out. If
  every entity of a page is gone, the reply is `{"entities":[],"total":110,"next_cursor":"..."}`. The same reply is
  possible today, when the deletes land between a page's listing and its reads.
- *`total`* is the count of the listing the page was cut from, so pages of one kept listing agree.

**Adopter seam.** A consumer does nothing. A developer who changes these handlers must know that the kept keys are shared:
read them, never sort or change them. The type's comment says so, and the race detector covers it.

## Risks / Trade-offs

- **Memory** goes up by what is kept, for up to a minute and 5 s after a listing starts. Garbage goes
  down: a page allocated 83 MB, and allocates 20 MB with the listing kept (the probe's client included).
- **First pages of one verb and prefix in a tight loop** drop and replace the listing. A read beside one such
  request a second took 18 s and 19 listings, not 12 s and one. Still far from today's 142 s.
- **#821 makes a listing dearer while its keys are written**: 196 ms instead of 108 ms by its measurements. With this
  change only a first page, or one that lists again, pays it.
- **Not measured:** SemSource's own machine, writes during the walk, and #821's code, which is not written. Task 2.6 runs
  the walk on the built code of both. A store near the budget was not measured either.
- **Merge order.** #1218, then #1219, then this. #1219 also changes `graph/query_prefix_types.go` (its task 2.7) and adds
  the promise to the same spec, so this branch takes `main` in after both, before task 2.1.

## Migration Plan

None. Nothing is stored. Reverting the commit brings the listing for each page back.

## Open Questions

None beyond the decisions in `proposal.md`.
