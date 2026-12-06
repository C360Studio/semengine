# Tasks: rule-core-09-message-input

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Units A, B,
C (task groups 2, 3, 4) each end at a local clean-tree `task verify` pass and are a stop for review.

## 1. Design

- [x] 1.1 The inventory review passes, the design review passes; the owner fills `Approved-by:`, or under hold-my-beer a
  judge writes `Judged-by:`. Check: `task spec:queue` shows no hold.
- [x] 1.2 A cross-provider judge answers, before any code, round 3 of 3: "Is this the right shape for the message path's
  acknowledgement and durability, keeping every round-one decision: the explicit ack policy (`none` and `all` refused,
  omitted meaning explicit); each JetStream input enforcing a finite local limit on live delivery helpers that counts
  every delivery attempt, redeliveries of one sequence included (the processor setting `max_live_deliveries`, a given
  value below 1 refused, defaulting to twice the input's effective `max_ack_pending`, nats-server's 1000 when omitted or
  zero; `max_ack_pending` `-1` refused), capacity reserved before a helper starts and released only after it has
  finished, a delivery at capacity left unsettled with no helper or action and declared through the owner-stop path; the
  callback starting each admitted helper on its own goroutine on the run context and returning, the heartbeat running
  from acceptance until the lane's result; the delayed-retry condition with a terminal outcome winning whatever the rule
  order; on the owner-stop signal or at capacity, the delivery left unsettled, counted `interrupted`, the processor's
  input stopped on every input with nothing retried or ended because of the stop, and Health degraded until an operator
  restarts it; a failed settlement call counted `settle` once, proven by a recording test message given to a started
  processor's consumer callback with exactly one terminal call; the input stop proven on a live connection by a
  recording message whose metadata fails, and through the helper limit; a failed stream publish counting as an attempted
  action, never falling back to core NATS or requesting the input's redelivery, the input's outcome left to D6 (Ack when
  otherwise complete, Terminate `conflict` on a later revision conflict); no promise that a local settlement success
  reached the server; rule panics recovered; and `Stop` joining inputs, helpers and lanes before the run context ends?"
  (`design.md` D5, D6, D8, D11), recording `Judged-by:` on PR #816 (owner ruling, #9 comment 7256403168), or the owner
  declines. Check: the comment URL.
  Done: Yes at 3f62ee62 (round 3 of 3), codex (gpt-6.2-astra, high), PR #816 comment 7282873628.
