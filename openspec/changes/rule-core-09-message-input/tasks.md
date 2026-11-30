# Tasks: rule-core-09-message-input

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Units A, B,
C (task groups 2, 3, 4) each end at a local clean-tree `task verify` pass and are a stop for review.

## 1. Design

- [ ] 1.1 The inventory review passes, the design review passes; the owner fills `Approved-by:`, or under hold-my-beer a
  judge writes `Judged-by:`. Check: `task spec:queue` shows no hold.
  Hold: OPEN-Q proposal awaits owner approval
- [ ] 1.2 A cross-provider judge answers, before any code, "Is settling each JetStream message from its rules'
  outcomes (acknowledged when every rule finished, redelivered after a delay only when a rule failed transiently before
  any action ran in that delivery and it is not the last delivery, terminated otherwise), with the redeliveries a
  dropped connection still causes after an action declared (logged and counted, not prevented), evaluations run one key
  at a time in pool lanes on the run context under natsclient's heartbeat delivery helper, rule panics recovered by the
  processor, and `Stop` joining inputs and lanes before the run context ends, the right shape for the message path's
  acknowledgement and durability?" (`design.md` D5, D6, D8), recording `Judged-by:` on PR #816 (owner ruling, #9
  comment 7256403168), or the owner declines. Check: the comment URL.
- [ ] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved. Check: `git log -1 origin/main`.

## 2. Unit A: admission, decode, key, routing

- [ ] 2.1 Re-measure inventory § 1's ranges on the pin into `notes/2.1.md`. Premise: `inventory.md` § 1 (estimates).
  Check: the note lists each file's carried, moved and dropped ranges.
- [ ] 2.2 Tests first, each seen to fail first: `TestConstructionAdmitsMessageInputs` (a `nats` and a `jetstream` input
  admitted; `kv-watch` refused naming port and kind; an enabled message rule with no message input refused; an enabled
  entity rule refused; no payload registry refused), `TestDeclarePortsMatchesConstruction` (updated), `TestMessageKey`
  (`entity_id` keyed; a typed payload unkeyed, with one Warn per rule; an `entity_id` that fails the entity-ID
  validator fails each rule before any action),
  `TestUnkeyedStoresNothing`, `TestEveryRuleSeesEveryInput`. Premises: `config.go:110-118`, `processor.go:125-132`,
  `register.go:96-104`, `evaluation.go:180-201`, `pkg/types/entity_id.go:149`, `fire.go:216-224`, pin
  `message_handler.go:433-446`. Check: each failed against a stub
  (`notes/2.2.md`), then passes.
- [ ] 2.3 Admission, payload registry, decode and validate, the key, unkeyed evaluation without a record, routing
  (D2-D4). Premises: `component/dependencies.go:49`, `processor/graph-ingest/ingest.go:45-52`,
  `state_tracker.go:127`. Check: 2.2 passes; `task verify`.

## 3. Unit B: lanes, settlement, consumer, drain

- [ ] 3.1 Tests first, each seen to fail first, on `natsfixture`: `TestSettlementByOutcome` (one subtest per D6
  reason, `transient`, `exhausted`, `decode`, `conflict`, `invalid`, `save`, `panic`, `partial`, and the two Ack
  rows, each observing the delivery on the server, the Error line and the counter), `TestInterruptedDeliveryDeclared`,
  `TestSettleFailureDeclared` (D6), `TestTwoPacksOneSubject`, `TestStopFinishesHeldMessage` (JetStream and core, D8),
  the lifecycle suite with a message input. Premises: `evaluation.go:180-201`, `fire.go:88`,
  `delivery_settlement.go:278-432`, `natsclient/owned_delivery.go:232`,
  `storage/objectstore/stop_join_integration_test.go:60-69`. Check: each failed against a stub (`notes/3.1.md`), then
  passes under `-race`.
- [ ] 3.2 The keyed pool on the run context, the heartbeat delivery work, per-rule panic recovery, the settlement
  table, core subscriptions, `Stop`'s drain and join (D5, D6, D8). Premises: `internal/dispatch/keyed_pool.go:123`,
  `processor/graph-ingest/keyed_ingest.go:174-245`, `consume.go:52-62`, `storage/objectstore/component.go:505-537`,
  `component/lifecycle_type.go:63`. Check: 3.1 passes; `task verify`.
- [ ] 3.3 The consumer in `processor/rule/input.go` through `GetConsumerConfig` and `ConsumeStreamWithConfigContexts`,
  named `rule-<pack ID>-<port name>`; the file added to `policyEntryPointAllowlist`; the `harness-boundaries` delta
  (D7). Premises: `internal/harness/contract/consumerpolicy_test.go:40-43`, `openspec/specs/harness-boundaries/spec.md:1039-1065`,
  pin `processor.go:1093-1186`. Check: the consumer guard passes and fails on a planted caller outside the list;
  `task verify`.

## 4. Unit C: metrics, notification, docs

- [ ] 4.1 Metrics (D9): `TestMessageMetrics`, `TestUnreadableCounted` first; then the four collectors, the
  `rule_event` event type, `CountInput`/`CountError`; `matchMessage` removed and its report moved to the message path.
  Premises: `metrics.go:29-54`, `message_match.go:24-54`, `component/lifecycle_type.go:149-160`. Check: tests pass;
  `task verify`.
- [ ] 4.2 The rule-event notification (D10): `TestRuleEventNotification` first (pin `rule_event_notification_test.go`,
  rewritten). Premises: pin `publisher.go:175-231`, `publisher.go:52-66`. Check: test passes; `task verify`.
- [ ] 4.3 Carried tests rewritten to the harness rules: pin `payload_projection_test.go:302-428`,
  `payload_projection_integration_test.go` (no sleeps, no own deadlines). Premise: inventory § 2. Check: `task verify`.
- [ ] 4.4 Docs: `processor/rule/README.md:10-16`, `docs/configuration.md` (`:7`, `:45`, `:71-74`, `:131-134`, `:179`;
  inputs, key, routing, consumer name, core NATS at most once), `docs/operations.md` (`:6`, `:13`, `:26`, `:68`,
  `:99-100`; settlement, metrics, parked deliveries), `docs/actions.md:9` and the notification beside `:125-135`,
  `doc.go:122-125`; the ledger row (`docs/admission-ledger.yaml:5314`). Check: `task docs:check`,
  `task ledger:diff -- processor/rule`.
- [ ] 4.5 Forwards, as comments: #789 (PR 4's four semteams action test files and PR 5's `update_kv` end-to-end test
  need entity input; the message key's unkeyed rule; the drain shape), #791 (semboids' runtime controls). Check:
  comment URLs in the PR body.

- [ ] 4.6 #814 (`design.md` D11): a publish subject matched
  token-wise against each `jetstream` output port's subjects goes to the stream, acknowledged. Test first: the issue's
  `TestPublisherRoutesByPort` case (a port declaring `agent.task.*`, its stream absent: a publish to
  `agent.task.coordinator` fails classified transient). Premises: `publisher.go:36-66`,
  `internal/flowgraph/flowgraph.go:412`, `docs/configuration.md:77-80` (rewritten to the new routing). Check: the test
  failed first, then passes; `task verify`; `Closes #814` in the PR body.

## 5. Land

- [ ] 5.1 Before archiving: #811's fix (#817) has merged and `origin/main` is merged into this branch (`design.md`
  D11). Then sync `openspec/specs/rule-processor/`, `rule-matching/`, `harness-boundaries/` and archive the change as
  the PR's last content commit. Check: `gh issue view 811 --json state` shows CLOSED; `task spec:check`.
