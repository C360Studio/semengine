# Proposal: unreadable-key-coalescer-825

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:52efc9a3e143

Track: `quick`: one integration test and the ledger sentence that names it; no spec Requirement, capability or
production code change. Closes #825.

## Why

graph-index's coalescer folds quick writes of one entity into one piece of work per window (`coalesce_ms`). A key too
long to be read back must not go through it: a write applied after the key's delete would record a key that no longer
exists as damaged, and no later event would clear it. `deliver` therefore settles such a key before the coalescer
(`processor/graph-index/index.go:181`). The product code is correct.

`TestUnreadableKeyRemovalOutlastsCoalescedWrite` (`processor/graph-index/damaged_integration_test.go:317`) is named for
that rule but cannot fail when it is broken. The empty held batch that #825 describes is already gone, removed before
pull request #824 merged. What is left waits for the key's write to be applied before it removes the key, so the write
and the removal never compete.

Confirmed on `main` at `2cd932e6`: with the key's write routed through the coalescer, this test and
`TestRemovedNoncanonicalKeyIsNoLongerDamaged`, the one beside it, both pass, three runs each with `-race`.

## What changes

The test is replaced by `TestUnreadableKeySkipsTheCoalescer`, about the same length. It sets a one-hour window, so a
write the coalescer takes is never applied, and requires the key to be recorded damaged as soon as its write has been
delivered. It then deletes or purges the key and requires the record to be gone.

A trial through Go's `-overlay` with `-race`, three runs each, passes on the unchanged code and fails on both wrong
changes: the write routed through the coalescer (0 damaged, want 1), and the delete recorded as damage (1, want 0).

`docs/admission-ledger.yaml:3733` names the old test and its short window; that sentence is corrected.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **What becomes of the test.** Recommended: replace it as above, so the rule it is named for is tested. Other options:
  - Delete it. Smaller, but no test would then fail if the key went through the coalescer.
  - Rebuild it around a readable key, as #825 suggests. No graph-index test proves that case today, but it is not worth
    one: for a readable key, graph-index reads the stored value when it applies the write, so a late write finds the
    key deleted and records nothing. `internal/revcoalesce` tests the folding itself.

## Impact

`processor/graph-index/damaged_integration_test.go` and `docs/admission-ledger.yaml`; no gate file. No open pull request
(#1051, #1052, #1053, #1054, #1056) changes or plans to change either file, by its diff and its `tasks.md`. #630 is
unlikely to: no graph-index test message carries an issue reference. Merge order does not matter.
