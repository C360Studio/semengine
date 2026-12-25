# Proposal: bound-search-graph-embedding-wait-712

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:2f3dc75477d7

Track: `quick`. It adds no spec Requirement; one Requirement of `graph-query` changes the wait it states. Closes #712.
Milestone `v0.1.0-alpha.22`. **Breaking.** No gate file changes.

## Why

With `embedding_enabled` true, `searchGraph` asks the word search and the embedding search together and merges the two
lists. It waits for the embedding search as long as `query_timeout_ms`, 15 seconds by default. A caller on natsclient's
default gives up after 5 seconds. So when the embedder takes longer than that, the caller gets a timeout, although
`searchGraph` had the word answer ready.

`mergedSearch` runs the same two searches and already stops waiting after 4 seconds, or `query_timeout_ms` when that is
shorter. The owner chose 4 seconds on 2026-11-22 (#706), which leaves a default caller about 1 second for the rest.

## What changes

- `searchGraph` waits for the embedding search at most 4 seconds, or `query_timeout_ms` when that is shorter: the rule
  `mergedSearch` has, in one place in the code for both.
- Past that wait the answer is the one a failed embedding search gives today: the word list, `merge` not honoured with
  the reason, one Warn and one count on `semengine_graph_query_search_merge_failed_total`. If the word index is also not
  ready, there is no list to give and the `index_not_ready` refusal is returned.

`searchGraph` then reads the matched entities from graph-ingest, which `mergedSearch` does not. That read has to fit in
the remaining second and keeps its own `query_timeout_ms` wait, so a slow graph-ingest can still time a caller out.

## Who breaks

A deployment whose embedder regularly takes more than 4 seconds, and whose callers wait longer than that, gets word
answers where it got merged ones. Read on 2026-12-25, on each consumer's `main`:

- **semsource** (`a10ac269`, on alpha.18) is the only caller of `searchGraph` found. It waits 10 seconds
  (`processor/mcp-gateway/component.go`), so an embedder taking 4 to 10 seconds now gives it the word list. Nothing in
  its code or configuration has to change.
- semteams (`6d329c7f`) sets `query_timeout_ms` to 30000 on graph-query, without `embedding_enabled`; bbops (`e9d9c96`)
  sets `embedding_enabled` false. Neither is affected. semconnect, semboids and semmachina do not call it.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Bound the search wait at 4 seconds and leave the `query_timeout_ms` default at 15 seconds** (recommended). That
  default also covers reads from graph-ingest, which may take 10 seconds on `batch` and `prefix`. The other option
  lowers the default itself; it would cut off those reads, and a deployment that sets the key would keep the long wait.
- **No setting to wait longer than 4 seconds** (recommended). No consumer has asked for one, and an optional setting can
  be added after beta without breaking anyone. The other option adds `embedding_wait_ms`, default 4000, for both verbs.

## Impact

`processor/graph-query` (code, tests, README, MIGRATION, `doc.go`), the graph-query row of
`docs/admission-ledger.yaml`, and the `graph-query` spec.
