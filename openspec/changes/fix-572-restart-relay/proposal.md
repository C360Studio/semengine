# Proposal: fix-572-restart-relay

Approved-by:

Track: `quick`. Test files only: no spec Requirement is added, no capability under `openspec/specs/` changes, and no
production file changes. Closes #572.

## Why

`TestIntegration_MemoryStreamLostAtBrokerRestartStaysUnhealthy` restarts its own NATS container while graph-ingest
keeps running on a client that reconnects. Its wait for that client to see the recreated `ENTITY` stream sometimes
runs out after 20s. The client was talking to another process's broker, not the test's.

While the container is stopped, Docker has released its host port. The client keeps redialling `localhost` at that
port: the IPv6 loopback refuses, so the dial falls back to `127.0.0.1`, and any process on the machine that bound
`127.0.0.1` at that port in the gap takes the client. Docker's own bind on the start sits beside that one (0.0.0.0
and `[::]`; measured with Docker Desktop on a Mac: a `127.0.0.1` listener kept the port's IPv4 loopback connections
after the container took the port). A broker with no password accepts the client and keeps it. A broker with a
password refuses it, so the client retries. What the test then reads depends on that other broker. The 2026-11-30
failure is in the second case: the client came back to the test's broker, and the lookup sent at the switch got no
answer until the 20s ran out.

Evidence, from 6 parallel loops of the test on one Mac while other sessions ran integration suites: the client
reconnected 4 to 7 times in one test; its lookups answered `stream not found` from a broker that was not the test's;
the log showed `nats: authorization violation`; and graph-ingest logged `entity authority rejected`
(`graph.mutation.entity.reconcile`, a foreign authority) in a process that sends no such request. The same rejection
lines appear in the failing `task verify` log of 2026-11-30. Commands and logs are on the pull request.

## What changes

- The memory and file restart tests build graph-ingest's client on the package's broker relay, not on the broker's
  URL. `restartBehindRelay` (was `restartKeepingURL`) cuts the relay before `Restart` and restores it after, so the
  client never dials the released port, and reconnects through the relay only once the restarted broker holds the
  port again. The relay's doc comments now cover a fixture's broker as well as the shared one.
- No wait is added or lengthened.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Fix it in the tests** (recommended). Production reconnects to a configured broker address that no other process
  takes over, so this is a test-isolation defect, not a graph-ingest readiness one. The other option is changing
  `natsfixture.Restart`, which cannot keep a host port that Docker releases on stop.
- **Both restart tests use the relay** (recommended). `TestIntegration_FileStreamRestartStaysHealthy` shares the
  restart helper and the same exposure. The other option is changing only the memory test and leaving the file test
  exposed.
