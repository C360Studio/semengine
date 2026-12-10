# Inventory: graphview-tracker

What #477 asks: for each site that serves a KV bucket's current state to readers, does a shared `pkg/graphview` view
fit (one watch, many readers, snapshot plus changes), or does the site need something the view does not give, such
as a filtered watch or its own loss handling? Sites that fit move onto the view; sites that do not stay and say why.
Checked against SemEngine `origin/main` at `4b4b499d` on 2026-12-10; pin lines are SemStreams `8b99efe9` as the
issue body and its comments give them.

## How the list was made

- Sites: the issue body (message logger, embedding vector cache, graph-query's community cache, graph/clustering's
  enhancement worker) and its comments (`output/websocket`, added by PR #592; the rule processor's entity input,
  answered by PR #824).
- Tree, adopters: `git grep -n 'graphview\.New' -- '*.go' ':!*_test.go' ':!pkg/graphview/**'`.
- Tree, other watches: `git grep -nE 'Watch(All)?\(' -- '*.go' ':!*_test.go' ':!internal/harness/**'`, then each hit
  read for who reads what it delivers.

## Listed sites and their disposition

| Site | Tree (`4b4b499d`) | Disposition |
| --- | --- | --- |
| Embedding vector cache (`graph/embedding/vector_cache.go:72` at `c010d0b`) | `graph/embedding/vector_cache.go:78` | Adopted (PR #558) |
| graph-query community cache (pin `processor/graph-query/community_cache.go:69`) | `processor/graph-query/community.go:87` | Adopted (PR #524); the pin file is not carried |
| `output/websocket` applied-state stream | `output/websocket/state.go:113` | Adopted (PR #592) |
| Rule processor entity input | `processor/rule/entity_input.go:168` | Does not fit: needs per-revision completion, `GRAPH_STATUS` and a bootstrap target, so uses `graph/follower` (PR #824) |
| Message logger SSE watch | `service/message_logger_kv_watch.go:138-140` | Stays: see below |
| graph/clustering enhancement worker (pin `graph/clustering/enhancement_worker.go:239`) | not in the tree | Tier 2; waits for #485, which lists the file |

### The message logger

`GET /message-logger/kv/{bucket}/watch` opens one watch for each HTTP client (`service/message_logger_kv_watch.go:138`
`WatchAll`, `:140` `Watch` with the client's pattern). It stays as it is, for two reasons.

- **Owner ruling.** ADR-115 Decision 2 makes the message logger, its SSE watch included, a debugging tool for
  people, tests and agents, "not built for many concurrent watchers: each SSE client opens its own watch". Its
  Consequences say "The debug SSE watch keeps its per-client watch. Converting it (#477) is optional".
- **The view does not fit.** The route takes any bucket by name (`:107`) and any key filter (`:113`) per request. It
  sends every revision as its own event, with its operation (`put`, `delete`, `purge`) and revision number
  (`kvWatchEvent`, `:210`), and ends the stream with an error event rather than skip one (`readKVWatch`, `:195-204`).
  A view watches one bucket whole and decodes once, merges a key's pending changes into its latest value for a slow
  reader, and keeps that reader going (`pkg/graphview/doc.go:41-44`). The package doc names the case: "consumers
  needing independent filters, historical replay, per-revision delivery, or independent ack semantics keep opening
  real JetStream consumers" (`pkg/graphview/doc.go:63-65`).

## Other watches in the tree

None serves one bucket's current state to several readers in one process, so none is a site:

- `graph/embedding/worker.go:315`: the embedding worker turns each pending record into a generated or failed one,
  one entity at a time in watch order, and marks entries read before the snapshot's end. A work queue over every
  revision; ADR-081's migration table puts the graph-embedding watchers under "Stay raw `WatchAll`".
- `graph/embedding/storage.go:570` (`ScanFailed`): a one-shot read of the snapshot at start, stopped at its end.
- `graph/follower/follower.go:294`: the follower itself, which graph-index and the rule processor use for
  per-revision work.
- `processor/graph-ingest/poison_inventory.go:272`: graph-ingest's start-up sweep of `ENTITY_STATES`, stopped at the
  snapshot's end; ADR-081 lists it out of scope.
- `pkg/lifecycle/manager_query.go:222`: one watch per workflow's entity pattern, filtered; ADR-081 lists the
  lifecycle pattern watches out of scope.
- `config/manager.go:520`, `:544`: the configuration manager's own patterns and each registered key family's, every
  change applied in order.
- `graph/readiness/watcher.go:293`: one key per watcher.
- `natsclient/storagereport/storage_report_consumer.go:222`: one reader of the storage report per process
  (`service/storage_observability.go:210`), which must see deletes to retract metric series. ADR-081's memory note:
  a single reader gains nothing from a view.
