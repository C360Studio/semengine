# Inventory: natsfixture-open-tracker

What #195 asks: each package it lists opens its integration tests' NATS client through `natsfixture.Open` when it
is ported, or its port's design says why not; `natsclient`'s own fixture helper uses it too. Checked against
SemStreams `8b99efe9` and SemEngine `origin/main` at `4b4b499d` on 2026-12-10.

## How the list was made

- Pin: `git grep -c 'natsclient\.NewTestClient(' 8b99efe9 -- '*.go'`, summed per package. The counts match the
  issue body.
- Tree: `git grep -n 'natsfixture\.Open(' origin/main -- '<package>/*_test.go'` for each package; the first site
  is cited below.
- Scope: the table confirms `natsfixture.Open` adoption by the packages and the helper #195 tracks. It is not a
  claim that every test client in the repository opens through `Open`. Other tests connect directly, outside this
  tracker: `natsclient/storagereport`'s integration tests (`storage_inventory_integration_test.go:56`, `:83`,
  `:209`; `storage_report_consumer_integration_test.go:48`), and unit tests against an embedded or protocol test
  server (`natsclient/kv_bucket_exists_test.go:19`, `:43`, `:55`; `graph/follower/serve_test.go:128`).
  `natsclient`'s own tests build clients because the client is what they test.
- Outside the tracker does not mean correct: the `creator` client in
  `natsclient/storagereport/storage_inventory_integration_test.go:44-79` registers no close before its fatal setup
  assertions and closes under an unbounded context. That defect is #946, filed separately and not fixed here.

## Listed packages and where each opens its client

| Package | Pin sites | Tree: first `natsfixture.Open` site | Done by |
| --- | ---: | --- | --- |
| `natsclient` (own helper) | 1 | `natsclient/test_helpers_integration_test.go:79` | PR #444 |
| `config` | 41 | `config/fixture_client_integration_test.go:42` | change 3 (PR #322) |
| `service` | 18 | `service/fixture_client_integration_test.go:50` | service PRs 1 to 5 (#343, #359, #376) |
| `processor/graph-index` | 26 | `processor/graph-index/index_integration_test.go:54` | PR #414 |
| `storage/objectstore` | 2 | `storage/objectstore/component_integration_test.go:156` | PRs #432, #437 |
| `processor/graph-query` | 1 | `processor/graph-query/lifecycle_integration_test.go:44` | PR #504 |
| `graph/embedding` | 1 | `graph/embedding/storage_integration_test.go:57` | PR #458 |
| `pkg/graphview` | 1 | `pkg/graphview/integration_test.go:57` | PR #476 |
| `output/websocket` | 18 | `output/websocket/websocket_integration_test.go:51` | PR #592 |
| `processor/graph-embedding` | 12 | `processor/graph-embedding/hop1_integration_test.go:52` | PR #550 |
| `pkg/fusion/fusionnats` | 1 | `pkg/fusion/fusionnats/client_integration_test.go:99` | PR #577 |
| `processor/rule` | 20 | `processor/rule/delivery_integration_test.go:218` | rule-core PRs, from #759 |
| `processor/graph-clustering` | 18 | `processor/graph-clustering/component_integration_test.go:54` | PR #582 |
| `processor/graph-index-spatial` | 3 | `processor/graph-index-spatial/component_integration_test.go:49` | PR #901 |
| `processor/graph-index-temporal` | 3 | `processor/graph-index-temporal/component_integration_test.go:50` | PR #902 |
| `internal/maxdelivery` | 1 | not on `main`: the package is not ported yet | PR #940 (#36) |

The packages the issue body names as already on `Open` in PR #93 (`processor/graph-ingest`, `graph/kvcatalog`,
`component`, `pkg/lifecycle`) still are.

## `internal/maxdelivery`

The pin's one site is `internal/maxdelivery/observer_integration_test.go:60`. The package is ported by PR #940
(#36), open as a draft with no code at `ed2bd67f`. Its integration tests are that port's to write, and the rule
reaches them without this tracker: an integration test reaches its package's shared NATS server only through the
reset (`AGENTS.md` § 3, `nats-fixture` spec), and a test client built by hand would have to register its own close
and connect, which `natsfixture.Open` exists to do.

## Hand-built clients in the listed packages and the smoke test

These are documented cases, not an exhaustive repository-wide exception list.

- `service/base_integration_test.go:46`: a client built for the shared server's URL and never connected, so the
  service's health check sees a disconnected client.
- `service/message_logger_subscription_integration_test.go:315`: a client that connects only after the logger has
  started, so its first subscribes fail as they do in a NATS outage at boot. The test registers the close itself.
- `internal/smoke/stack_integration_test.go:259`: the stack the smoke test runs in a child process, which connects
  the way a deployment does; the observer side opens through `natsfixture.Open` (`:554`).

Each says why in the comment or doc comment above it.
