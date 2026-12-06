# Design: adopt-ateam-v049

## Context

The pin moves from ateam v0.4.5 to v0.4.9 and turns on hold-my-beer mode (proposal). Two capabilities change: the
`harness-boundaries` pin, and the `merge-gate` documents-only scenario, because the v0.4.9 merge check counts
`.claude/skills/review-pr/` as code (`internal/review/gate.go:842-846` at v0.4.9; v0.4.5 `gate.go:717-721` did not).

## Goals / Non-Goals

Goals: every pin site at `v0.4.9`; ateam's template files unedited; SemEngine's own text and both specs say what the
v0.4.9 gate does. Non-goals: milestone `Order:` lines, a `gate-files.yml` workflow, ateam's `openspec/config.yaml`
`rules:` block (never adopted here, so its v0.4.9 edits have nothing to merge into).

## Decisions

- The documents-only scenario names `.claude/skills/review-pr/` beside `.agents/skills/review-pr/`: the spec follows
  the pinned gate, which is stricter, and the stricter classifier stays.
- No new requirement: both deltas modify one existing requirement each.

## Risks / Trade-offs

- A PR that edits only the Claude review-pr adapter now needs a review record; that is the gate's behaviour once the
  pin lands, with or without this text.
- `AGENTS.md` is 48 bytes under its cap, so later rule rows must save as much as they add.
