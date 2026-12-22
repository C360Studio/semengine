# Tasks: follower-blocks-888

Track: `design` (`design.md`). One PR. Gate per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:9e1480c98253`, PR #1076 comment 7917733204.

## 1. Config decode (D1, D2, D3)

- [x] 1.1 graph-clustering's `decodeConfig` (`processor/graph-clustering/config.go:161-190`) keeps the removed-key
  refusal, then calls `component.DecodeConfig`. Check: `TestConfigRefusesKeyInAnotherCase` in the package fails on
  `main`'s decode and passes after; the removed-key tests still pass.
- [x] 1.2 graph-query (`processor/graph-query/component.go:68-84`), graph-gateway
  (`gateway/graph-gateway/config.go:111-126`) and objectstore (`storage/objectstore/component.go:205-218`) call
  `component.DecodeConfig`. Check: each package's `TestConfigRefusesKeyInAnotherCase`, through the factory and the
  port declarer, fails before and passes after.
- [x] 1.3 The websocket output (`output/websocket/config.go:86`) calls `component.DecodeConfig` in place of
  `SafeUnmarshal`. Check: as 1.2.
- [x] 1.4 graph-ingest's `resolveConfig` (`processor/graph-ingest/component.go:218-237`) calls
  `component.DecodeConfig`, after `main` holds #1075 or with the merge noted. Check: as 1.2; the refusal is class
  invalid. Implemented before #1075 merged; the merge of `main` comes on the coordinator's word.

## 2. Follower and query blocks (D1)

- [x] 2.1 graph-clustering's `validateInputs` (`config.go:91-108`) becomes `follower.CheckInputs(inputs, nil)`,
  `DefaultConfig` uses `follower.InputPort()`, and `ApplyDefaults` drops the startup defaults (`:133-138`). Check:
  `go test -race ./processor/graph-clustering/`; the input-refusal tests still refuse every case they did.
- [x] 2.2 The rule processor drops `defaultStartupAttempts`, `defaultStartupIntervalMs` (`processor/rule/config.go:70-71`)
  and their use (`processor.go:178-184`), passing zero to the follower. Check: `go test -race ./processor/rule/`.
- [x] 2.3 graph-query's `subscribeQueries` and `handlerFor` (`processor/graph-query/query.go:109-140`) become
  `follower.ServeQueries`; `decodeStrict` (`:385-395`) gives way to `graph.DecodeQueryRequest`; `invalidRequest`,
  `internalError` (`:455-461`) give way to `graph.InvalidQueryRequest`, `graph.InternalQueryError`. Check:
  `go test -race ./processor/graph-query/` and its integration tests (`task test:integration:changed`).
- [x] 2.4 graph-ingest's refusals at `processor/graph-ingest/query.go:84` and `:101` use `graph.InvalidQueryRequest`
  and `graph.InternalQueryError`. Check: `go test -race ./processor/graph-ingest/`.

## 3. Records

- [x] 3.1 File the `backlog` issue for the copies with no shared block (`design.md`, Context, last three rows); the
  PR body links it as a follow-up without a closing keyword. Check: the issue URL in the PR body. Filed as #1078.
- [x] 3.2 The PR body lists the letter-case refusal for the upgrade notes. Check: the PR body.

## 4. Verify and land

- [x] 4.1 `task verify` passes on a clean tree at the last code commit; the PR records the commit and result.
  `task verify` passed (`verify: ok`) on a clean tree at `2c655629`, before PR #1075 merged.
- [x] 4.2 Another agent's approving review record names the head; `reviewed-by:` is in the PR body.
  codex (gpt-6.3-astra, high), APPROVE at `4cf17808`, comment 7931493875.
- [x] 4.3 Archive the change (`openspec archive follower-blocks-888`) in one documents-only commit.
