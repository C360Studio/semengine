# Proposal: fix-572-restart-relay

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:60006e5d1c16

Track: `quick`. Test files only: no spec Requirement is added, no capability under `openspec/specs/` changes, and no
production file changes. Closes #572.

## Why

The memory-stream restart test keeps graph-ingest running while its NATS container restarts. During the stop, Docker
releases the mapped host port. On the tested Mac, a second listener could bind the IPv4 loopback address at that port
and still receive IPv4 connections after Docker restarted the container.

A no-password NATS broker deliberately bound during the stop captured the reconnecting client. The original test timed
out looking for the recreated ENTITY stream. With the relay, the test passed ten times with the same injected broker,
which had zero clients at the end of each run.

Under concurrent integration load, instrumented runs showed repeated reconnects, missing-stream responses, an
authorization error and foreign-authority traffic. The November 30 verification log also shows foreign-authority
traffic. These observations are consistent with the reproduced port collision. The broker handling the timed-out request
in that verification run was not identified.

## What changes

- The memory and file restart tests build graph-ingest's client on the package's broker relay, not on the broker's
  URL. `restartBehindRelay` (was `restartKeepingURL`) cuts the relay before `Restart` and restores it after, so the
  client never dials the released port, and reconnects through the relay only once the restarted broker holds the
  port again. The relay's doc comments now cover a fixture's broker as well as the shared one.
- No wait is added or lengthened.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Fix broker isolation in the tests** (recommended). The fixture releases a host port while graph-ingest is still
  reconnecting. Use the existing package relay to control reconnection across that gap. The reproduction gives us a
  reason to change the tests and supplies no evidence that graph-ingest needs a different production readiness rule.
- **Both restart tests use the relay** (recommended). `TestIntegration_FileStreamRestartStaysHealthy` shares the
  restart helper and the same exposure. The other option is changing only the memory test and leaving the file test
  exposed.
