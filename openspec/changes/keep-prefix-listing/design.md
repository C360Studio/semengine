# Design: keep-prefix-listing

Premises are at base `6d2e47c0`, nats.go v1.56.0, nats-server v2.15.4, and #821's design at `fabe520e`
(`openspec/changes/complete-key-listing/`). Evidence on PR #1222:
[output](https://github.com/C360Studio/semengine/pull/1222#issuecomment-8198127647),
[probe source](https://github.com/C360Studio/semengine/pull/1222#issuecomment-8198128177).

## Context

- `prefix` and `prefixIDs` both call `listPrefixKeys` (`processor/graph-ingest/query.go:231`, `:398`). It lists every
  key (`:323` for a pattern, `:335` for a prefix), sorts them (`:355`), counts `total` (`:359`) and then moves past the
  cursor. The cursor is the last key served, encoded (`encodeCursor`).
- NATS has no "keys after X" read (`graph/query_prefix_types.go:33-36`).
- One listing of 66,198 keys took 229 ms here (median). The rest of a page, reading about 127 entities, took 17 ms.
- Each verb has one subscription (`query.go:55`), and its handler runs inside the delivery callback
  (`natsclient/owned_delivery.go:43-50`). So a slow page holds up every other caller of that verb.
- **Who pages.** Read on 2026-12-29: semsource `3ee1c5ce` (`graph/prefixlist`), semteams `6d329c7f` (lessons),
  semsparql `e7f827c4`, semmachina `4812ac1d` (four callers). All go on until `next_cursor` is empty and none stops at
  an empty page. SemSource also fails on an entity it has already seen. In this repository graph-query and graph-gateway
  pass the cursor through. A code search found no caller in semconnect, semboids or bbops.
- No other issue about this code is in this release. #1079 asks whether the entity cache pays for itself; not changed.

## Goals / Non-Goals

**Goals:** a later page costs about one page; #821's page promise (its D4) holds; memory has a limit.
**Non-Goals:** the cost of the first page; a snapshot; `natsclient`; how entities are read; SemSource's code.

## Decisions

**D1. graph-ingest keeps the first page's sorted keys, and later pages are cut from them.**

| Option | Listing cost of one whole read | Why not |
| --- | --- | --- |
| *Recommended: keep the listing* | 1 listing, 0.2 s | |
| List only the cursor's own type, and everything once where a page passes to the next type | 5.0 million keys, 24 s | A prefix that is one large type costs as much as today. `total` still needs a full count. |
| Ask the server for its names on every page | 522 × 55 ms, 29 s, 3 GB | Still keys times pages. The names include deleted keys (#821, D1). |
| Page in the order of writing, from a sequence | about a page | An overwritten entity moves to the end: it is on two pages, or on none. Breaks the promise; SemSource fails on a repeat. |
| Keep the key set current with every write | none | Every deployment pays the memory all the time, and every write path has to keep it right. |
| A new verb that streams a prefix once | 1 listing | New surface, and SemSource gains nothing until it moves. |
| The caller lists IDs and reads them with `batch` | 67 listings | Every consumer has to change. |

**D2. A first page always lists. A later page uses a kept listing only if that listing started after its caller's first
page was asked for.** Without this, sharing breaks the promise: caller B could go on with a
listing that caller A started before an entity was created that B's own first page showed. One rule gives it:

- Listings are kept by the filter sent to NATS, so both verbs and all callers of one prefix share.
- Starting a listing drops the one kept for its filter and marks the filter. A listing that ends is kept only if the mark
  is still its own. So the one kept is always the last one started for its filter.
- A listing that is dropped takes its mark with it, so an older one still running cannot take its place. One that fails
  keeps nothing and removes its mark.

A page that finds nothing kept lists from its cursor, as today, and that listing follows the same rule.

- *Recommended.* The cursor stays a key, so a cursor from before an upgrade or a restart works. Checked with a model of
  three callers and two prefixes: 300,000 histories, 568,378 pages from a kept listing, no violation. With any one part
  of the rule removed it fails within 149. My first rule, "keep the newest start", failed as well.
- *One listing for each caller, named in the cursor.* No sharing to reason about. The cursor format changes, two callers
  take twice the memory, and a listing nobody finishes stays until its age runs out.
- *A first page may use a kept listing.* Fewer listings, but a caller would not see what it has just written.

**D3. A listing is kept for one minute from its start, and all together for at most 64 MiB.** Size is counted as the
length of each key plus 48 bytes, which gives 7.5 MB for the measured 7.6 MB. When a new listing does not fit, the oldest
others are dropped. One that alone is over the limit is not kept, and its pages list again as today. A listing of fewer
than two keys has no second page and is not kept. Every other first page's listing is, also when one page held it all.

Age is checked at each use; the status loop, every 5 s (`readiness.go:157-163`), frees what has expired. No new goroutine
and nothing for `Stop` to end.

- *Recommended: one minute, fixed.* At 17 ms a page, a minute is about 3,500 pages, 440,000 entities of SemSource's size.
  On a slower machine a long read costs one listing a minute. It also limits how far behind a page can be (D4).
- *Kept while it is used.* One listing for any read. A caller that asks again and again from its last cursor, to see what
  is new, would then never see it.
- *Dropped after the last page.* Frees memory sooner, but the other callers of that prefix list again.
- *A setting.* Nobody has asked, and a wrong value is hard to notice.

**D4. What a page shows of a change made after the first page.** Entities are still read when their page is asked for, so
an overwritten one is always current. Only which IDs are considered is up to a minute old:

- *Created:* may be missing until the next first page. Today it shows if it sorts after the cursor. #821's D4 allows both.
- *Deleted:* `prefixIDs` can return its ID, because it reads no entity (measured: ten of ten). `prefix` leaves it out. If
  every entity of a page is gone, the reply is `{"entities":[],"total":110,"next_cursor":"..."}`. The same reply is
  possible today, when the deletes land between a page's listing and its reads.
- *`total`* is the count of the listing the page was cut from, so pages of one kept listing agree.

**D5. A later page that has to list again is counted**: `semengine_graph_ingest_prefix_relistings_total`. A long read adds
about one a minute. A prefix over the limit adds one a page, which is how an operator sees it.

**Adopter seam.** A consumer does nothing. A developer who changes these handlers must know that the kept keys are shared:
read them, never sort or change them. The type's comment says so, and the race detector covers it.

## Risks / Trade-offs

- **Memory** goes up by the kept listing, for up to a minute and 5 s. Garbage goes down: a page allocated 83 MB, and
  allocates 20 MB with the listing kept (the probe's client included).
- **First pages of one prefix in a tight loop** drop and replace the listing. A read beside one such request a second took
  18 s and 19 listings, not 12 s and one. Still far from today's 142 s.
- **#821 makes a listing dearer while its keys are written**: 196 ms instead of 108 ms by its measurements. With this
  change only a first page, or one that lists again, pays it.
- **Not measured:** SemSource's own machine, writes during the walk, and #821's code, which is not written. Task 2.6 runs
  the walk on the built code of both.
- **Merge order.** #1218, then #1219, then this. #1219 also changes `graph/query_prefix_types.go` (its task 2.7) and adds
  the promise to the same spec, so this branch takes `main` in after both, before task 2.1.

## Migration Plan

None. Nothing is stored. Reverting the commit brings the listing for each page back.

## Open Questions

None beyond the decisions in `proposal.md`.
