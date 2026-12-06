# Proposal: skill-714-loop-supervision

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:792f509f69fc

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the change is agent
guidance (a skill, its adapter, role-contract text). Closes #714.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The change also carries the rule engine's orchestration guidance.** The approved split plan gives this PR the
  pin's `orchestration-check` skill, the reviewer's "Rules and orchestration" and the developer's "Orchestration"
  sections, and the "rules carry references" clause (`split.md`, row 13 and "ADRs and guidance"; #714's comment).
  Recommended: carry them here, adapted. Other option: the loop skill and its line only, the rest filed as an issue.
- **No `AGENTS.md` or rules-index row.** The reviewer contract asks a new rule to add a row in the same change. #714
  asks for none until a check exists, and the guidance carried with the rule processor and graph-ingest added none.
  Recommended: no row; each new contract line says it is review only. Other option: add `review` rows.
- **Name and place.** #714 leaves the name open and writes `skills/`; every skill here lives in `.agents/skills/`.
  Recommended: `.agents/skills/loop-supervision/`, Claude command `/loop-supervision`.
- **What the carried text drops.** The pin's text names code SemEngine does not carry: `publish_agent` and agent
  roles, LLM-authored predicate values, and a concepts page. Recommended: drop those parts and point at what exists
  (the per-action firing cap, `pkg/lifecycle`, `lifecycle_transition`/`_fail`, the deadline timer).

## Why

Five products were read for how they watch and measure loops: work that repeats or retries until a goal or is
stopped. Each lacked some of the same basics (#714). The rule engine now has what the answers point at: the per-action
firing cap, cron, hot reload and the deadline timer, with `pkg/lifecycle` as the state machine. A skill asked at design
time turns the findings into six questions. The orchestration guidance is the rest of the rule engine's carried
lessons; without it the package has landed without its guidance (architect contract, "Guidance returns with the
package").

## What changes

- `.agents/skills/loop-supervision/SKILL.md`: the six questions, what each points at, and one worked example each from
  code on `main`. It cites ADR-111 Decision 1 rather than restating it, and names #704 and semvocab#46 as open. Shape
  and length match `entity-or-bucket` and `kv-or-stream`.
- `.agents/skills/orchestration-check/SKILL.md`: the pin's skill, adapted (decision 4).
- A Claude adapter for each under `.claude/skills/`, and both listed in `.agents/README.md` with the other
  engine-capability skills.
- `.agents/contracts/semengine-reviewer.md`: a "Rules and orchestration" section carrying the pin's bullets, adapted,
  and one line asking that a design adding repeating work answers the six questions (review only); "Graph and state
  ownership" gains the "rules carry references" clause in place of the sentence saying it returns later.
- `.agents/contracts/semengine-developer.md`: an "Orchestration" section carrying the pin's, adapted.

## Impact

Documents only, but `.agents/contracts/` makes it a code PR for the merge check and a gate-file change: the owner
approves last, naming the head. No Go, spec or `AGENTS.md` change. No open PR touches these files (only Dependabot PRs
are open).
