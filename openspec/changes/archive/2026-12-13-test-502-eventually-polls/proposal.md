# Proposal: test-502-eventually-polls

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:1344abf39a0d

Track: `quick`: test files and the own-deadline record only; no Requirement added or changed. Closes #502.
Milestone `test-discipline`.

## Why

A `require.Eventually(t, cond, bound, tick)` on the real clock fails the test when load makes the condition late, the
class #499 and #937 fired as: deadlines of the test's own, never a hang caught. `TestNoOwnDeadlineInTests` now counts
them against `internal/harness/contract/owndeadline_record_test.go`. On `main` at `9449c38f` the tree holds 17 polling
calls, all `require.Eventually`, in three packages (the issue's 18 on an older branch; `guard_generation`'s moved to
`waitSettled`):

- `processor/graph-ingest`, 11, real clock: `authority_gate` 3, `dataflow` 2, `fact_lane_fence` 2, `keyed_ingest` 2,
  `poison_scoping` 1, `readiness` 1.
- `config`, 1, real clock: `manager_identity_integration_test.go:512`.
- `natsclient/storagereport`, 5: four inside `synctest` bubbles (`storage_report_test.go` 3,
  `storage_inventory_test.go` 1) and the `eventually` helper in `storage_report_consumer_test.go`, called from
  bubbles (two consumer tests, four resync calls) and from five tests on the real clock.

## What changes

- Each real-clock poll in graph-ingest and config waits with `probe.Await` under `t.Context()` on the same condition,
  so a wrong implementation hangs until `go test -timeout`. Each read uses the observation context and returns its
  read error to `probe.Await`, which retries it (nats.go's 5 s default on a call with no deadline is a retry).
  `entityStreamConsumerState`, `entityStatesConsumerCount` and `tryReadEnvelope` return read errors instead of
  failing on them. Malformed data still fails the test at once.
- The five real-clock consumer tests move into `synctest` bubbles and wait with `synctest.Wait()`, asserting the
  expected watch and snapshot state, as the file's other consumer tests already do.
- The bubble-clock polls stay, marked `// Own deadline: bubble clock, ...`: host load cannot trip a fake clock, and
  the retry backoff and tickers they wait on advance only on that clock (`time.Sleep` is refused in tests). The
  helper's poll is marked only once every caller runs inside a bubble.
- The record falls in the same change: `processor/graph-ingest` by 11, `config` by 1, `natsclient/storagereport` by 5.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Scope is the polling calls only.** Recommended: the 17 `Eventually` calls above. Context deadlines in the same
  files (`context.WithTimeout` on the test's context, including the 60 s and 90 s bounds around these polls) stay
  with #965 (natsclient), #966 (config), #967 (graph-ingest); `merge_entity_integration_test.go` stays with #985.
  No file's context deadline is touched here, so those pull requests only meet this one in the record's lines.
- **The held-handler `Close` spelling in the issue's first comment goes to #965.** Recommended: the
  `c.Close(endedContext(t))` calls with a held handler in `natsclient/client_close_final_test.go` (for example
  `:806`), and the requirement to make the client's 30 s drain fallback unreachable there, are assigned to #965 in a
  comment on #965 naming the sites, linked from this pull request before it merges (their context has already
  ended, so a scan for context bounds misses them). Other option: fix them here, in one more package.
- **Wait on the polled value, not the consumer's acknowledgement floor.** Recommended: `probe.Await` on the same
  condition, which the testing guide accepts as the ordering event. Other option: wait for graph-ingest's consumer
  to settle (`waitSettled`) and read once, which would first need a probe that a refused or terminated message moves
  the floor.
- **Only bubble-only polls are marked, not rewritten.** Other option: drive the bubble's clock by hand (a sleep).

## Impact

Test files in `processor/graph-ingest`, `config` and `natsclient/storagereport`, and the record. No production
code, docs or spec. Merges after #985, which edits the record's `processor/graph-ingest` line; `main` is merged in
then and the line recounted (144 to 133 if nothing else changes it).
