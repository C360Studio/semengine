# Proposal: fix-973-cluster-hang

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:e3a84f690621

Track: `quick`. One test file changes; no spec Requirement is added and no capability under `openspec/specs/` changes.
Closes #973. Milestone `test-discipline`.

## Why

`TestThreeNodeClusterReplicasOneRetainsAndHandlesOccurrenceOnce` (`internal/maxdelivery`) waits in
`runThreeNodeCluster` (`runtime_integration_test.go:323-356`) until the three embedded servers converge. One
condition is that the metadata leader counts three peers with `JetStreamClusterPeers`. When the seed node wins the
leader election, that count stays at two for good, and the wait runs into the 10-minute `go test` timeout.

The cause, measured and read in the pinned `nats-server` (v2.15.3). `JetStreamClusterPeers` lists only the members
the leader has recorded as JetStream servers (`jetstream_cluster.go:961-988`). A server records itself only when it is
built with JetStream on (`server.go:836-850`); later updates touch that record only if it exists (`events.go:1030-1041`).
The seed starts without JetStream and turns it on by a reload, so it never records itself, and as leader it leaves
itself out. With a debug line printing each node's state (`notes/probe.md`), 2 of 15 targeted runs hung, both with
the seed as leader counting two peers while every node was routed and current. How often the seed wins depends on
timing; the issue's three full `task verify` runs all hung there.

## What changes

- In `runThreeNodeCluster`, count the two names other than the reporting server's own name in the leader's
  `JetStreamClusterPeers()`. Require exactly two remote peers, one leader, two distinct routes per node and current
  metadata on every node. Explain why the leader can omit itself. Keep the existing startup sequence, delivery
  assertions and verification plan.

The peer list stays because it holds only members the leader has received stats from, and stream placement skips a
server it has none from (`selectable()`, `server.go:407-412`, used in `jetstream_cluster.go:11216-11238`); the test
creates its streams before it waits for every node to see them. A raw length of two would also pass a leader listing
itself and one other server, so the count is of names other than the leader's own.

Tried before this revision (`notes/probe.md`): with the change, 60 runs with a debug line all passed, the seed leading
in 4 of them (each would have hung before); then 40 targeted runs and 5 shuffled whole-package runs under `-race` all
passed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Count the leader's remote JetStream peers.** Recommended: it keeps the check that the leader has heard from both
  other servers before streams are placed, and needs no special case for the seed and no new monitoring call. Other
  options: read the metadata group size from `Jsz` (drops the received-stats check placement needs); start the seed
  with JetStream on (the server starts clustered JetStream only with a route, and a route to a node not yet listening
  needs a picked port, which the tests' no-fixed-port rule forbids).
- **No upstream issue.** The server not listing itself after a reload turns JetStream on is `nats-server` behaviour;
  no production code here turns JetStream on by reload, and the test fix does not depend on it changing. Other option:
  the owner files it upstream.

## Impact

`internal/maxdelivery/runtime_integration_test.go` only. No production code, exported symbol, spec, harness or CI
change.
