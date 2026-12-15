# Proposal: docs-only-checks-1002

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:c6f66954ab26

Track: `quick`: agent guidance text only; no spec Requirement, capability, command or CI job changes. Closes #1002.

## Why

The developer contract says a step is done when `task verify` passes on its exact commit, with no exception
(`.agents/contracts/semengine-developer.md:476` on `main` at `1ac93950`). Developers read that as covering the archive
commit, which changes only documents, and run about 13 minutes of tests on code the commit did not touch. The
preflight skill already selects a few short checks for such a commit. The stricter text wins in practice.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **What counts as a documents-only commit.** Recommended: the definition the protocol already gives under
  "Cross-agent review", which the merge check also uses: every changed file is `.md`, or `.yml`, `.yaml` or `.json`
  under `openspec/`, and none is an agent instruction file. A change to a contract, a skill, `AGENTS.md` or the
  admission ledger still takes the full `task verify`. Other option: also exempt agent instruction files.
- **What the handoff names.** Recommended: name the documents-only commit and its preflight results. If this branch
  also changes code, cite the clean-tree `task verify` pass on its last code-changing commit, with only documents-only
  commits since. A merge of `main` still takes full verification. A branch with no code change needs no `task verify`
  run. Other option: name only the documents-only commit, even when the branch changes code.
- **Re-review of a documents-only fix.** Recommended: the reviewer applies preflight to the changes since the reviewed
  commit, in place of the full rerun `review-pr` § 4 asks for. The initial code review and code changes keep full
  verification. Other option: the reviewer still reruns `task verify` after a prose fix.

## What changes

- `.agents/contracts/semengine-developer.md` § Handoff: the exception, beside "A step is done", naming the preflight
  skill as the place that lists the checks.
- The other places that state the rule without the exception:
  - `.agents/contracts/semengine-reviewer.md` § Finding and verdict format: what a `PASS` rests on.
  - `.agents/protocol.md`, "Cross-agent review": the result a review request names, the evidence rule, and the
    re-review rule above, stated as this repository's reading of `review-pr` § 4 ("rerun `task verify`").
  - `.agents/rules-index.md`: the "A step is done" row.
  - `AGENTS.md`: the same row, in no more bytes than it uses today (the file is 23,998 bytes; the limit is 24,000).

The preflight skill needs no edit. The `review-pr` skill is ateam's text, kept unedited: its § 3 asks for `task verify`
on the initial review of a code pull request, which stays true, and the protocol rule covers its § 4.

Not here, as #1002 says: which tests CI runs when the archive commit is pushed, and the local verify after a merge of
`main`.

## Impact

Five agent instruction files, so this is a code pull request for review. #997 also edits agent guidance and comes
later in the order; it merges `main` after this.
