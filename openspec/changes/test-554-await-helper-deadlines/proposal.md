# Proposal: test-554-await-helper-deadlines

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:b0192457fcd4

Track: `quick`. Four test files and the own-deadline record change; no spec Requirement is added and no capability
under `openspec/specs/` changes. Closes #554. Milestone `test-discipline`.

## Why

Three test waits set a deadline of their own on work that must finish, which `docs/testing.md` forbids
(`go test -timeout` is the one deadline):

- `processor/graph-index/index_integration_test.go:204-214`: `await` polls under
  `context.WithTimeout(t.Context(), waitBound)` (60 s). All 21 `await` calls in the package go through it.
- `graph/follower/follower_integration_test.go:313` and `:800`: two `probe.Await` polls under the same 60 s.
- `processor/graph-ingest/merge_entity_integration_test.go`: six tests run every operation under
  `context.WithTimeout(t.Context(), 60*time.Second)` (added to #554 on the owner's decision of 2026-12-08).

Before a deadline goes, the guide asks whether the awaited call has a shorter fallback of its own. nats.go v1.56.0 has
one: a JetStream API call on a context with no deadline gets 5 s (`jetstream/jetstream.go:461`, `:1277-1282`; used by
KV get, `stream.go:566`, and publish, `publish.go:248`). A probe at v1.56.0, with a responder that never answers:
`js.Stream(context.Background(), …)` fails with `context deadline exceeded` after 5 s; under a one-hour timeout it
waits until cancelled (8 s). Probe and output are on the pull request.

- The polls are safe on `t.Context()` alone. `probe.Await` polls again after a failed observation
  (`internal/harness/probe/await.go:28-46`), so a 5 s timeout on one observation is one more poll, and the poll can
  fail only when its context ends: a condition never met hangs until `go test -timeout`.
- The merge-entity tests make direct calls, so on `t.Context()` alone each KV read and write would get nats.go's 5 s,
  shorter than today's 60 s. They take a one-hour budget instead, which makes the 5 s unreachable and cannot end before
  `go test -timeout`; the own-deadline check does not count exactly `time.Hour`.

## What changes

- `await` and the two follower polls wait under `t.Context()`. `waitBound` stays in both packages for what still takes
  a bound (graph-index: a cleanup's `Stop`; follower: natsfixture's stack waits, request timeouts, cleanups), with its
  doc comment saying so.
- The six merge-entity budgets become `time.Hour`, and the file's header says why.
- `ownDeadlineRecord`: `graph/follower` 3 to 1, `processor/graph-index` 6 to 5, `processor/graph-ingest` 150 to 144.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Merge-entity tests take an hour, not `t.Context()` alone.** Recommended: it makes nats.go's 5 s per call
  unreachable, as `docs/testing.md` asks. Other option: `t.Context()` alone, which leaves each call 5 s, shorter than
  today.
- **Only the sites #554 names.** Recommended: the other deadline calls in these packages (graph-index's
  `lifecycle_test.go` and `lifecycle_integration_test.go`, follower's expired context at `:1068` and its
  `waitBound` helper and request bounds, the rest of graph-ingest) belong to #967 and #968. Other option: take
  graph-index's and follower's remaining sites here.
- **A hang loses the poll's last value.** Recommended: accept it; the `go test -timeout` dump shows where each
  goroutine waits, and the old 60 s message is what a loaded machine printed on a pass that was merely late. Other
  option: keep a bound and mark it `// Own deadline:`, which the guide's reasons do not cover.

## Impact

Test files only: `processor/graph-index/index_integration_test.go`, `query_integration_test.go` (one comment),
`graph/follower/follower_integration_test.go`, `processor/graph-ingest/merge_entity_integration_test.go`,
`internal/harness/contract/owndeadline_record_test.go`. No production code, exported symbol, spec, harness or CI change.
