# Proposal: tests-797-timer-waits

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:1236e9f11e27

Track: `quick`. Test files only: no spec Requirement is added, no capability under `openspec/specs/` changes, and no
production file changes. Closes #797.

## Why

The table in #797 names fifteen integration tests that spend about 480s of the integration run waiting on timers
while nothing happens. Finding which timer each waits on gives three groups.

- **`TestGlobalSearchPassesWordIndexRefusals` (120s) is a test helper's wait, not a product delay.** Its eight
  searches each answer in about a millisecond. The 120s is two of graph-query's request spies. A spy sends a marker
  request and reads what its subscription saw up to the marker. When nothing else answers the subject (here alias
  and entity), only the spy hears the marker, so the request waits out the test's one-minute timeout. The same
  three helpers serve many other graph-query tests.
- **The settlement process-kill test (30s) waits on graph-ingest's default 30s `ack_wait`** before the input is
  delivered again. The `entity_stream` port's `ack_wait` sets it, and `config_ack_wait_integration_test.go` already
  sets it the same way.
- **The other thirteen (about 330s) wait on constants no configuration reaches**, some on two of them. About 175s
  is nats.go noticing a deleted KV bucket: the KV watch is an ordered consumer whose 5s heartbeat and two-beat check
  are fixed in nats.go, so a loss shows 10 to 20s after the delete. The rest is `readiness.DefaultHeartbeat` (5s),
  graph-query's `communityRecheck` and websocket's `viewRecheck` (5s each), graph-embedding's `repairInterval` (30s)
  and objectstore's `transientNakDelay` (30s). Shortening any of them means new product configuration. #797's
  comment records each one, test by test.

## What changes

- graph-query's three request spies (`spyOnDownstream`, `spyOnEntityVerb`, `spyOnWalk`) publish their marker
  instead of requesting it. A publish is ordered on the connection exactly as the request was, and nothing read the
  reply.
- The settlement helpers declare the `entity_stream` port's `ack_wait` as 2s through the real configuration. A held
  application still sends in-progress signals at a quarter of that, so the first helper is not delivered the input
  again while it is held.
- No test is removed, no assertion changes, and no production file changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The thirteen tests' constant-bound waits stay as they are** (recommended), recorded on #797. The other option
  is new configuration keys for the product constants (`repairInterval`, `transientNakDelay`, the two rechecks, the
  heartbeat). Each would be new product surface, set by tests alone today, and the nats.go watch heartbeat would
  still hold about 175s.

## Impact

Locally, graph-query's integration package goes from about 404s to 274s, and the settlement test from 30s to 2s.
The CI before and after times go on PR #801.
