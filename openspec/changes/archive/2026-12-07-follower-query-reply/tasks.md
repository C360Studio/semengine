# Tasks: follower-query-reply

One PR. Gates per code task: `task verify` on a clean tree. Tests first, each seen to fail (a new symbol's test fails
to build) before the code.

## 1. Approval and order

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.
- [x] 1.2 A Fable session reads the design before any implementation, as the owner ruled for new exported surface in
  `graph/follower` (#891 comment 7482392508); its findings are written into `design.md` before 1.1's digest. Read at
  `07e2246e` (PR comment 7483097625): sound; producer from `Config.Key`, `Position.DamagedRefusal` dropped, marshal
  failure and zero position in Risks, fit in Context. Check: `design.md` § Context "Fable read".
- [x] 1.3 Merge `origin/main` once #897 has merged; re-read every premise below against the merged tree and correct
  its line numbers here. Check: `task spec:check`. Merged `022e155a` (no conflict): #897 changed `Open`'s wait and
  `ServeQueries` only; no `query.go` and no premise the judge approved moved, only line numbers, corrected below.

## 2. Shared pieces

- [x] 2.1 `graph.InvalidQueryRequest` and `graph.InternalQueryError` in `graph/query_request.go`; `DecodeQueryRequest`
  uses the first. Test first: `TestQueryRefusals` (class, code, message prefix, `errors.Is` on the wrapped error, for
  each); `TestDecodeQueryRequest` kept passing. The ledger `graph` contract names them. Premises:
  `graph/query_request.go:16-30`, `processor/graph-lexical/query.go:107-113`, `docs/admission-ledger.yaml:2217`. Check:
  `task verify`.
- [x] 2.2 `(*Follower).QueryPosition` and `Position.Reply` in `graph/follower`, the producer taken from `Config.Key`;
  the order rule stated once, in their doc comments. Tests first, in `graph/follower`: `TestQueryPositionOrder` (the
  spec delta's revision and producer, before-and-after and filter scenarios: each fails when the revision is read at
  reply time, the producer is not the key, or either count is dropped) and `TestQueryPositionRefuses` (not ready; not
  ready with `min_revision` above the floor refused `index_not_ready`, not `revision_not_reached`; `min_revision` above
  the floor with its class, code and detail; equal to the floor answered; a zero `Position` refused internal). The
  package comment and the ledger `graph/follower` contract name the piece. Premises:
  `processor/graph-index/query.go:50-89`, `graph/follower/follower.go:439,486`, `graph/follower/damaged.go:44-56`,
  `graph/follower/damaged_test.go:50-58`, `docs/admission-ledger.yaml:3757`. Check: `task verify`.

## 3. Adopters

- [x] 3.1 graph-index onto `QueryPosition`, `Position.Reply` and the two refusals (`outgoing` keeps its follower in a
  local for `DamagedRefusal`); its
  `position`, `queryRevision`, `reply`, `invalidRequest` and `internalError` go. Kept passing unchanged:
  `TestMinRevisionBoundary`, `TestQueryResponseCarriesIndexedRevisionAndProducer`,
  `TestQueryDuringStartupReplayIsIndexNotReady`, `TestDamagedEntityLeftOutAndNamed`. Premises:
  `processor/graph-index/query.go:50-97,130-149,168,254,295,422,463,499,633`. Check: `task verify`.
- [x] 3.2 graph-lexical's `search` onto `QueryPosition` (its scope filter) and `Position.Reply`, and the two refusals.
  Kept passing unchanged: `TestSearchMinRevisionBoundary`, `TestSearchPastDamagedEntity`. Premises:
  `processor/graph-lexical/query.go:51-91,107-113`. Check: `task verify`.
- [x] 3.3 graph-embedding onto the two refusals only; its readiness, `damagedSince` and `reply` stay. Kept passing:
  `TestHandlersDecodeStrictly`. Premises: `processor/graph-embedding/query.go:207-225`. Check: `task verify`.

## 4. Docs, issues, review, archive

- [x] 4.1 `component/README.md` § New component checklist, the developer contract's shared-helper table
  (`.agents/contracts/semengine-developer.md:148-151`) and `docs/repository-map.md:73` name the piece and the two
  refusals. Check: `task docs:check`; `task verify`.
- [x] 4.2 A comment on #888 adds graph-query's identical pair (`processor/graph-query/query.go:431-437`) and
  graph-ingest's inline copies (`processor/graph-ingest/query.go:77-78,101-102`) to its adoption list.
  Check: the comment's URL here.
  <https://github.com/C360Studio/semengine/issues/888#issuecomment-7484378174>
- [x] 4.3 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `1c53fa5e` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/898#issuecomment-7485462626>
- [x] 4.4 Archive: `openspec archive follower-query-reply` and spec sync in one documents-only commit. Check:
  `task spec:check`.
