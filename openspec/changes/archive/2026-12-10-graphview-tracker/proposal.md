# Proposal: graphview-tracker

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:74d9435ca3c5

Track: `quick`. No spec Requirement is added or changed and no Go code changes: the change records the check #477
asks for against the tree at `4b4b499d`, brings ADR-081's note on this repository up to date, and closes the tracker.
Closes #477.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Close #477: no site is left to finish.** The two serving projections it lists now run on `pkg/graphview`: the
  embedding vector cache (PR #558) and graph-query's community read (PR #524). `output/websocket` adopted it as a new
  site (PR #592). The rule processor's entity input does not fit and uses `graph/follower` (PR #824). The one listed
  site still on its own watch is the message logger's ([inventory.md](inventory.md)). Recommended: close the tracker
  with this pull request. Other option: keep it open for the message logger alone.
- **The message logger's SSE watch keeps one watch per client; no code change.** ADR-115 (accepted 2026-11-11 on the
  owner's rulings) makes it a debugging tool, not built for many watchers, and calls converting it optional. It also
  does not fit the view: a client names any bucket and any key filter, and reads every revision with its operation
  and revision number, the stream ending on a gap. A view watches one bucket whole and merges a key's changes into
  its latest value, which `pkg/graphview`'s package doc lists as the case to keep a raw watch. Recommended: no
  change. Other option: convert it, which needs a view opened per bucket on demand, filters applied after the view,
  and a stream that skips revisions, changing what tests and agents read from the route.
- **The tier-2 clustering site goes to #485.** The pin's `graph/clustering/enhancement_worker.go:239` is not in the
  tree; #485 already lists it. Recommended: a comment on #485 saying its design decides whether that worker attaches
  to a view (ADR-081 lets a work trigger attach delta-only) or keeps its own watch, so closing #477 drops nothing.
  Other option: keep #477 open until #485 lands.
- **ADR-081's note on this repository gets one sentence.** It says "Adoption sites in this repository are tracked in
  issue #477", and its migration table marks the message logger "Convert". Recommended: replace the sentence with
  where each site ended and that the message logger keeps its watch under ADR-115. Other option: leave the ADR as it
  is.

## Why

The owner's decision on #477 (2026-12-10) makes this unit check the remaining sites against the finished tree and
either finish them or close the tracker. None needs a code change, so an open tracker would only mislead the next
reader of the milestone.

## What changes

- `openspec/changes/graphview-tracker/inventory.md`: each site #477 and its comments name, where the tree has it,
  and its disposition; the other KV watches in the tree and why none is a site.
- `docs/adr/081-graph-view-subscription.md`: one sentence in the note on this repository.
- A comment on #485 carrying the clustering site.

## Impact

Documents only. The admission ledger's rows for `pkg/graphview` and graph/clustering say #477 tracks adoption or
"stays open"; they record each port's disposition at the time and are left as written. None of the open pull
requests #939, #940, #941, #942, #943 and #944 changes a file this change reads or edits.
