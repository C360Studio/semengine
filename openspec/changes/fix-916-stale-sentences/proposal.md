# Proposal: fix-916-stale-sentences

Approved-by:

Track: `quick`. No spec Requirement is added or changed: the change corrects documents, doc comments, one spec's
Purpose paragraph and one line of the `task status` script that are stale or false at `8a01b534`. Closes #916.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **`/readyz` during an index build: say it does not wait.** A follower's `Start` returns before its replay, so
  `/readyz` answers ready while graph-index and the other derived indexes still refuse with `index_not_ready`.
  Recommended: `docs/contract.md` says so and names what does show a finished build (`GRAPH_STATUS`
  `bootstrap_complete`, the `*_bootstrap_complete` gauge). Other option: make `/readyz` wait, a code change filed as
  its own issue.
- **`index_not_ready`: split rebuilding from a lost feed.** Recommended: "still rebuilding" stays "retry later"; a
  lost feed holds until the component's process restarts, so retrying does not clear it. Other option: none.
- **`task status`: count graph-query as ported.** Recommended: drop its hard-coded "partial" branch in
  `scripts/port-status.sh`, so the scoreboard reads 56 ported and 1 partial. Other option: none.
- **#893's five sentences stay out.** The owner's comment on #916 lets this pull request take them; the milestone
  order lists #893 as its own step after this one, and the coordinator routed it that way. Recommended: keep to
  #916's sentences; #893 gets its own pull request. Other option: take both here.

## Why

`docs/repository-map.md` is the list of what exists (anything missing "does not exist yet"), and it omits
graph-index-temporal, names tags up to alpha.9 and capabilities up to 33 of 63. A consumer reading graph-query's
README is told the temporal responder is absent and may leave `temporal_enabled` off. An operator routing traffic on
`/readyz` sends callers into `index_not_ready` for the whole index build.

## What changes

- Temporal responder present: `processor/graph-query/README.md`, `graph/query_verbs.go` doc comment.
- `docs/repository-map.md`: a `processor/graph-index-temporal/` row, the tag range, the "Releases and milestones"
  paragraph, and the full capability list.
- `docs/contract.md`: `/readyz`, `index_not_ready`, and the tier 0 row naming area and time-range search.
- graph-query no longer "lands in steps": `scripts/port-status.sh`, `.agents/skills/query-pattern/SKILL.md`,
  `openspec/specs/graph-query/spec.md` Purpose, the `docs/admission-ledger.yaml` graph-query `known_risks`.
- Smaller: `processor/graph-query/MIGRATION.md` `spatial` row adds `unusable_locations`; `graph/README.md` counts
  five derived-index verbs and lists `mergedSearch`; `processor/graph-index-spatial/README.md` time bullet adds "or
  once its caller's context has ended"; `graph/geo/geojson/doc.go` drops the marketing clause.

## Impact

Documents, Go comments and one script line; no behaviour of the engine changes. The Go comment, script and ledger
edits make this a code pull request for review. Open pull requests #920, #922, #923 and #924 come first in the
milestone order; #923 edits `processor/graph-index-spatial/README.md` and #922 the graph-readiness spec. This branch
merges `main` after each and re-reads the sentences it touches.
