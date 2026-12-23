# Tasks: batched-incoming-1016

Track: `design` (`design.md`). One PR. Gate per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The listing and the two verbs (D1, D3)

- [ ] 1.1 `KVStore.KeysByFilter` takes one or more filters (`natsclient/kv.go:617`, `keysByFilter`), passing nats.go a
  copy, since `WatchFiltered` rewrites the slice it is given. Check: the `transport-client` scenarios.
- [ ] 1.2 `graph.MaxIncomingEntities` (256) and `IncomingEntry.ToEntityID` (`graph/query_index_types.go:12`). Check: the
  package's wire tests name `to_entity_id`.
- [ ] 1.3 `handleQueryIncoming` (`processor/graph-index/query.go:107`) takes `entity_id` or `entity_ids` and makes one
  listing. Check: the `graph-index` scenarios, the largest request on a real server among them.
- [ ] 1.4 `relationships` (`processor/graph-query/query.go:277`) passes `entity_ids` on for `incoming`; `incomingRows`
  (`:341`) takes each row's target from the reply and refuses a row without one. Check: the `graph-query` scenarios;
  path search's tests pass unchanged.

## 2. The client and the walk (D2, D4)

- [ ] 2.1 `RetrievalClient.Neighbors` and `Neighbors.Edges` change (`pkg/fusion/retrieval.go`), with every caller and
  test double here. Check: `go vet -tags integration ./...`.
- [ ] 2.2 `fusionnats.Client.Neighbors` batches incoming reads. Check: the `fusion` scenarios for the NATS client.
- [ ] 2.3 `computeImpact` (`pkg/fusion/engine_facets.go:52`) reads a level per call and splits a failed one. Check: the
  `fusion` scenarios. `TestImpactMatchesSingleReads` uses generated graphs, because the law is equality with a
  reference walk and the inputs (cycles, sharing, the cap) interact; each named case also runs on its own first.
- [ ] 2.4 Each new assertion is shown able to fail with `task mutate:check`; the results go in `notes/`.

## 3. What consumers read

- [ ] 3.1 `pkg/fusion/MIGRATION.md`, "Changes that stop your build": the new `Neighbors`, and how a wrapper that filters
  it covers every requested ID. Check: the entry names SemSource's four places and shows a filter before and after.
- [ ] 3.2 READMEs of `pkg/fusion`, `processor/graph-index` and `processor/graph-query`, and the PR body's upgrade notes.
  Check: `task docs:check`; no text still says `Neighbors` or `incoming` takes only one entity.
- [ ] 3.3 On a copy of SemSource, never the repository, the build fails at the places `MIGRATION.md` names. Check: the
  compiler output in a PR comment.

## 4. Verify and land

- [ ] 4.1 `task verify` passes on a clean tree at the last code commit; the PR records the commit and result.
- [ ] 4.2 Another agent's approving review record names the head; `reviewed-by:` is in the PR body.
- [ ] 4.3 Archive the change (`openspec archive batched-incoming-1016`) in one documents-only commit.
