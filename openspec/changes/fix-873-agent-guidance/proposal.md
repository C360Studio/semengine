# Proposal: fix-873-agent-guidance

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:9865fd2d0919

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the change makes the
guidance an agent reads first describe what the tree already does. `graph-entity-writes` already states the mutation
lane ("The mutation lane accepts reserved sources"). Closes #873.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **When a type is a registered payload.** Recommended: three cases, written in the `new-payload` skill, with the
  `AGENTS.md` row and its `rules-index.md` row reworded to name them: an input that reads without knowing the type
  (graph-ingest's stream lane, the object store's input, the rule message input) takes a `message.BaseMessage` with a
  registered payload; a subject whose type the subject fixes takes an exported struct declared beside the subject; a
  KV record is its bucket owner's struct. Other option: keep "polymorphic" and define it in the skill only.
- **Framework code writes entities through the mutation protocol.** Recommended: the `AGENTS.md` row, its
  `rules-index.md` row and both contracts name a third writer, the mutation protocol (`pkg/projection.MutationClient`
  from outside the repository), beside a `graph.Graphable` payload and an owned bucket. Other option: none; the stream
  lane refuses the reserved sources, so lifecycle, rule and projection cannot use the other two.
- **Where "how to write an entity" lives.** Recommended: a section in the existing `entity-or-bucket` skill, which
  already decides where a fact lives. Other option: a new skill beside `query-pattern`, with an adapter for each host.
- **Which component a new one copies.** Recommended: a "New component" section in `component/README.md` that replaces
  the hand-written example (`:44-125`, matching no component) with three references, graph-lexical (a follower with
  query verbs), graph-clustering (a follower writing its own catalog bucket, declared as #875 rules) and graph-query
  (a stateless responder), and a short checklist; one line in the developer contract links to it. Other option: keep
  an example and rewrite it against the tree.
- **Where the shared helpers are listed.** Recommended: a short table in the developer contract naming `pkg/retry`,
  `internal/kvwatch`, `internal/revcoalesce`, `internal/dispatch` and `KVStore.UpdateWithRetryRead`, and the job each
  does. Other option: an `AGENTS.md` row, which is at 23,999 of its 24,000 bytes and needs a matching index row.
- **`message/README.md` is cut to the codec contract** and points at the `new-payload` skill. Recommended: drop the
  custom-payload example that does not compile, the flow engine and `input_types`, the enrichment pattern and the
  legacy-migration section. Other option: rewrite each section against the tree.
- **One error message changes.** Recommended: graph-ingest's unregistered-message-type refusal names the fix (call
  the declaring package's `RegisterPayloads`, for `pkg/lifecycle` `lifecycle.RegisterPayloads`), and `docs/boot.md`
  tells a `pkg/lifecycle` consumer to call it. Other option: the docs line only.

## Why

The spatial and temporal ports (#869, #870) come next, and an agent writes them by copying what it finds. The
whole-repository review at `v0.1.0-alpha.11` found the first pages it reads teaching an example that matches no
component, an entity-write rule that omits the path every framework writer uses, a payload rule with an undefined
word, and helpers no page names.

## What changes

Each item of #873: `AGENTS.md`, `.agents/rules-index.md`, the developer and reviewer contracts, the `new-payload`,
`query-pattern`, `kv-or-stream` and `entity-or-bucket` skills, `message/README.md`, `component/README.md`,
`graph/README.md`, `docs/boot.md`, and the doc comments item 7 and item 12 name.

## Impact

Documents, Go doc comments and one error string; no behaviour changes. The contract and Go edits make this a code
pull request for review. `AGENTS.md` stays under 24,000 bytes, so the two reworded rows are paid for by trimming
words elsewhere in it. #875 (draft PR #879) lands first and may edit `component/README.md` and the contracts; this
branch merges `main` after it.
