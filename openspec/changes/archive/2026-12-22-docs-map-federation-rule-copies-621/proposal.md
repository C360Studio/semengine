# Proposal: docs-map-federation-rule-copies-621

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:c71daa2b86b2

Track: `quick`: Markdown only, no Requirement added or changed. Closes #621, #848, #841 and #1045. Milestone
`v0.1.0-alpha.20`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Point at the live list where a list went stale.** The repository map's capability list, latest tag, open
  milestones and ledger entry count were each right once. Recommended: name the command that lists them
  (`ls openspec/specs`, `git tag`, `gh`), as the `docs/adr/` row does. Other option: correct the values by hand, to go
  stale at the next change.
- **Say that a `nats` input does not split work.** #841 suggests "message-only packs may be replicated". That holds for
  `jetstream` inputs, which share one consumer; every copy evaluates every message of a `nats` input, as
  `configuration.md` already says. Recommended: only a pack whose inputs are all `jetstream`, with no enabled cron rule,
  is described as safe to replicate. Other option: the issue's shorter rule, which contradicts that line.
- **Keep the federation page's two examples, marked as not runnable.** Recommended: a note above them gives the
  reasons. Other option: rewrite them for today's configuration, which cannot be tested while no WebSocket input exists.

## Why

- `docs/repository-map.md` has no row for `pkg/fusion` and `pkg/fusion/fusionnats` (#621). It leaves
  `max-delivery-observability` out of the capability list, stops at alpha.15 while alpha.18 is tagged, and names
  `Analyze` as the boot check where `service/component_manager.go` and `composition/validate.go` call
  `AnalyzeConfigured` (#1045). Found on the way: it counts 125 ledger entries where the ledger has 151.
- `docs/concepts/16-federation.md` says `graph`, graph-ingest and `config.Manager.Start` are not ported; all three are
  (#848).
- The rule docs invite replicas of a pack in two places and require one copy in three, with no page that says which
  applies when (#841).

## What changes

- **`docs/repository-map.md`:** the two missing rows (the first also names `pkg/fusion/fusionvocab`), the boot check's
  name and what it adds to `Analyze`, and the pointers of the first decision.
- **`docs/concepts/16-federation.md`:** the header lists what is here (identity, `graph`, graph-ingest, the import lane,
  the platform mint) and what is not (the WebSocket input, the payload-registry concept page). The authority correction
  names graph-ingest's call. The note on the examples gives three reasons they do not run: no `input/websocket`; a
  component entry needs `type`, `name` and `enabled`; and the graph-ingest port lacks `"import": true`, without which
  entities from another deployment are refused.
- **`processor/rule/docs/configuration.md`:** one section, "How many copies of a pack to run", with the rule per kind of
  input, and the case #841 describes: a replicated pack that gains a cron rule or an entity input while in use. The
  `pack_id`, `jetstream` input and cron passages link to it.
- **`entity-watching.md` and `operations.md` there:** their one-copy sections keep the limit and its reason, which
  `rule-processor` requires of `entity-watching.md`, and link to that section.

## Impact

No Go, no spec, no gate file, no agent instruction file. PR #1081 has the milestone's other stale-document issues and
shares no file with this one, so either may merge first. Whether the processor should detect a second copy, #841's
second direction, is #1082 and is not decided here.
