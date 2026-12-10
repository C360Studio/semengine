# Proposal: natsfixture-open-tracker

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:007b9d67fc30

Track: `quick`. No spec Requirement is added or changed and no code changes: the change records the check #195 asks
for against the tree at `4b4b499d` and closes the tracker. Closes #195.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Close #195: every ported package is on `natsfixture.Open`.** Each package the issue lists, and the two the
  change 4 drift note added, opens its integration tests' NATS client through `natsfixture.Open` on `main`, as does
  `natsclient`'s own helper ([inventory.md](inventory.md)). Recommended: close the tracker with this pull request.
  Other option: keep it open, which tracks nothing on `main`.
- **`internal/maxdelivery`'s one site is its port's.** The package is not on `main`; PR #940 (#36) ports it and
  writes its integration tests. Recommended: a comment on #940 names the site, so closing #195 drops nothing, and
  the existing rule that an integration test reaches its package's shared server only through the reset covers it
  in that review. Other option: keep #195 open until #940 merges.
- **No new guard.** `natsclient.NewTestClient` does not exist here, so nothing can call it, and #195 is an
  adoption tracker for named packages, not a rule over every test client. Some tests connect directly on purpose;
  the cases the inventory documents are examples, not an exhaustive list. Recommended: add none, leaving new
  integration tests to the existing rule that they reach their package's shared server through the reset. Other
  option: a contract test refusing `natsclient.NewClient` with a live URL in an integration test outside an open
  function, with listed exceptions.

## Why

The owner's decision on #195 (2026-12-10) makes this unit check the remaining sites against the finished tree and
either finish them or close the tracker. The tree has none left, so an open tracker would only mislead the next
reader of the milestone.

## What changes

- `openspec/changes/natsfixture-open-tracker/inventory.md`: each listed package, its pin count, and where the tree
  opens its client.
- A comment on PR #940 naming the pin's `internal/maxdelivery` test site as that port's to open through
  `natsfixture.Open`.

## Impact

Documents only. Open pull requests #939 (composition/cli), #941 and #942 add no NATS integration test client for a
package #195 lists; #940 is covered above.
