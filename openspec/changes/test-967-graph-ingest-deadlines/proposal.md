# Proposal: test-967-graph-ingest-deadlines

Approved-by:

Track: `quick`: test files, one test-only read in `internal/harness/prochost` and the own-deadline record; no spec
Requirement or capability changes. Closes #967.

## Why

On `main` at `8026ad94` the own-deadline check counts 144 calls in `processor/graph-ingest`'s tests: 133 context
deadlines and 11 `require.Eventually` polls, which #986 owns. A test budget on work that must finish trips on a loaded
machine first (`docs/testing.md`). Each of the 133 was read; the sorting is #965's and #966's:

- **96 take `time.Hour`** from `t.Context()`, which the check does not count: each reaches a JetStream API call,
  which shortens a context with no deadline to 5 s (nats.go v1.56.0 `jetstream/jetstream.go:461`, `:1277-1282`,
  probed on #985): `Start`'s bucket and consumer setup (`kvcatalog.EnsureCatalogBucket`, `setupSubscriptions`),
  direct `EnsureCatalogBucket`, `js.KeyValue`, `CreateStream` and `CreateOrUpdateConsumer` calls, and natsfixture's
  `Restart` (`stop_join_integration_test.go:30`), which needs a bounded context. Tasks list every site.
- **32 take the test's context** (`t.Context()`, or the test's hour context where it already has one): a component
  `Stop`, which has no timer of its own (`component.go:553-593`: `WaitConsumerHandlers`, pool `Shutdown`,
  `Subscription.Drain`, the status loop's join); `probe.Await` polls on in-process state or on reads whose failure
  the poll retries; channel joins; a prochost `Wait` after `Kill`. Four helpers lose a duration parameter that only
  fed the removed deadline (`awaitSettlement`, with `startSettlementHelper`; `pauseOnRecord.awaitEntered`;
  `awaitEnvelopeAfterTick`), and `statusBound` goes. `long_apply_integration_test.go:88` takes the hour context, not
  `t.Context()`: `FetchContext` on a context with no deadline uses a 30 s pull expiry (`jetstream_options.go:580-599`).
- **4 stay, marked `// Own deadline:`**: each is the behaviour under test: a `Stop` already past its deadline
  (`component_integration_test.go:115`), a `Start` that must end on its 1 s context (`lifecycle_integration_test.go:177`,
  `:576`), a `Stop` that must end on its context while a callback is held (`stop_join_integration_test.go:82`).
- **`test_owner_child_test.go:63`** bounds a child test process at 5 s with `exec.CommandContext`; a package timeout
  skips that kill, and the child, run without `-test.timeout`, outlives the parent. It runs through `prochost.Start`
  and `TestHelperProcess` instead (decision 2), the parent waiting with `p.Wait(t.Context())`; the child's own 5 s
  (`:104`) takes `t.Context()`.

## What changes

The sites above. Helpers that named their last observation at their own deadline lose that message; a hang ends at
`go test -timeout`, which prints every stack. `ownDeadlineRecord["processor/graph-ingest"]` falls by 133, to 11, the
polls #986 owns; after #986 merges, `main` is merged and the entry goes. #986 edits `require.Eventually` lines and
`tryReadEnvelope`'s signature in six of these files and no context deadline; this change edits no `require.Eventually`
line and merges `main` after #986 to resolve adjacent lines (`readiness_integration_test.go:80-84`, `:447-452`).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Limits applied whatever the context stay.** Recommended: `Connect` defaults to 5 s; the graph-ingest fixture sets
  15 s through `WithTimeout` (`fixture_integration_test.go:39-55`, `natsclient/options.go:86-91`). Both stay, with the
  subscribe round trip (`natsclient/client.go:1147`), the KV operation and CAS limits (`natsclient/kv.go:40`,
  `:69-81`), `kvwatch.DrainBudget`, and the test owner's fresh 5 s terminal `Stop` (`graphIngestTestOwner.stop`), which
  checks for a finite `Stop` context and keeps `Start` live through teardown. An hour prevents only the raw
  JetStream fallback. Other option: an hour on each.
- **The owner-child proof runs as a `prochost` helper.** Recommended: `TestHelperProcess`
  (`settlement_integration_test.go:79`) gains one helper per mode; the proof and its fixture move to the
  integration-tagged `test_owner_integration_test.go`, since `TestHelperProcess` is integration-only; the argument
  check and its test go, since prochost's marker selects the helper. The proof must see the child's failure text,
  witnesses, and any next phase, panic or race, so prochost gains `(*Process).Output`: after `Wait`, it reads the
  stdout and stderr files prochost already writes and returns any read error; the proof checks exit 1 first. A
  fixture that returns having failed is ended with `t.FailNow`, so the test framework reports it before `Helper`'s
  exit 0 could; one that passes still exits 0. Other option: the helper writes its witness lines to a file named in
  the environment, and the proof drops the test-failure messages it checks today.
- **Duration-argument bounds are out of scope.** Recommended: a follow-up issue in `backlog` lists the broker request
  bounds passed as arguments: the 39 uses of `wireRequestTimeout` in 14 files left after this change and #986
  (including the three projection `Timeout` fields), `coherenceRequestTimeout` (three requests), a literal 10 s
  `Request`, and the 5 s given to `graphmutation.NewClient` (twice) and `graph.NewExactEntityReader`. Other option:
  take them here.

## Impact

Test files in `processor/graph-ingest`, `internal/harness/prochost/prochost.go` (one test-only method),
`owndeadline_record_test.go`. No production code change.