- [x] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved. Check: `git log -1 origin/main`.
  Done: `origin/main` at 7a36f132 (#817 merged) merged in at aa6d69a3.

## 2. Unit A: admission, decode, key, routing

- [x] 2.1 Re-measure inventory § 1's ranges on the pin into `notes/2.1.md`. Premise: `inventory.md` § 1 (estimates).
  Check: the note lists each file's carried, moved and dropped ranges.
  Done: `notes/2.1.md`; the ranges hold within a line or two, corrections listed there.
- [x] 2.2 Tests first, each seen to fail first: `TestConstructionAdmitsMessageInputs` (a `nats` and a `jetstream` input
  admitted; `kv-watch` refused naming port and kind; an enabled message rule with no message input refused; an enabled
  entity rule refused; no payload registry refused), `TestDeclarePortsMatchesConstruction` (updated), `TestMessageKey`
  (`entity_id` keyed; a typed payload unkeyed, with one Warn per rule; an `entity_id` that fails the entity-ID validator
  fails each rule before any action), `TestUnkeyedStoresNothing`, `TestEveryRuleSeesEveryInput`,
  `TestJetStreamInputAckPolicy` (`none` and `all` each refused by the port declarer and by construction, naming port and
  policy; `max_ack_pending` `-1` refused by both, naming the port; a given `max_live_deliveries` below 1 refused by
  both, naming the key; an omitted policy creates the consumer with `explicit`). Premises:
  `component/port_codec.go:370`, `component/port_jetstream.go:102`, `:128`, `:144-145`, `config.go:110-118`,
  `processor.go:125-132`, `register.go:96-104`, `evaluation.go:180-201`, `pkg/types/entity_id.go:149`,
  `fire.go:216-224`, pin `message_handler.go:433-446`. Check: each failed against a stub (`notes/2.2.md`), then passes.
  Done: `notes/2.2.md` (two stub stages, mutation checks m1-m10 and i1-i6, all detections; parts owned by 3.1, 3.2,
  3.3 and 4.1 listed there).
- [x] 2.3 Admission, payload registry, decode and validate, the key, unkeyed evaluation without a record, routing
  (D2-D4). Premises: `component/dependencies.go:49`, `processor/graph-ingest/ingest.go:45-52`,
  `state_tracker.go:127`. Check: 2.2 passes; `task verify`.
  Done: `processor/rule/message_path.go`, `config.go`, `processor.go`; choices in `notes/2.3.md`; `task verify` failed
  at 9f5852a7 and passed on the clean tree at ee5f4b64 (`notes/2.3.md`, "Verify runs").

## 3. Unit B: lanes, settlement, consumer, drain

- [x] 3.1 Tests first, each seen to fail first, on `natsfixture`: `TestSettlementByOutcome` (one subtest per D6 reason,
  `transient`, `exhausted`, `decode`, `conflict`, `invalid`, `save`, `panic`, `partial`, and the two Ack rows, each
  observing the delivery on the server, the Error line and the counter; `precedence`: a transient and an invalid failure
  before any action, in both rule orders, terminate as `invalid`); `TestBusyLaneKeepsWaitingDelivery` (two cases: one
  consumer delivering two messages for one key, and two consumers delivering one each; the first message's action held;
  a witness consumer the test owns on the same stream, with twice the rule port's ack wait and never acknowledging,
  fetches the second message only after the processor counted it in `semengine_rule_messages_total`; the witness's
  redelivery is the ordering event, after which the rule consumer shows no message redelivered and the second still
  pending; then the first is released on a healthy connection and each message's outcome and action count is one
  evaluation's; shown able to fail by starting the heartbeat in the lane and seeing it go red); `TestOwnerStopStopsLane`
  and `TestSettleFailureDeclared` (below); `TestHelperAdmissionLimit` (below); `TestTwoPacksOneSubject`;
  `TestStopFinishesHeldMessage` (JetStream and core, D8: the record read back as saved, and for JetStream the server's
  consumer info shows no acknowledgement pending and the ack floor at the message's sequence); the lifecycle suite with
  a message input. Premises: `evaluation.go:180-201`, `fire.go:88`, `natsclient/delivery_settlement.go:249`, `:310-372`,
  `:432`, `natsclient/owned_delivery.go:43-50`, `:232`, `natsclient/stream.go:576-589`,
  `processor/graph-ingest/keyed_ingest.go:340-360`, `component/lifecycle_type.go:102`,
  `storage/objectstore/stop_join_integration_test.go:60-69`. Check: each failed against a stub (`notes/3.1.md`), then
  passes under `-race`. Each JetStream input enforces a finite local limit on live delivery helpers, counting each
  delivery attempt, including redeliveries of the same stream sequence. Admission reserves capacity before launching a
  helper and releases it only after that helper has finished. An accepted delivery starts its heartbeat before decode or
  a lane wait. If a delivery arrives at capacity, the processor leaves it unsettled, starts no action or helper for it,
  and declares the interruption through D6's stop and Health path. A declared max_ack_pending of -1 is refused. An
  omitted or zero value still requires a finite local limit. Test admission at a limit of one with the first attempt
  held and a second attempt of the same sequence presented. Verify that only one helper was admitted, the second attempt
  started no action, and shutdown joins the held helper. TestSettleFailureDeclared waits for the delivery helpers to
  join and verifies one reported settlement failure and zero interruptions. Exercise the processor's delivery path with
  a test message implementing jetstream.Msg that records Ack, Nak, NakWithDelay and Term calls and returns an error on
  the first terminal call. After the helper has joined, assert exactly one terminal call in total. An extra call whose
  error is ignored must fail this assertion. TestOwnerStopStopsLane keeps the held action and the second waiting
  message. For the intake-stop assertion, trigger the owner-stop result while a real input connection is still usable,
  or restore connectivity and demonstrate it before publishing the third message. Verify degraded Health naming the
  input, no action for the waiting message, and the third message still pending. Show the intake assertion fails when
  the stop-taking-input step is removed while the interrupted metric and degraded Health remain. The local limit is the
  processor setting `max_live_deliveries`, applied to each JetStream input; a given value below 1 is refused at port
  declaration and construction, naming the key. Omitted, it is twice the input's effective max ack pending: the port's
  `max_ack_pending` when positive, else nats-server's default of 1000 (`JsDefaultMaxAckPending`,
  `server/consumer.go:609` at v2.15.3; read, not probed, ADR-112). Twice, not equal: a helper releases its slot only
  after it finishes, and its `Ack` (`delivery_settlement.go:425`) does not wait for the server, so the server can free a
  pending slot and send the next message before the acknowledged helper has released its own; a limit equal to max ack
  pending would turn ordinary backpressure into a full stop. `TestHelperAdmissionLimit` sets `max_live_deliveries` to 1
  through configuration and presents the second attempt through the consumer callback of a started processor, an
  in-package call with no production hook. In both tests the delivery path is the consumer callback of a started
  processor, called by an in-package test; no production hook is added. `TestSettleFailureDeclared` hands that callback
  its recording message. `TestOwnerStopStopsLane` holds the product action of a real delivery on the live input, with a
  second real delivery for the same key waiting on its lane; it then hands the same consumer callback a trigger, a
  recording message whose `Metadata()` returns an error, so the helper returns a real owner-stop result before running
  any work (`natsclient/delivery_settlement.go:321-323`) while the connection still works; the trigger never reaches a
  lane. The test waits for the `interrupted` count as its ordering event. Before publishing the third message it waits
  for the server to show no pull request outstanding on the processor's consumer, so the check does not rest on timing;
  with the input stop removed from the owner-stop branch, that wait never completes, or the third message is delivered.
  A second case reaches the same stop through the helper limit: with `max_live_deliveries` 2 and the port's
  `max_ack_pending` above it, a real message for another key arrives at capacity. How long a stopped consume's pull
  request stays listed on the server is not promised; task 3.1 records a probe at the pinned version. Premise for the
  default: nats-server v2.15.3 `server/consumer.go:609`.
  Done: tests in `processor/rule/delivery_integration_test.go`, `settle_test.go` and
  `TestRuleProcessorLifecycleSuiteWithInputs`, passing under `-race`; written after the implementation, each shown to
  fail against a stub (a wrong change, `notes/3.1.md`); the probe of a stopped consume's pull request there.
- [x] 3.2 The keyed pool on the run context; the input callback starting each delivery's helper on its own goroutine and
  returning, the heartbeat held across the lane wait; on the owner-stop signal, every input stopped and work not yet
  started left unsettled; per-rule panic recovery, the settlement table and its precedence, core subscriptions, `Stop`'s
  drain and join of helpers (D5, D6, D8). Premises: `internal/dispatch/keyed_pool.go:123`,
  `processor/graph-ingest/keyed_ingest.go:174-245`, `consume.go:52-62`, `storage/objectstore/component.go:505-537`,
  `component/lifecycle_type.go:63`. Check: 3.1 passes; `task verify`.
  Done: `processor/rule/delivery.go`, `settle.go`, `input.go`, `processor.go` (the shortcut removed) at fe16de14;
  choices in `notes/3.2.md`; `task verify` passed on the clean tree at fe16de14.
- [x] 3.3 The consumer in `processor/rule/input.go` through `GetConsumerConfig` and `ConsumeStreamWithConfigContexts`,
  named `rule-<pack ID>-<port name>`; the file added to `policyEntryPointAllowlist`; the `harness-boundaries` delta
  (D7). Premises: `internal/harness/contract/consumerpolicy_test.go:40-43`,
  `openspec/specs/harness-boundaries/spec.md:1039-1065`, pin `processor.go:1093-1186`. Check: the consumer guard passes
  and fails on a planted caller outside the list; `task verify`.
  Done: `processor/rule/input.go` on the allowlist at fe16de14; the guard failed with the entry removed and on a
  planted caller (`notes/3.3.md`); `task verify` passed on the clean tree at fe16de14.

## 4. Unit C: metrics, notification, docs

- [x] 4.1 Metrics (D9): `TestMessageMetrics`, `TestUnreadableCounted` first; then the four collectors, the
  `rule_event` event type, `CountInput`/`CountError`; `matchMessage` removed and its report moved to the message path.
  Premises: `metrics.go:29-54`, `message_match.go:24-54`, `component/lifecycle_type.go:149-160`. Check: tests pass;
  `task verify`.
  Done: `metrics.go`, `message_path.go`, `input.go` at b4d2cc2e; both tests failed against a stub, then pass under
  `-race`; four mutation checks, all detections (`notes/4.1.md`); `task verify` on the clean tree at the commit that
  ticks this task.
- [x] 4.2 The rule-event notification (D10): `TestRuleEventNotification` first (pin `rule_event_notification_test.go`,
  rewritten). Premises: pin `publisher.go:175-231`, `publisher.go:52-66`. Check: test passes; `task verify`.
  Done: `publisher.go` (`ruleEvents`), `message_path.go` (`announceFirings`) at b4d2cc2e; the test failed against a
  stub, then passes; three mutation checks, all detections; an open choice on a `rule_events` port of other than
  one subject (`notes/4.2.md`).
- [x] 4.3 Carried tests rewritten to the harness rules: pin `payload_projection_test.go:302-428`,
  `payload_projection_integration_test.go` (no sleeps, no own deadlines). Premise: inventory § 2. Check: `task verify`.
  Done: one test, `TestTypedPayloadFieldsReachActions` (`payload_projection_integration_test.go`) at b4d2cc2e,
  ordered by acknowledgements; two mutation checks, both detections (`notes/4.3.md`).
- [x] 4.4 Docs: `processor/rule/README.md:10-16`, `docs/configuration.md` (`:7`, `:45`, `:71-74`, `:131-134`, `:179`;
  inputs, key, routing, consumer name, `max_live_deliveries` and its default, core NATS at most once),
  `docs/operations.md` (`:6`, `:13`, `:26`, `:68`, `:99-100`; settlement, metrics, parked deliveries),
  `docs/actions.md:9` and the notification beside `:125-135`, `doc.go:122-125`; the ledger row
  (`docs/admission-ledger.yaml:5314`). Check: `task docs:check`, `task ledger:diff -- processor/rule`.
  Done: the guides, README, `doc.go`, `docs/repository-map.md`'s row and the ledger rows; `task docs:check` 0
  issues, `task ledger:diff -- processor/rule` exit 0 (`notes/4.4.md`).
- [x] 4.5 Forwards, as comments: #789 (PR 4's four semteams action test files and PR 5's `update_kv` end-to-end test
  need entity input; the message key's unkeyed rule; the drain shape), #791 (semboids' runtime controls). Check:
  comment URLs in the PR body.
  Posted and read back: #789 comment 7289269760, #791 comment 7289272108 (`notes/4.5.md`). Left unticked until the
  PR body carries the URLs.
  Done: #789 issuecomment-7289269760, #791 issuecomment-7289272108, both in the PR #816 body.

- [x] 4.6 #814 (`design.md` D11): a publish subject matched token-wise against each `jetstream` output port's subjects
  goes to the stream, acknowledged. Settlement of the input: A matching publish waits for the stream acknowledgement. A
  publish error is a classified transient action failure and counts as an attempted action. The publisher does not fall
  back to core NATS. The processor does not request redelivery of the input for that failure. D6 decides the input
  outcome across all rules and saves: a reported publish failure with every evaluation otherwise complete yields Ack; a
  subsequent record revision conflict yields Terminate with reason `conflict`. Tests first:
  `TestStreamPublishFailureSettlement` (Ack when the rest completes, Terminate `conflict` when the save then conflicts)
  and the issue's `TestPublisherRoutesByPort` case (a port declaring `agent.task.*`, its stream absent: a publish to
  `agent.task.coordinator` fails classified transient, not sent as core NATS). Premises: `publisher.go:36-66`,
  `internal/flowgraph/flowgraph.go:412`, `docs/configuration.md:77-80` (rewritten to the new routing). Check: each test
  failed first, then passes; `task verify`; `Closes #814` in the PR body.
  Done: both tests failed first, then pass (`notes/4.6.md`); matching is token by token in `publisher.go` since
  6302e6bc, where `task verify` passed; `Closes #814` in the PR #816 body.

## 5. Land

- [x] 5.1 Before archiving: #811's fix (#817) has merged and `origin/main` is merged into this branch (`design.md`
  D11). Then sync `openspec/specs/rule-processor/`, `rule-matching/`, `harness-boundaries/` and archive the change as
  the PR's last content commit. Check: `gh issue view 811 --json state` shows CLOSED; `task spec:check`.
  Done: #811 CLOSED; `origin/main` (d212799c) merged at 376b477c; specs synced and the change archived in this
  commit; `task spec:check` passes.
