# Tasks: add-applied-sequence-read

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (Enjoy conversation, 2026-12-03, at `sha256:fca6c73c5f16`).

## 1. Declare the verb

- [x] 1.1 Tests first, each seen to fail: `TestQueryVerbsDeclareEachRespondersVerbs` holds the `appliedSequence` row
  (bare, `graph.AppliedSequenceResponse`); `TestAppliedSequenceReached` checks, with literal records, absent,
  other generation, below, equal, above, and a current generation that differs. Examples suffice: the answer is
  one equality and one ordering, and the table holds each boundary on both sides. Premises:
  `graph/query_verbs_test.go:16-30`, `processor/graph-ingest/keyed_ingest.go:51-111`. Check: each failed against the
  base, then passes.
- [x] 1.2 The row in `graph.QueryVerbs()` and its doc comment; `graph.AppliedSequenceRequest` and
  `graph.AppliedSequenceResponse`. Premises: `graph/query_verbs.go:55-81`, `graph/exact_entity.go:22-25`,
  `graph/query_prefix_types.go:85-93`. Check: 1.1 passes; `task verify`.

## 2. Serve it

- [x] 2.1 Integration tests first, each seen to fail: applied fence answers true, a later sequence false, an entity
  never written false, a removed record false, a late input after the fence leaves it true, a stream recreated while
  running answers false for an old record at or past the request, and each refusal with its class and code;
  `TestRepliesMatchTheirTableEntries` sends the new verb a request, on a fixture with a bound input stream. Premises:
  `processor/graph-ingest/guard_generation_integration_test.go:71`, `query_verbs_integration_test.go:160-240`.
  Check: each failed against 1.2, then passes.
- [x] 2.2 The handler and its `queryHandlers` entry: validate, check the stream against the bound set, read the
  durable record, read the stream's creation time, answer. Premises: `query.go:28-37,64-104,373-398`,
  `keyed_ingest.go:70-78,177-179,470-486`, `consume.go:183-200`, `readiness.go:27-41`, `component.go:648-652`.
  Check: 2.1 passes; `task verify` on a clean tree.

## 3. Docs, review, archive

- [x] 3.1 graph-ingest README's verb table and delivery bullet, `graph/README.md`'s verb lists, and the
  `query-pattern` skill's table, step 4 and "Reading your own write" describe the verb, its answer, its one-stream
  limit and its refusals. Premises:
  `processor/graph-ingest/README.md:22-42,146-170`, `graph/README.md:44-59`,
  `.agents/skills/query-pattern/SKILL.md`. Check: `task docs:check`.
- [x] 3.2 Another agent's review approves the head; its record is on the PR. Check: the record's URL
  (<https://github.com/C360Studio/semengine/pull/866#issuecomment-7386188691>).
- [x] 3.3 Archive: `openspec archive add-applied-sequence-read` and spec sync, in one documents-only commit. Check:
  `task spec:check`.
