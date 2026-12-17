# Proposal: test-history-strings-630

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:922bf20aa749

Track: `quick`: names and message text in tests, plus one docs table; no spec Requirement or production code change.
Closes #630.

## Why

`AGENTS.md` says a test gives its reason in plain words, never as port history. The comments were cleaned under #606;
that work could not touch string literals. A failing test still prints "(#613 F3/D4)" or runs as "R14 the number of",
which means nothing to the developer who reads it.

Recounted on `main` at `2cd932e6`: 143 places and 10 file names, in 54 files. Some places #630 lists are already gone.

## What changes

This table, with an example for each case, goes into `docs/testing.md` as "Names and failure messages":

| The text | What it becomes | Places |
| --- | --- | --- |
| 1. A message that gives its reason and adds a reference: an issue, pull request, ruling, finding or design decision | the same message without the reference | 40 |
| 2. A message or row name that tells what the code or a past version used to do, or names code that is gone | what must hold now | 27 |
| 3. A table row or subtest named by a label from a design, or as "the pin's ..." | a name for its input | 50 |
| 4. A test file, saved fuzz input or test function named after a review or pull request | a name for the behaviour | 10 files, 10 functions |
| 5. A variable or sample value that carries a reference, such as `pinDefaults` or `review235` | a name for what it holds | 16 |

Every place, with its text before and after, is in [notes/sites.md](notes/sites.md).

Left as they are:

- An ADR number, with its decision label. The rule allows an ADR where it is the reason.
- "Retired", "removed" and "legacy" where the test checks that an old name is refused or absent: that is its subject.
- Product and consumer names in sample data, such as `semstreams-hierarchy-test` and `c360.semspec...`.
- Harness tests whose subject is the pin, the ledger, issues or milestones.
- Message text in production code. #630 is about tests; four `graph-clustering` refusals that cite an
  issue or pull request comment get their own issue, #1059.

No test is added, removed or merged, and no assertion, input shape or expected result changes. A comparison of each
file's syntax tree before and after shows this: it may differ only at the places listed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The five cases and their forms.** Recommended: as in the table, all in this one pull request.
- **Sample data that only names a product stays.** Recommended: keep `semstreams-hierarchy-test`, which a comment on
  #630 lists. It is on 88 lines, states no history, and changing it would add more than half again to the diff. Other
  option: rename it here.
- **The table goes in `docs/testing.md`.** Recommended: there, because the rule's own text in the developer contract
  already points test authors to that guide and need not change. Other option: the developer contract.

## Impact

Test files in 25 packages, one saved fuzz input, `docs/testing.md`, and one line of `docs/admission-ledger.yaml`, which
names a renamed test file. #1057 also edits the ledger, so the two merge in order; no other open pull request touches
or plans to touch a file listed here.
