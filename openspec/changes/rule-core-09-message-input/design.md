# Design: rule-core-09-message-input

Pin: SemStreams `8b99efe9`, `processor/rule/`. Inventory `inventory.md` (INVENTORY PASS, base 44be307d). Givens: split
plan PR 9 corrections (`split.md:72-79`), owner decisions 1 and 2 (`split-plan/design.md:25-66`), #788's forwards,
the judge's rulings on #812 (comments 7272585945, 7272702518), PR 7 D2, D5, D8 and PR 8 D2, D6(a), D9, D11, ADR-111
D3, D4, D6, ADR-112, ADR-113. Readers: a cross-provider judge first (task 1.2). Spec deltas: `rule-processor`,
`rule-matching`, `harness-boundaries`.

## Context

The processor loads, checks and starts a pack but refuses every input port and every enabled rule
(`config.go:110-118`, `processor.go:125-132`); the evaluation and the executor have test callers only (inventory § 3).
The pin reads messages inline in each subscription callback and acknowledges every JetStream delivery whatever
happened (inventory § 2 P1-P4, P10, P11). Main already has the pieces this path needs: the evaluation and its outcomes
(inventory § 4 table), natsclient's settlement and heartbeat helpers (`delivery_settlement.go:278-310`), the keyed pool
(`internal/dispatch/keyed_pool.go:123`), `WaitConsumerHandlers` (`natsclient/owned_delivery.go:232`), and a component
that drains on `Stop` and proves it with a held handler (`storage/objectstore/component.go:505-537`,
`stop_join_integration_test.go:69`).

## Goals / Non-Goals

