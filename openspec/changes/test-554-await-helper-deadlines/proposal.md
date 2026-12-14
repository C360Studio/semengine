# Proposal: test-554-await-helper-deadlines

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:b0192457fcd4

Track: `quick`: test files and the own-deadline record only; no spec Requirement or capability changes. Closes #554.

## Why

Three test waits set a deadline of their own on work that must finish, which `docs/testing.md` forbids
(`go test -timeout` is the one deadline):

- `processor/graph-index/index_integration_test.go:204-214`: `await` polls under
  `context.WithTimeout(t.Context(), waitBound)` (60 s). All 21 `await` calls in the package go through it.
- `graph/follower/follower_integration_test.go:313` and `:800`: two `probe.Await` polls under the same 60 s.
- `merge_entity_integration_test.go` (graph-ingest): six tests under a 60 s `context.WithTimeout` on `t.Context()`
  (added to #554 on the owner's decision of 2026-12-08).

Before a deadline goes, the guide asks whether the awaited call has a shorter fallback of its own. Two apply. nats.go
v1.56.0 gives a JetStream call on a context with no deadline 5 s (`jetstream/jetstream.go:461`, `:1277-1282`):
in a probe, an unanswered `js.Stream` failed after 5 s with no deadline and waited until cancelled (8 s) under an hour.
natsclient's `KVStore`, which graph-ingest's stores use (`component.go:635`, `:664`), gives each KV operation and a
whole CAS retry 5 s whatever the caller's deadline (`natsclient/kv.go:40`, `:69-72`, `:81`, `:231`, `:254`, `:353`):
in a probe with a stalling bucket under an hour, `KVStore.Get` and `Create` failed after 5.002 s. Probes are on the PR.

- The polls are safe on `t.Context()` alone. `probe.Await` polls again after a failed observation
  (`internal/harness/probe/await.go:28-46`), so a timeout on one observation is one more poll, and the poll can fail
  only when its context ends: a condition never met hangs until `go test -timeout`.
- The merge-entity tests make direct calls. Their KV reads and writes go through `KVStore`, whose 5 s was already
  shorter than the test's 60 s and stays: it is the component's own limit, and a slower broker fails these tests as it
  fails ingest. The calls `Start` makes on the test's context, such as acquiring its buckets, go straight to
  JetStream (`natsclient/client.go:1573`, `:1581`): on `t.Context()` alone each would get nats.go's 5 s, under today's
  60 s. An hour keeps that fallback away and cannot end before `go test -timeout`; the check does not count `time.Hour`.

## What changes

- `await` and the two follower polls wait under `t.Context()`. `waitBound` stays in both packages for what still takes
  a bound (graph-index: a cleanup's `Stop`; follower: natsfixture's stack waits, request timeouts, cleanups), with its
  doc comment saying so.
- The six merge-entity budgets become `time.Hour`; the file's header says what the hour covers and what it does not.
- `ownDeadlineRecord`: `graph/follower` 3 to 1, `processor/graph-index` 6 to 5, `processor/graph-ingest` 150 to 144.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Merge-entity tests take an hour, not `t.Context()` alone.** Recommended: it keeps nats.go's 5 s from `Start`'s
  bucket calls, as `docs/testing.md` asks. Other option: `t.Context()` alone, which gives each of those calls 5 s.
- **natsclient's 5 s per KV operation stays.** Recommended: these tests already ran under it, and it is production
  behaviour. Other option: a graph-ingest setting so tests can raise it, a production change outside #554.
- **Only the sites #554 names.** Recommended: the other deadline calls in these packages (graph-index's lifecycle
  tests, follower's expired context at `:1068` and its `waitBound` helper and request bounds, the rest of graph-ingest)
  belong to #967 and #968. Other option: take graph-index's and follower's remaining sites here.
- **A hang loses the poll's last value.** Recommended: accept it; the `go test -timeout` dump shows where each
  goroutine waits. Other option: keep a bound marked `// Own deadline:`, which the guide's reasons do not cover.

## Impact

Test files only (the four above, a comment in graph-index's `query_integration_test.go`, and
`owndeadline_record_test.go`). No production code, exported symbol, spec, harness or CI change.
