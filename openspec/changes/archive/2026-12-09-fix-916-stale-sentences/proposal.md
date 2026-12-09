# Proposal: fix-916-stale-sentences

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:02a968121c1f

Track: `quick`. No spec Requirement is added or changed: the change corrects documents, doc comments, one spec's
Purpose paragraph and one branch of the `task status` script that are stale or false at `8a01b534`. Closes #916
and #893.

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
- **Include #893's five stale sentences.** This PR corrects all five items in #893 together with #916 and closes
  both issues, as the owner directed. No separate #893 PR is needed. Both follow the four earlier code-fix PRs.

## Why

`docs/repository-map.md` is the list of what exists (anything missing "does not exist yet"), and it omits
graph-index-temporal, names tags up to alpha.9 and capabilities up to 33 of 63. A consumer reading graph-query's
README is told the temporal responder is absent and may leave `temporal_enabled` off. An operator routing traffic on
`/readyz` sends callers into `index_not_ready` for the whole index build. A new component's author follows a
reference row, two comments, a map line and a skill that no longer match the code.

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
- #893, the five sentences a new component's author reads: `component/README.md` names `processor/graph-index`
  (it uses every shared piece and owns catalog buckets) as the bucket-owning reference in place of graph-clustering;
  graph-lexical's `Health` comment names the follower's stuck states; `component/port_kv.go` says composition refuses
  a second writer of one bucket; `docs/repository-map.md` adds `component` as a user of `internal/keycase`; the
  `new-payload` skill names `message.RuleReadable` and `message.RuleKeyed` beside `graph.Graphable`.

## Impact

Documents, Go comments and one script branch; no behaviour of the engine changes. The Go comment, script and ledger
edits make this a code pull request for review. Open pull requests #920, #922, #923 and #924 come first in the
milestone order; #923 edits `processor/graph-index-spatial/README.md`, #922 the graph-readiness spec and #924 the
admission ledger. This branch merges `main` after each and re-reads the sentences it touches.
