# Proposal: docs-883-semmachina-consumer

Approved-by: Coby Leuschke (2026-12-06) sha256:44f30bdb3087

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the change is one
sentence of `AGENTS.md` and one row of `docs/inventory-scope.md`. Closes #883.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another. That SemMachina is a consumer is
the owner's statement of 2026-12-06; these are the choices it leaves open.

- **What an agent may read from semmachina.** `docs/inventory-scope.md` says adding a repository is an owner ruling.
  Recommended: its migration brief (`docs/proposals/semvocab-ruleset-packs.md`) and its use of the surfaces that brief
  names: vocabulary packs through semvocab, projection contracts, rule deadlines and cron, and merged search. Other
  options: the brief only; or symbol-level use of every SemEngine package it imports, as semteams has.
- **Its role is written "migrating consumer".** Recommended: that, since it is neither a first-wave consumer nor the
  verification consumer. Other option: another name of the owner's.
- **`AGENTS.md` says "Consumers:" where it said "Starter consumers:".** SemMachina did not start with the others, so
  "starter" no longer fits the list. Other option: keep "Starter consumers" and add a clause for semmachina, which
  needs about 25 more bytes found elsewhere in the file.
- **`AGENTS.md` loses three words to stay under its limit.** The file is 1 byte under 24,000 and the name adds 12.
  Recommended: "`task --list` shows every command with its rationale" becomes "`task --list` shows every command and
  why", which with the change above leaves the file 8 bytes under. Other option: a trim of the owner's choosing.
- **`docs/setup-plan.md` is not changed.** Its line 9 names four consumers as the plan was approved. Other option:
  amend it too.

## Why

The owner said on 2026-12-06 that SemMachina is being migrated to SemEngine. `AGENTS.md` names four consumers, and
`docs/inventory-scope.md` lists semmachina as "post-MVP or not returning" with nothing an agent may read. Reading its
migration brief that day, on the owner's request, found one false assumption about SemEngine (#882) and a design
input for #350.

## What changes

- `AGENTS.md`, "What this is for": "Consumers: semsource, semconnect, semteams, semboids, semmachina; semembed,
  seminstruct are support services." In "Commands": "`task --list` shows every command and why."
- `docs/inventory-scope.md`: one sentence in "Starter set" saying semmachina joined as a migrating consumer on
  2026-12-06; a row for semmachina after semboids (SemStreams dependency `beta.160`, measured 2026-12-06 in its
  `go.mod`); and semmachina leaves the "post-MVP or not returning" row.

## Impact

Documents only. No Go, spec or contract change, and no rule row changes, so `.agents/rules-index.md` is untouched.
Open pull requests: #880 (guidance, #873) edits `AGENTS.md` rows and meets the same byte limit; this change leaves
the file 7 bytes smaller, and whichever lands second merges `main`. #879 and #881 touch neither file.
