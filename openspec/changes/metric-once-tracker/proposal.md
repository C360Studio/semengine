# Proposal: metric-once-tracker

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:51460a3a9906

Track: `quick`. No spec Requirement is added or changed and no code changes: the change records the check #68 asks
for against the tree at `4b4b499d` and closes the tracker. Closes #68.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Close #68: no site is left to finish.** Every pin file that registers metrics behind a `sync.Once` is either
  ported without it, registering on the injected registry through `metric.RegisterOrGet` and keeping the collector
  it returns, or not carried at all ([inventory.md](inventory.md)). Recommended: close the tracker with this pull
  request. Other option: keep it open, which tracks nothing that exists.
- **No new guard.** Nothing in `task verify` refuses a future `sync.Once` around a registration; the
  process-global registry is already refused (`metric-registry` spec, "No process-global registration"), and
  `RegisterOrGet` is the only registration function, so a `sync.Once` around it has no failure to work around.
  Recommended: add none. Other option: a contract test refusing `sync.Once` in a file that calls `RegisterOrGet`.
- **The tier-2 clustering site moves to #485.** `graph/clustering/metrics.go` (pin) is excluded from tier 0 and
  ignores the registration results; #68 said it applies there when tier 2 brings the file back. Recommended: a
  comment on #485 carries that, so closing #68 drops nothing. Other option: keep #68 open until #485 lands.

## Why

The owner's decision on #68 (2026-12-10) makes this unit check the remaining sites against the finished tree and
either finish them or close the tracker. The tree has none left, so an open tracker would only mislead the next
reader of the milestone.

## What changes

- `openspec/changes/metric-once-tracker/inventory.md`: each pin site, where the tree has it, and its disposition.
- A comment on #485 naming the clustering metrics site as that port's to adapt.

## Impact

Documents only. Open pull requests #939 (composition/cli) and #940 (internal/maxdelivery) do not change the result:
neither pin package registers metrics behind a `sync.Once` (inventory, last section), and the metric registration
either adds is checked in its own review.
