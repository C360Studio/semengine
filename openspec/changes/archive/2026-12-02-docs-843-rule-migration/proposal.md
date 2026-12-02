# Proposal: docs-843-rule-migration

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:fdc176c978be

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the change adds one
consumer migration page, as the other ported packages have. Closes #843.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Where the page lives.** Recommended: `processor/rule/MIGRATION.md`, linked from `processor/rule/README.md`, as
  `processor/graph-query`, `processor/graph-clustering` and the others do. Other option: a section in
  `processor/rule/README.md`.
- **What it lists.** Recommended: the nine rows of #843, each checked against the code on `main` and cited by file and
  line, plus any other break a SemStreams rule user hits that `processor/rule/docs/` already states in passing, with
  breaks that fail silently first. Other option: the nine rows only.
- **Typed payloads.** Message rules key only `core.json.v1` today; the owner ruled on 2026-12-02 (#837, placed in
  alpha.11) that a typed payload stating its entity will be keyed. Recommended: the page states today's behaviour,
  tells a consumer to keep keyed rule input on `core.json.v1` for now, and says a later release keys a typed payload
  that states its entity, without an issue number (the docs rule on port history). Other option: name #837 in the
  page.
- **The review's load counts** (all 7 semboids rules load; 45 of semteams' 49). Recommended: leave them out of the
  page; they were measured once at `65bd735b` and go stale. Other option: add them as a "what to expect" note citing
  the sister repositories' commits.

## Why

semteams and semboids both move onto `processor/rule` next, and it is the one ported package with no migration page.
The breaks are written down, but across the rule docs, the README and the code. Two of them fail silently: the entity
input sees every organisation's entities once `entity_watch_buckets` is gone, and the firing cap of 3 never resets.

## What changes

- New `processor/rule/MIGRATION.md`.
- `processor/rule/README.md` links to it.

## Impact

Documents only; no behaviour changes. #831, #832 and #833 change rule behaviour and land before this in the milestone
order; this branch merges `main` after each and the page describes `main` as it stands at review. #842 (PR #854)
edits `processor/rule/docs/examples.md` and `operations.md`; this change does not edit those files.
