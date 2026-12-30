# Proposal: keep-prefix-listing

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:8889b988202c

Track: `design`: requirements are added to `graph-transport-boundary`. Packages: `processor/graph-ingest`, and comments
in `graph`. Closes #1017. Design and measurements: `design.md`. Merges after PR #1218 (#1098) and then PR #1219 (#821),
which it builds on. No gate file changes.

## Why

Every page of `graph.query.prefix` and `graph.query.prefixIDs` lists every key under the prefix again. The cost is keys
times pages. SemSource hits it: it reads its whole store, about 66,000 to 69,000 entities, in about 570 pages, twice
every 30 minutes, and each read takes 4 minutes ([semsource#733](https://github.com/C360Studio/semsource/issues/733);
the 236 pages in the issue were counted in 77 seconds, not over a whole read).

Measured on a store of that size (66,198 entities, 527 MB, 522 pages; two runs, load average 3.5 to 5.9):

| Reading the whole prefix | Today | While one listing stays kept |
| --- | --- | --- |
| `prefix`, time | 140 to 144 s | 10 s |
| `prefix`, NATS server CPU | 165 to 168 s | 2.4 s |
| `prefix`, a later page, median | 262 to 273 ms | 17 ms |
| `prefixIDs`, 67 pages, time | 16 to 18 s | 0.3 s |
| Another caller of `prefix` meanwhile, median wait | 319 ms | 31 ms |

## What changes

- graph-ingest keeps the sorted keys of a first page's listing in memory, one listing for each verb and prefix or pattern.
  Later pages are cut from it.
- A first page always lists, so it always shows what is stored now.
- A listing is kept for one minute, and all of them together stay within a budget of 64 MiB, counted from the keys. When
  a listing expires, is dropped to make room or is over the budget, and after a restart, a later page pays for a fresh
  listing and goes on from the same cursor.

## Who notices

- No build, configuration, stored record, request, reply or cursor format changes. No consumer changes code.
- #821's promise holds: an entity that exists from the first page's request to the last page's reply is on exactly one
  page. What a page may show of an entity created or deleted in between does change: see the last decision.
- Not touched: `natsclient`, the start of the program, who opens which connection, any exported Go name.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **graph-ingest keeps one listing between pages** (recommended). It is the only option measured that makes a later page
  cost about one page, as long as the listing stays kept. The best option that keeps nothing still spends about 24 s
  listing for each read, depends on how the IDs are spread, and cannot answer the reply's `total`.
- **One listing is kept for each verb and prefix, and a new first page replaces it** (recommended). Callers of one verb
  that read the same prefix share it. Two reads of one prefix at once, by the same verb or by both, cost two listings when
  both fit and stay kept. A prefix read by both verbs is counted twice against the budget. The other option, one listing
  for both verbs, can make two such reads list on every page.
- **One minute and a budget of 64 MiB, fixed, with no setting** (recommended). SemSource's listing counts as 7.5 MB; the
  budget holds about 590,000 entities. A larger prefix is read as today. So are reads that take turns pushing each other's
  listing out. A read that lasts longer than a minute lists about once a minute. A setting can be added when someone needs
  one.
- **Later pages can be up to a minute behind on what was created or deleted after the first page** (recommended). A new
  entity may not show until the next first page. `prefixIDs` can name an entity that was deleted. `prefix` leaves a
  deleted entity out, so a page can hold no entities and still have a next page. All of this can happen today, within
  milliseconds. Every consumer found that pages goes by the cursor, so an empty page stops none of them.