Goals: `nats` and `jetstream` message inputs; decode; the message key; settlement per outcome; `Stop` draining before
the run context ends; the message-path metrics, the rule-event notification, docs. Non-goals: entity input and
`kv-watch` (PR 10, #789), cron and timers (PRs 11, 14), hot reload and runtime controls (PR 12, #791), #811 and #813
(draft #817), #815 (its own change, D11). Also a goal: #814, a wildcard stream port's publish acknowledged (D11).

## Decisions

**D1. One PR, three review units (owner decision).** Carried pin lines about 670 production and 1,050 test (inventory
§ 1), under the guide. (a, recommended) one PR: unit A admission, decode, key, routing (tasks 2); unit B lanes,
settlement, consumer, drain (3); unit C metrics, notification, docs (4). (b) 9a core NATS, 9b JetStream: the
settlement table and the drain proof would be written twice. Blast radius: `processor/rule`, one allowlist line.

**D2. What is admitted (forward from PR 8).** Construction accepts input ports of kind `nats` and `jetstream`; any
other kind stays refused, naming port and kind (`kv-watch` until PR 10). An enabled rule with no `entity.pattern` is
accepted when at least one message input exists, else refused as today ("no input feeds it"); an enabled entity rule
stays refused. With a message input, construction refuses a missing payload registry (precedent
`processor/graph-ingest/component.go:271-272`). Each message is decoded and validated (`ingest.go:45-52`).
`$entity.` stays refused in message rules (PR 6 D6): the key gives a message rule no entity. Other option: admit
input ports with no enabled rule check; an enabled message rule with no input then loads and never fires (silent).
Proof: `TestConstructionAdmitsMessageInputs`, `TestDeclarePortsMatchesConstruction` (updated).

**D3. The message key (owner decision; PR 7's forward).** (a, recommended) a `GenericJSON` payload's `entity_id` string
is the key (inventory § 13; semboids sets it). It becomes `ec.EntityID`, the target of lifecycle actions and the default
subject of triple actions, so it passes the shared entity-ID validator (`pkg/types/entity_id.go:149`) at entry; one that
fails it fails each rule's evaluation before any action, classified invalid. Any other message is **unkeyed**: each rule
evaluates it once with no stored record read or saved, so a match runs `on_enter` every time and `on_exit` never;
every-N above 1 never fires, cooldown never holds, and no cap binds, the default cap of three included
(`fire.go:216-224` counts from a fresh record). That is the pin's outcome made explicit, without its one stored record
per message and rule that nothing deletes (F19). Declared: `semengine_rule_messages_total{…,keyed="false"}` counts them,
and every rule logs one Warn the first time it is evaluated unkeyed, saying its gates and cap do not apply. (b) the pin:
key by message ID and store it: unbounded growth of a bucket that never expires. (c) also key a payload implementing
`graph.Graphable` by its `EntityID()` (`graph/graphable.go:54-56`): a typed identity contract the pin deliberately kept
separate (`message_handler.go:415-432`); forecloses nothing if added later. (d) refuse the gate keys on message rules at
load: forecloses per-entity cooldown for keyed messages. Proof: `TestMessageKey` (keyed, unkeyed, a non-entity
`entity_id`), `TestUnkeyedStoresNothing`.

**D4. Routing.** (a, recommended) every enabled message rule is evaluated, in load order, for every message of every
message input, as at the pin (P6); documented in `docs/configuration.md`. (b) a per-rule subject filter: a new rule
key, which no consumer asks for. Seam: a rule written for one subject also reads other inputs' messages whose fields
match. Proof: `TestEveryRuleSeesEveryInput`.

**D5. Processing: one key at a time, under the run context (judge ruling, task 1.2 round 1).** Each message is keyed
and its rule evaluations run on a keyed pool built in `Start` on the run context (PR 7 D2: "PRs 9 and 10 run one key
at a time"; `keyed-dispatch` spec). The processor recovers a panic in each rule's evaluation and decides `panic`
itself; a panic outside a rule's evaluation reaches the helper, which quarantines it (D6, interrupted work). An unkeyed
message takes a lane by its message ID. Ack wait and heartbeat come from the port (`ack_wait`, `heartbeat_interval`),
defaults 30 s and a quarter of it (graph-ingest's, `consume.go:52-62`).

**D5 — Delivery lifetime.** For a JetStream input, start the heartbeat helper on the processor's run context when the
callback accepts the delivery, before decode or any wait for a pool lane. Keep it active through the lane's result. Only
the lane evaluates rules for the key. Queued work whose delivery context has ended starts no action; work already
running observes that context and is joined before the helper returns. The helper alone attempts settlement. Core NATS
uses the same keyed evaluation and drain without JetStream settlement. Test with two input consumers delivering the same
key to one busy lane: hold the first action, observe progress for the waiting second delivery across its ack wait, then
release the first and verify both outcomes and action counts on the healthy connection.

The input callback starts each delivery's helper on its own goroutine on the run context and returns at once, so the
next delivery on the same consumer is accepted, with its own heartbeat, while earlier ones wait for their lane; whether
nats.go calls one consumer's handler one delivery at a time is not promised (inventory § 12), and the design relies on
neither answer. `Stop` joins every helper (D8). Each JetStream input enforces a finite local limit on live delivery
helpers, counting each delivery attempt, including redeliveries of the same stream sequence. Admission reserves capacity
before launching a helper and releases it only after that helper has finished. An accepted delivery starts its heartbeat
before decode or a lane wait. If a delivery arrives at capacity, the processor leaves it unsettled, starts no action or
helper for it, and declares the interruption through D6's stop and Health path. A declared max_ack_pending of -1 is
refused. An omitted or zero value still requires a finite local limit. Test admission at a limit of one with the first
attempt held and a second attempt of the same sequence presented. Verify that only one helper was admitted, the second
attempt started no action, and shutdown joins the held helper. The local limit is the processor setting
`max_live_deliveries`, applied to each JetStream input; a given value below 1 is refused at port declaration and
construction, naming the key. Omitted, it is twice the input's effective max ack pending: the port's `max_ack_pending`
when positive, else nats-server's default of 1000 (`JsDefaultMaxAckPending`, `server/consumer.go:609` at v2.15.3; read,
not probed, ADR-112). Twice, not equal: a helper releases its slot only after it finishes, and its `Ack`
(`delivery_settlement.go:425`) does not wait for the server, so the server can free a pending slot and send the next
message before the acknowledged helper has released its own; a limit equal to max ack pending would turn ordinary
backpressure into a full stop. `TestHelperAdmissionLimit` sets `max_live_deliveries` to 1 through configuration and
presents the second attempt through the consumer callback of a started processor, an in-package call with no production
hook. The busy-lane test runs two cases: one consumer delivering two messages for one key, and two consumers delivering
one each. Progress for the waiting delivery is observed on the server: the test owns a witness consumer on the same
stream that never acknowledges, with an ack wait twice the rule port's, and fetches the waiting message from it only
after the processor has counted that message in `semengine_rule_messages_total` (counted before the lane wait). The
witness's redelivery is the ordering event: a full rule ack wait has passed on the server since the processor accepted
the message; then the rule consumer shows no message redelivered and the waiting one still pending, and the test
releases the first action. That the server times the two consumers' ack waits alike within one extra ack wait is not
promised (ADR-112); the test is shown able to fail by starting the heartbeat in the lane and seeing it go red. Proof of
the limit: `TestHelperAdmissionLimit`. Other options: (b) inline in the callback, as the pin: two inputs evaluate one
key at once, the 30-second callback context ends actions mid-list and the delivery is still acknowledged, a panic is
Nak'd and re-runs every action (P10, P11). (c) the heartbeat started in the lane, as graph-ingest does
(`keyed_ingest.go:203-245`): a delivery waiting for a busy lane passes its ack wait and runs twice. (d) the pool settled
by hand (objectstore): no heartbeat at all. Proof: `TestBusyLaneKeepsWaitingDelivery`.

**D6. Settlement (judge question; split correction; #788 forward).** One decision per JetStream message from its
rules' outcomes (inventory § 4 table; "attempted" is `fireResult.attempted`, `fire.go:88`). Every row but the first
two logs once at Error (rule, key, reason) and counts `message_failures_total{reason}` and one shell error.

| Outcome | Delivery | Reason |
| --- | --- | --- |
| every rule evaluated; failed actions were reported, counted and saved (PR 7 D8) | Ack | none (`action_failures_total`) |
| the payload is not rule-readable, so no rule is evaluated | Ack | none (`unreadable_payloads_total`, D9) |
| every evaluation error is a classified transient failure before any action, no action was attempted in the delivery, and another delivery is allowed | Retry after 5 s | `transient` |
| the same, with no delivery left (`NumDelivered` at `MaxDeliver`) | Terminate | `exhausted` |
| decode or validation failed | Terminate | `decode` |
| a save met a changed record (`errs.ErrRevisionMismatch`, checked before the class) | Terminate | `conflict` |
| a rule failed before any action, not transient (bad key, unfilled template) | Terminate | `invalid` |
| a save failed after an action | Terminate | `save` |
| a rule's evaluation panicked | Terminate | `panic` |
| a rule failed transiently and an action was attempted in the delivery | Terminate | `partial` |

The processor's own decision never redelivers a message once an action was attempted (ADR-111 D3).

**D6 — Consumer policy.** A rule JetStream input requires explicit acknowledgements. An omitted ack policy uses the
explicit default. Port declaration and construction reject `none` and `all`, naming the port and policy. Test both
refusals and the default. A delayed retry requires every evaluation error in that delivery to be a classified transient
failure before any action, zero actions attempted across the whole delivery, and another delivery allowed. A terminal
outcome takes precedence over retry regardless of rule order.

**D6 — Interrupted work and uncertain settlement.** On `OwnerStopRequired()`, leave the delivery unsettled, log and
count `interrupted`, and stop further evaluation on the affected delivery lane. Work waiting on that lane must not start
another action after the stop. Prove this with a second waiting message and a product action. On a terminal-method
error, log and count `settle` and do not issue another settlement call. A local success does not confirm receipt by the
server. The server may redeliver if settlement was lost and another attempt is available, including after an action ran
or after a local success with no error to count. Product actions can therefore repeat. Stopping the local lane does not
fence another replica.

Graph-ingest keeps its lane running after the helper asks it to stop, and says why: its applied-sequence record makes a
redelivery apply once (`keyed_ingest.go:340-360`). Rule actions have no such guard, so the rule processor stops the lane
and, to lose nothing, stops taking input on every input: messages not yet delivered stay on the stream; work that has
not started an action starts none, and its delivery is left unsettled like the interrupted one, for the server to
deliver again (to another replica, or after a restart); work already running on other lanes finishes and settles. The
processor never retries or terminates a message because of the stop, so nothing is ended `exhausted` by it. A delivery
that arrives at the helper limit (D5) takes the same path: it starts no helper or action, is left unsettled, and stops
the processor's input. Each delivery it leaves is logged and counted `interrupted`, and Health reports the processor
degraded, naming the input, until it is restarted; nothing restarts it on its own (the service layer does not act on
Health). Core NATS messages sent while it is stopped are not received, as core NATS is at most once. A core NATS message
gets the same evaluation and signals and no settlement (at most once, `transport-client` spec `:160-170`). Other
options: (b) always Ack plus the signals: a transient store hiccup loses the message. (c) Nak every error: re-runs
actions, forbidden by ADR-111 D3. (d) keep the lane running after `OwnerStopRequired()`, as graph-ingest does: with no
redelivery guard, waiting work runs actions the server may deliver again. Proof: `TestSettlementByOutcome`, one subtest
per reason above, each observing the delivery on the server, the Error line and the counter, and
`TestSettlementByOutcome/precedence` (a terminal outcome before and after a transient one, in both rule orders,
terminates); `TestJetStreamInputAckPolicy` (`none` and `all` refused by the port declarer and by construction, naming
port and policy; omitted is `explicit`).

TestSettleFailureDeclared waits for the delivery helpers to join and verifies one reported settlement failure and zero
interruptions. Exercise the processor's delivery path with a test message implementing jetstream.Msg that records Ack,
Nak, NakWithDelay and Term calls and returns an error on the first terminal call. After the helper has joined, assert
exactly one terminal call in total. An extra call whose error is ignored must fail this assertion.

TestOwnerStopStopsLane keeps the held action and the second waiting message. For the intake-stop assertion, trigger the
owner-stop result while a real input connection is still usable, or restore connectivity and demonstrate it before
publishing the third message. Verify degraded Health naming the input, no action for the waiting message, and the third
message still pending. Show the intake assertion fails when the stop-taking-input step is removed while the interrupted
metric and degraded Health remain.

In both tests the delivery path is the consumer callback of a started processor, called by an in-package test; no
production hook is added. `TestSettleFailureDeclared` hands that callback its recording message.
`TestOwnerStopStopsLane` holds the product action of a real delivery on the live input, with a second real delivery for
the same key waiting on its lane; it then hands the same consumer callback a trigger, a recording message whose
`Metadata()` returns an error, so the helper returns a real owner-stop result before running any work
(`natsclient/delivery_settlement.go:321-323`) while the connection still works; the trigger never reaches a lane. The
test waits for the `interrupted` count as its ordering event. Before publishing the third message it waits for the
server to show no pull request outstanding on the processor's consumer, so the check does not rest on timing; with the
input stop removed from the owner-stop branch, that wait never completes, or the third message is delivered. A second
case reaches the same stop through the helper limit: with `max_live_deliveries` 2 and the port's `max_ack_pending` above
it, a real message for another key arrives at capacity. How long a stopped consume's pull request stays listed on the
server is not promised; task 3.1 records a probe at the pinned version.

**D7. The consumer (split correction; F5).** Created with `GetConsumerConfig` and `ConsumeStreamWithConfigContexts` (the
run context as handler parent) in one file, `processor/rule/input.go`, added to `policyEntryPointAllowlist`
(`consumerpolicy_test.go:40-43`); the `harness-boundaries` requirement then names all three files, objectstore's
included. (a, recommended) the durable is named `rule-<pack ID>-<port name>`: replicas of one pack share it and split
its messages, two packs on one subject each get every message; construction refuses a port name that cannot be in a
consumer name. The ack policy is `explicit`, `none` and `all` refused (D6, consumer policy); `max_ack_pending` `-1` is
refused (D5). Deliver policy defaults to new (no replay of history on first boot); the stream must exist (`AutoCreate`
off), awaited as the pin does; that wait is the third copy of one loop (F7, with graph-ingest's and objectstore's), left
as it is: consolidating it is optional and changes neither's behaviour. (b) the pin's `rule-processor-<subject>`: two
packs on one subject split each other's messages. (c) objectstore's per-instance hash: replicas of one pack would each
run every message. Proof: `TestTwoPacksOneSubject`, the consumer guard.

**D8. Stop drains before the run context ends (judge ruling 7272585945).** `Stop` stops every input taking messages,
lets each accepted message finish its rules, actions, save and settlement, joins the consumers' handlers
(`WaitConsumerHandlers`, not `Closed()`, F12), the delivery helpers the callbacks started (D5) and the pool, then
ends the run context and returns nil. If `Stop`'s
context ends first it returns that error, leaves the run context live and keeps what it holds for a later `Stop`
(lifecycle suite). Proof: `TestStopFinishesHeldMessage`, JetStream and core, on objectstore's shape
(`stop_join_integration_test.go:60-67`): a product action registered through `RegisterWith` blocks until released; the
test publishes and waits for the action to start; a first `Stop`, under a context the test then cancels, returns that
context's error while the action is held (the ordering event: stopping has begun and waits); the test releases the
action, which sees its context live; the record is read back as saved, for JetStream the server shows the message
acknowledged (no acknowledgement pending, the ack floor at its sequence), and a second `Stop` returns nil.
No test-only hook. Other option: the pin's fake handle in private fields (a back door).

**D9. Metrics and status (PR 8 D9's move; split corrections; decision 1).** On the component's registry:

- `semengine_rule_messages_total{pack_id,port,keyed}` replaces `messages_received_total{subject}` (F14); each message
  also counts on the shell (`CountInput`).
- `semengine_rule_firings_total{pack_id,rule_id}`: each evaluation whose list attempted an action, decision 1's count
  (replaces `total_triggered` and `triggers_total`).
- `semengine_rule_message_failures_total{pack_id,reason}`: typed reasons from D6 at each site (replaces `recordError`).
- `semengine_rule_unreadable_payloads_total{pack_id,rule_id,payload_type}`: PR 6 D7's metric. The message path reads
  the payload's rule fields once and reports per rule; `matchMessage` goes (test callers only, F6), so one match path
  remains.
- `events_published_total` gains `event_type="rule_event"` (decision 1).

Not carried: `evaluations_total`, `evaluation_duration_seconds`, `state_transitions_total`, `action_gate_passes_total`
(every-N is the evaluator's, PR 7 D5; its forwarded gate-pass test goes), `errors_total`. Cost: semteams' dashboard
query on evaluations changes (its names change anyway). `DebugStatus` stays two counts. Other option: carry all seven
renamed. Proof: `TestMessageMetrics`, `TestUnreadableCounted`.

**D10. The rule-event notification (decision 1: "stays").** (a, recommended) when an output port is named
`rule_events`, each firing sends a JSON object `{rule_id, pack_id, entity_id, event_type: "triggered", timestamp}`
through the publisher (so a `jetstream` port is acknowledged), documented beside the publish message
(`docs/actions.md:125-135`); a failed send is logged and counted (`reason="notification"`) and does not change
settlement. Not carried: the pin's duplicate `action` and `processor` keys (F15). (b) a registered payload in a
`message.BaseMessage`: a payload package and a product registration step for a notification no consumer reads.
Proof: `TestRuleEventNotification`.

**D11. Follow-ups and forwards.**

- #811, #813: out; draft #817 does them. The scope ruling says #811 lands before or with PR 9, so this PR merges
  only after #817 has merged, and merges `origin/main` first (both edit `processor/rule/docs/configuration.md`).
  #813 cannot trigger on this path (D2).
- #814: settled here (`Closes #814`, task 4.6), as the scope ruling requires before message rules can first fire (#9
  comment 7280983629). Option (a), taken: a `publish` subject that a `jetstream` output port's subject matches under
  NATS wildcard rules (`*` one token, `>` one or more) goes to the stream; a missing stream fails the action, classified
  transient (`publisher.go:36-66`; nearest instance `internal/flowgraph/flowgraph.go:412`). A matching publish waits for
  the stream acknowledgement. A publish error is a classified transient action failure and counts as an attempted
  action. The publisher does not fall back to core NATS. The processor does not request redelivery of the input for that
  failure. D6 decides the input outcome across all rules and saves: a reported publish failure with every evaluation
  otherwise complete yields Ack; a subsequent record revision conflict yields Terminate with reason `conflict`. Proof:
  `TestPublisherRoutesByPort` (port `agent.task.*`, stream absent, publish to `agent.task.coordinator`). (b) a declared
  fallback (plain NATS, logged and counted): observable, but the loss on a missing or full stream stays.
- #815: not this PR. The scope ruling places it as its own change after #814, before PR 10 (#789). Until it lands,
  two processors on one pack is the doubled effect the adopter seam names.
- Forwarded tests that need entity input move to PR 10 (#789): PR 4's four semteams action test files all run rules
  with an entity pattern, so they move to processor tests on NATS when entity input lands in PR 10 (#789); PR 5's
  `rule_integration_test.go:773-930` (`update_kv` end to end) drives entity state and moves to PR 10 (#789) too.
- Carried: `payload_projection_test.go:302-428`, the projection integration test, `rule_event_notification_test.go`,
  rewritten to the harness rules. Not carried: `message_handler_test.go` (no `hasStatefulRuleActions`), the
  `GetRuleMetrics` and `GetRuntimeConfig` assertions (`rule_integration_test.go:404-405`, `:495`), the fake drain test.
- `fire_every_n_events` gates actions through PR 7's `fire` on this path; this PR adds no gate.
- Not carried: the message cache write (F16; its key is refused, PR 8 D4) and the per-message rule-map copies (F17;
  rules are fixed at construction, `processor.go:41`).

**Adopter seam.** semboids, which binds three runtime-control methods unconditionally (`internal/api/controls.go:7-11`,
`cmd/semboids/main.go:407-409`), cannot boot on PR 9 and needs PR 12 (#791); earlier use would need semboids to make
that binding optional. Otherwise a product must: register the payload types its inputs carry (boot error otherwise);
send `entity_id` in a `GenericJSON` payload for per-entity state (else unkeyed, counted and warned); give a `jetstream`
input the `explicit` ack policy or none (`none` and `all` are refused at boot, as is `max_ack_pending` `-1`); use
JetStream for anything that must not be lost (core NATS is at most once, and each replica evaluates every message, the
second save refused); and expect a product action to repeat now and then, since a lost settlement lets the server
deliver a message again. semboids' steering rules keep the default cap of three firings per boid and rule (PR 7 D6).

## Risks / Trade-offs

- A retried message (D6 `transient`) re-evaluates every rule; a rule that saved without acting sees its own record, as
  a next message would, and an every-N entry it stopped counts the same message twice (`evaluation.go:144-150`).
- A settlement lost on the way to the server, or a delivery left unsettled (`interrupted`, `settle`), can be delivered
  again and its actions run again, even after a local success; declared, not prevented, as the path has no redelivery
  guard. Stopping a lane does not fence another replica.
- After `OwnerStopRequired()`, or a delivery at the helper limit, the processor takes no input until an operator
  restarts it; Health says so and nothing
  restarts it on its own. Its messages wait on the stream, unsettled, and none is ended by the stop; core NATS messages
  sent meanwhile are not received.
- A redelivery burst after a long pause (a process paused past its ack wait) can still reach the helper limit, and
  then stops input; declared through the `interrupted` count and Health, not prevented.
- An action that never returns holds its key's lane, and the heartbeats keep its message and those waiting behind it;
  `Stop` is bounded by its context.
- Two message inputs carrying one key are serialized by the pool, but their order is arrival order, not publish order.

## Migration Plan

semboids: as Adopter seam, after PR 12. semteams: nothing until PR 10. No stored-state migration. Merge order: #817
first, then this PR after merging `origin/main` (D11); #761 (nats.go 1.56.0) first or after, re-running the
natsclient tests this design cites.

## Open Questions

None. #814 and #815 were placed by the scope ruling (#9 comment 7280983629); D11 records each.
