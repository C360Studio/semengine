# Proposal: rule-core-10-entity-input

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:9d98cf60ae14

Track: `design`. Split plan PR 10. Changes `rule-processor` and `entity-state-follower`. Closes #789. Addresses #9.

## Why

The rule processor reads messages, but refuses entity rules. SemStreams kept a separate watch and readiness
heartbeat, listed each pattern twice and stopped all rule evaluation when one stored entity failed to decode.

## What changes

An entity pack follows `ENTITY_STATES` on the component manager's connection. Matching rules run on the same
per-entity lanes as messages. Deletes can fire exit actions and clear saved state. Each pack reports when its
startup replay has been dealt with. Health names a lost feed or damaged keys.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A cross-provider judge rules on the design before code, as allowed by the owner's 2026-11-29 ruling.
- Use one shared keys-only follower. Add the exported `Entry.Replay` field so rule can tell which deliveries
  preceded the follower's end-of-replay marker.
- Fix the input at boot. Enabled rules' patterns select work from the watch. Refuse the old watch-pattern list
  and entity-only settings without an entity input. semteams removes `entity_watch_buckets`.
- Change the approved split plan and #789 by omitting the registered entity payload. Removing graph events
  removed its only reader. Record that reason in the ledger.
- Read each entity when its job runs. Evaluate only the selected delivered revision. An optional delay folds
  live puts using graph-index's helper, shared by both components. Apply deletes before evaluating a recreation.
- Fail Start with a transient error if the entity store is still missing after the configured wait.
- Let rules see their own writes. The firing cap bounds a self-triggering rule unless the rule disables its cap.
- Admit recovery once per matching replayed key. Keep it outstanding until an evaluable value of the same
  incarnation, its tombstone or a terminal failure. Retry a transient read before any rule acts. Retry a
  transiently failing rule alone on the same snapshot only if it attempted no action. Allow three attempts
  total, one then two seconds apart. Stop retrying when intake stops. Other work on that lane may wait.
- Count terminal deliveries once after their work settles, including failures. Work left incomplete at stop
  is replayed on restart. Join the follower before draining the shared lanes.
- Clean up a deleted entity's rule state when a matching rule held a record or the pack has a message input.
- Replace ADR-079's process-wide kill switch with per-key isolation. Report a damaged entity in Health and
  keep other keys running. Add the exported `Follower.CompleteUnread(key, revision)` method to count completed
  work while retaining known damage. Only a higher valid decoded delivery or a higher delivered tombstone clears it.
- Replace the exported `readiness.KeyRule` constant with `readiness.RuleKey(packID)`. Each pack publishes
  its envelope at `rule.<pack_id>` in `GRAPH_STATUS`.
- Make an exception to ADR-066 for rule packs. The follower registers neither readiness gauges nor its
  status-publish-failure counter for rule. Operators use the status envelope and Health for readiness.
- Run one copy of each pack with entity rules. Deployment must ensure this because every copy runs the actions.
- Omit the duplicate filter, runtime watch changes and their generations. The lanes and saved state handle
  duplicate deliveries, and the watch is fixed at boot.
- Give entity updates and failures their own two counters.

## Impact

The change touches `processor/rule`, the follower field and completion method, the readiness key helper,
graph-index's folding helper, the rule and boot docs, and the ledger. The estimate is about 1,050 production
and 3,000 test lines. semteams changes one config key and two contract tests. semboids needs no changes.
Merge after #761 if it lands first.
