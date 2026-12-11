# Proposal: retry-read-tracker

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:615b7fc5df7d

Track: `quick`. No spec Requirement is added or changed and no Go code changes: the change records the check #141
asks for against the tree at `4b4b499d`, brings ADR-110's status up to date, and closes the tracker. Closes #141.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Close #141: no site is left to finish.** Each compare-and-set site the issue lists now goes through
  `natsclient.KVStore.UpdateWithRetryRead` (graph-ingest, graph/embedding), or was dropped from the port: the
  spatial and temporal indexes live in memory and write no bucket, and the anomaly store was never ported
  ([inventory.md](inventory.md)). Recommended: close the tracker with this pull request. Other option: keep it open,
  which tracks nothing that exists in the tree.
- **The tier-2 clustering site stays with #485.** The pin's `graph/clustering/summary_store.go:179` is not in the
  tree; #485 already lists it, and ADR-110 Decision 7 already binds it to `UpdateWithRetryRead` when tier 2 brings
  the file back. Recommended: a comment on #485 naming that binding, so closing #141 drops nothing. Other option:
  keep #141 open until #485 lands.
- **ADR-110 gets one amendment under Status.** Its text says "#141 stays open for spatial and temporal", which
  stops being true. Recommended: an amendment saying the spatial and temporal sites are gone with their buckets, the
  clustering site waits for #485 under Decision 7, and #141 is closed. Other option: leave the ADR as it is.
- **The two one-shot conditional saves stay as they are.** The rule processor's `RULE_STATE` save and graph-index's
  record put each write once at the revision they read and never retry: a conflict means the work they record is
  stale. Decision 2 names this a caller-fenced write, not a read-modify-write loop, and ADR-110's 2026-11-30
  amendment rules it for `RULE_STATE`. Recommended: no change. Other option: route them through the retry seam,
  which would write a record that no longer describes what ran.

## Why

The owner's decision on #141 (2026-12-10) makes this unit check the remaining sites against the finished tree and
either finish them or close the tracker. None is left, so an open tracker would only mislead the next reader of the
milestone.

## What changes

- `openspec/changes/retry-read-tracker/inventory.md`: each listed site, where the tree has it, and its disposition.
- `docs/adr/110-write-seam.md`: one amendment under Status.
- A comment on #485 naming ADR-110 Decision 7's binding for `summary_store.go`.

## Impact

Documents only. The admission ledger's rows for graph/embedding and graph/clustering say #141 "stays open"; they
record each port's disposition at the time and are left as written. Open pull requests #939 (composition/cli), #940
(internal/maxdelivery) and #941 (#68) do not change the result: none adds a read-modify-write over a catalog bucket.
