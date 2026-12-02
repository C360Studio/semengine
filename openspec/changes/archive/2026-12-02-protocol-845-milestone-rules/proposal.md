# Proposal: protocol-845-milestone-rules

Approved-by: owner, 2026-12-02 in Enjoy, proposal at `68fe3a22` approved as proposed; recorded on #845 (comment 7346557697)

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the change is the
shared protocol's text on what gates a release, one rule row, and one paragraph of the repository map. Closes #845.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another. The four rules themselves are the
owner's ruling of 2026-12-02 on #845; these are the choices the ruling leaves open.

- **The size is written as "about 5 to 8 issues, a coordinator run of a day or less".** Recommended: that wording, as
  a guide a reviewer applies, not a count a gate enforces. Other option: a hard number.
- **Enforcement is review.** `ateam state queue-check` already reports a finished milestone left open, an unplaced
  issue, and a milestone over `queue.max_milestone_issues` (15 unless set). Recommended: name it as the tool and leave
  its setting alone, since `backlog` is over any release-sized number by design and a lower number adds no signal for
  release milestones that the rule does not already give. Other option: set it to 8 in `.agents/ateam.json`, which
  makes this a code pull request.
- **Who may add to an open release milestone.** Recommended: the owner, or a judge in hold-my-beer mode, as the
  coordinator contract already says for any question of milestone scope. Other option: the claiming developer.
- **`AGENTS.md` gets one row and loses a clause.** The file is 48 bytes under its 24,000-byte limit. Recommended:
  shorten its "Milestones" line under "Where state lives", which describes the closed setup and slice milestones, and
  drop "(under 24,000 bytes)" from its first paragraph, which the size rule's own row already states. Other option:
  no row, protocol text only.

## Why

`v0.1.0-alpha.9` ran 7.5 days from tag to tag and 35 merged pull requests. It opened with about 9 issues and closed
with 33; 18 were created after the tag before it, and 3 were harness upgrades. The three releases before it were 7 to
19 pull requests each. The owner asked for smaller and tighter milestones (#844 has the measurements).

## What changes

- `.agents/protocol.md`, "What gates a release": one milestone per pre-release tag, and the four rules: one
  consumer-visible capability, scope fixed when it opens, no harness upgrades, a whole-repository review at each tag.
  The sentence about setup and slice milestones, all closed, goes.
- `AGENTS.md` and `.agents/rules-index.md`: one `review` row in "Workflow, review, and merge gates"; in `AGENTS.md`
  the "Milestones" line under "Where state lives" is shortened and the size clause leaves the first paragraph.
- `docs/repository-map.md`, "Releases and milestones": the open milestones as they are now.

## Impact

Documents only. No Go, spec or contract change. No open pull request touches these files (only Dependabot's are
open). #842 changes other parts of `docs/repository-map.md`; whichever lands second merges `main`.
