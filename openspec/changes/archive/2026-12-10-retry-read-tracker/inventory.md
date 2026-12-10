# Inventory: retry-read-tracker

What #141 asks: every compare-and-set loop over a bucket the framework owns that needs the revision it read moves to
`natsclient.KVStore.UpdateWithRetryRead` when its package is ported, or never, if the port drops it. ADR-110 Decision
7 binds this at each package's port. Checked against SemEngine `origin/main` at `4b4b499d` on 2026-12-10; pin lines
are SemStreams `8b99efe9` as the issue body and its comments give them.

## How the list was made

- Sites: the issue body (graph-ingest, graph/embedding, graph/clustering, spatial, temporal) and its comments
  (graph/inference's `ANOMALY_INDEX` store, added by the owner's ruling of 2026-10-10).
- Tree, adopters: `git grep -n 'UpdateWithRetryRead\|UpdateWithRetry(' -- '*.go' ':!*_test.go'`.
- Tree, other conditional writes: `git grep -nE '\.Update\(ctx|\.Create\(ctx|IsKVConflictError|ErrKeyExists'
  -- '*.go' ':!*_test.go' ':!internal/harness/**'`, then each hit read for a re-read-and-retry loop.
- Tree, spatial and temporal: `git grep -nE '\.(Put|Update|Create|UpdateWithRetry\w*|Delete\w*)\(ctx' --
  processor/graph-index-spatial processor/graph-index-temporal ':!*_test.go'` has no hit.

## Listed sites and their disposition

| Pin site (`8b99efe9`) | Tree (`4b4b499d`) | Disposition |
| --- | --- | --- |
| `processor/graph-ingest/entity_writes.go:128` `replaceEntity` | `processor/graph-ingest/entity_writes.go:179` | Adopted (PR #93) |
| `processor/graph-ingest/entity_writes.go:259` `appendEntityTriples` | `processor/graph-ingest/entity_writes.go:457` | Adopted (PR #93) |
| `graph/embedding/storage.go:308` | `graph/embedding/storage.go:264` `SavePendingGuarded` | Adopted (PR #458) |
| `graph/embedding/storage.go:367` | `graph/embedding/storage.go:307` `SaveGenerated` | Adopted (PR #458) |
| `graph/embedding/storage.go:438` | `graph/embedding/storage.go:356` `SaveFailed` | Adopted (PR #458) |
| `graph/embedding/storage.go:580` `SaveDedup` | `graph/embedding/storage.go:464` `SaveDedup` | Adopted (PR #458) |
| `graph/inference/storage.go:159` (`ANOMALY_INDEX`) | not in the tree | Never ported (owner ruling 1, PR #582) |
| `processor/graph-index-spatial/component.go:944` | not in the tree | Index held in memory, no bucket (PR #901) |
| `processor/graph-index-temporal/component.go:1054`, `:1138` | not in the tree | Index held in memory, no bucket (PR #902) |
| `graph/clustering/summary_store.go:179` | not in the tree | Tier 2; waits for #485 under ADR-110 Decision 7 |

`COMMUNITY_SUMMARIES` is catalogued (`graph/kvcatalog/kvcatalog.go:186`) but nothing in the tree writes it.

## Other conditional writes in the tree

None is a re-read-and-retry loop, so none is a site for the seam:

- `processor/rule/state_tracker.go:235-237` saves `RULE_STATE` once at the revision read, or creates it; a conflict
  is refused as invalid and not retried, because the rule's actions ran against the record read. ADR-110's
  2026-11-30 amendment rules this a caller-fenced write under Decision 2.
- `processor/graph-index/owner_reconcile.go:310-312` puts graph-index's record at the revision read, or creates it;
  `retryIndexWrites` (`processor/graph-index/index.go:334-345`) stops at once on a conflict and the repair pass starts
  again from the stored record. A caller-fenced write under Decision 2.
- `processor/graph-ingest/entity_writes.go:126` (birth, `Create`) and `:425` (caller-fenced `Update`) are the
  writes Decision 2 names beside the seam.
- `config/key_family.go:254` and `config/manager.go:1371` create a key once; `processor/rule/kv_writer.go:69` is
  `UpdateWithRetry` on a bucket a rule names, which `kvcatalog.CheckGenericWrite` keeps off framework-owned buckets.
