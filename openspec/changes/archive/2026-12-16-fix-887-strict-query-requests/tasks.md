# Tasks: fix-887-strict-query-requests

One PR. Tests first, each seen to fail before the code. `task verify` runs on a clean tree at the last code
commit; before it, each code task runs its own tests.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 2. Code

- [x] 2.1 graph-query's `relationships` decodes strictly and sends `{entity_id, min_revision}` (D2). Tests first:
  `TestRelationshipsRefusesUnknownKey` (each direction, the key named, no index request) and
  `TestRelationshipsEnvelopeKeepsIndexRevision` asserting the exact bytes the index receives. Premise:
  `processor/graph-query/query.go:294-313`. Done before 2.2, so no commit breaks `relationships`.
- [x] 2.2 graph-index's eight verbs decode with `graph.DecodeQueryRequest`, an empty `predicateList` body still
  accepted (D1, D4). Test first: `TestQueryRequestsDecodeStrictly`, one case per graph-index row of
  `graph.QueryVerbs()`, an otherwise valid request with a misspelled key and one with trailing data; and
  `TestPredicateListEmptyBodyListsAll`, which passes before and after. Premises:
  `processor/graph-index/query.go:58,194,240,355-366,405,436,574`.
- [x] 2.3 graph-ingest's five verbs decode with it, the four forwarded ones accepting `min_revision` (D1, D3). Tests
  first: `TestQueryRequestsDecodeStrictly`, one case per graph-ingest row, `appliedSequence` refusing `min_revision`;
  and `TestAuthorityReadsIgnoreMinRevision` in graph-query, `entity`, `batch`, `prefix` and `prefixIDs` answered over
  real graph-ingest with a `min_revision` no write has reached. Premises: `processor/graph-ingest/query.go:74,118,290`,
  `processor/graph-ingest/applied_sequence.go:29`.
- [x] 2.4 One mutation check per changed decode site (the lenient decode put back; the `min_revision` field dropped),
  outcomes in `notes/2.4.md`.

## 3. Docs, review, archive

- [x] 3.1 The three components' READMEs, `processor/graph-query/MIGRATION.md` (the refusal, and graph-query upgraded
  before graph-index), `.agents/skills/query-pattern/SKILL.md`, doc comments naming the old pass-through
  (`processor/graph-query/query.go:290-293`) and the ledger rows say what is refused. Check: `task docs:check`.
- [x] 3.2 Another agent's review approves the head; its record is on the PR. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1007#issuecomment-7770159229>.
- [x] 3.3 Archive with spec sync in one documents-only commit. Check: `task spec:check`.
