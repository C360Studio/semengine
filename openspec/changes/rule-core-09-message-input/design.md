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

**D3. The message key (owner decision; PR 7's forward).** (a, recommended) a `GenericJSON` payload's `entity_id`
string is the key (inventory § 13; semboids sets it). It becomes `ec.EntityID`, the target of lifecycle actions and the
default subject of triple actions, so it passes the shared entity-ID validator (`pkg/types/entity_id.go:149`) at
entry; one that fails it fails each rule's evaluation before any action, classified invalid. Any other message is
**unkeyed**: each rule evaluates it once with no stored record read or saved, so a match runs `on_enter` every time and
`on_exit` never; every-N above 1 never fires, cooldown never holds, and no cap binds, the default cap of three
included (`fire.go:216-224` counts from a fresh record). That is the pin's outcome made explicit, without its one
stored record per message and rule that nothing deletes (F19). Declared: `semengine_rule_messages_total{…,keyed="false"}`
counts them, and every rule logs one Warn the first time it is evaluated unkeyed, saying its gates and cap do not
apply. (b) the pin: key by message ID and store it: unbounded growth of a bucket that never expires. (c) also key a
payload implementing `graph.Graphable` by its `EntityID()` (`graph/graphable.go:54-56`): a typed identity contract the
pin deliberately kept separate (`message_handler.go:415-432`); forecloses nothing if added later. (d) refuse the gate
keys on message rules at load: forecloses per-entity cooldown for keyed messages. Proof: `TestMessageKey` (keyed,
unkeyed, a non-entity `entity_id`), `TestUnkeyedStoresNothing`.

**D4. Routing.** (a, recommended) every enabled message rule is evaluated, in load order, for every message of every
message input, as at the pin (P6); documented in `docs/configuration.md`. (b) a per-rule subject filter: a new rule
key, which no consumer asks for. Seam: a rule written for one subject also reads other inputs' messages whose fields
match. Proof: `TestEveryRuleSeesEveryInput`.

**D5. Processing: one key at a time, under the run context (judge question).** (a, recommended) the input callback
decodes, keys and submits to a keyed pool built in `Start` on the run context (PR 7 D2: "PRs 9 and 10 run one key at a
time"; `keyed-dispatch` spec). A lane runs the message's rule evaluations; a JetStream message runs inside natsclient's
heartbeat delivery helper (ADR-111 D6; graph-ingest's shape, `keyed_ingest.go:203-245`), so long action lists are not
redelivered mid-run and the work is not cut by the callback's 30-second context (P10). The processor recovers a panic
in each rule's evaluation and decides `panic` itself; a panic outside a rule's evaluation reaches the helper, which
quarantines it, leaving the message unsettled (D6). An unkeyed message takes a lane by its message ID. A submit
refused because the pool is shutting down is retried (nothing ran). Ack wait and heartbeat come from the port
(`ack_wait`, `heartbeat_interval`), defaults 30 s and a quarter of it (graph-ingest's, `consume.go:52-62`). (b) inline
in the callback, as the pin: two inputs evaluate one key at once, the 30-second context ends actions mid-list and the
delivery is still acknowledged, a panic is Nak'd and re-runs every action (P11). (c) the pool but settled by hand
(objectstore): no heartbeat, so a list past the ack wait is redelivered while it runs.

**D6. Settlement (judge question; split correction; #788 forward).** One decision per JetStream message from its
rules' outcomes (inventory § 4 table; "attempted" is `fireResult.attempted`, `fire.go:88`). Every row but the first
two logs once at Error (rule, key, reason) and counts `message_failures_total{reason}` and one shell error.

| Outcome | Delivery | Reason |
| --- | --- | --- |
| every rule evaluated; failed actions were reported, counted and saved (PR 7 D8) | Ack | none (`action_failures_total`) |
| the payload is not rule-readable, so no rule is evaluated | Ack | none (`unreadable_payloads_total`, D9) |
| a rule failed transiently before any action, and no rule attempted one in this delivery | Retry after 5 s | `transient` |
| the same, on the consumer's last delivery (`NumDelivered` at `MaxDeliver`) | Terminate | `exhausted` |
| decode or validation failed | Terminate | `decode` |
| a save met a changed record (`errs.ErrRevisionMismatch`, checked before the class) | Terminate | `conflict` |
| a rule failed before any action, not transient (bad key, unfilled template) | Terminate | `invalid` |
| a save failed after an action | Terminate | `save` |
| a rule's evaluation panicked | Terminate | `panic` |
| a rule failed transiently once another rule attempted an action | Terminate | `partial` |

The processor's own decision never redelivers a message once an action was attempted (ADR-111 D3). Two outcomes the
helper reports leave the message unsettled, and the server then redelivers it, actions included: the in-progress signal
failed (the work is cancelled mid-list, `delivery_settlement.go:357-364`), or metadata was unavailable or a panic
escaped a rule's evaluation (quarantine, `:321-330`, `:339-347`); reason `interrupted`. An `Ack`, `Nak` or `Term` call
that fails (`:432`) leaves it unsettled too; reason `settle`. Trigger for both: a dropped connection. The message path
has no redelivery guard, so these are declared, not prevented: an Error line and the reason counted, as graph-ingest
declares its interrupted work (`keyed_ingest.go:340-360`, `recordInterruptedWork`); the lane keeps taking input. A
core NATS message gets the same evaluation and signals and no settlement (at most once, `transport-client` spec
`:160-170`). (b) always Ack plus the signals: a transient store hiccup loses the message. (c) Nak every error: re-runs
actions, forbidden by ADR-111 D3. Proof: `TestSettlementByOutcome`, one subtest per reason above, each observing the
delivery on the server, the log line and the counter; `TestInterruptedDeliveryDeclared` (a short heartbeat interval;
the connection closed while an action is held; the test waits for the `interrupted` count, then sees the action's
context ended); `TestSettleFailureDeclared` (heartbeat interval and ack wait longer than the test can run, so no
in-progress signal is sent; connection closed, then the action released; the test waits for the `settle` count).

**D7. The consumer (split correction; F5).** Created with `GetConsumerConfig` and `ConsumeStreamWithConfigContexts`
(the run context as handler parent) in one file, `processor/rule/input.go`, added to `policyEntryPointAllowlist`
(`consumerpolicy_test.go:40-43`); the `harness-boundaries` requirement then names all three files, objectstore's
included. (a, recommended) the durable is named `rule-<pack ID>-<port name>`: replicas of one pack share it and split
its messages, two packs on one subject each get every message; construction refuses a port name that cannot be in a
consumer name. Deliver policy defaults to new (no replay of history on first boot); the stream must exist (`AutoCreate`
off), awaited as the pin does; that wait is the third copy of one loop (F7, with graph-ingest's and objectstore's),
left as it is: consolidating it is optional and changes neither's behaviour. (b) the pin's `rule-processor-<subject>`:
two packs on one subject split each other's messages. (c) objectstore's per-instance hash: replicas of one pack would
each run every message. Proof: `TestTwoPacksOneSubject`, the consumer guard.

**D8. Stop drains before the run context ends (judge ruling 7272585945).** `Stop` stops every input taking messages,
lets each accepted message finish its rules, actions, save and settlement, joins the consumers' handlers
(`WaitConsumerHandlers`, not `Closed()`, F12) and the pool, then ends the run context and returns nil. If `Stop`'s
context ends first it returns that error, leaves the run context live and keeps what it holds for a later `Stop`
(lifecycle suite). Proof: `TestStopFinishesHeldMessage`, JetStream and core, on objectstore's shape
(`stop_join_integration_test.go:60-67`): a product action registered through `RegisterWith` blocks until released; the
test publishes and waits for the action to start; a first `Stop`, under a context the test then cancels, returns that
context's error while the action is held (the ordering event: stopping has begun and waits); the test releases the
action, which sees its context live; the record is saved, the message acknowledged, and a second `Stop` returns nil.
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
- #814: settled here (`Closes #814`, task 4.6), as the scope ruling requires before message rules can first fire
  (#9 comment 7280983629). Option (a), taken: a `publish` subject that a `jetstream` output port's subject matches
  under NATS wildcard rules (`*` one token, `>` one or more) goes to the stream, acknowledged; a missing stream fails
  the action, classified transient (`publisher.go:36-66`; nearest instance `internal/flowgraph/flowgraph.go:412`).
  That failure comes after the effect (D6 row 1): it is logged and counted, the record is saved, the message is
  acknowledged, and the publish is not retried.
  Proof: `TestPublisherRoutesByPort` (port `agent.task.*`, stream absent, publish to `agent.task.coordinator`).
  (b) a declared fallback (plain NATS, logged and counted): observable, but the loss on a missing or full stream
  stays.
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
send `entity_id` in a `GenericJSON` payload for per-entity state (else unkeyed, counted and warned); use JetStream for
anything that must not be lost or run twice across replicas (core NATS is at most once, and each replica evaluates
every message, the second save refused). semboids' steering rules keep the default cap of three firings per boid and
rule (PR 7 D6).

## Risks / Trade-offs

- A retried message (D6 `transient`) re-evaluates every rule; a rule that saved without acting sees its own record, as
  a next message would, and an every-N entry it stopped counts the same message twice (`evaluation.go:144-150`).
- A message left unsettled by a dropped connection (`interrupted`, `settle`) is redelivered and its actions run again;
  declared, not prevented, as the path has no redelivery guard.
- An action that never returns holds its key's lane and the heartbeat keeps its message; `Stop` is bounded by its
  context.
- Two message inputs carrying one key are serialized by the pool, but their order is arrival order, not publish order.

## Migration Plan

semboids: as Adopter seam, after PR 12. semteams: nothing until PR 10. No stored-state migration. Merge order: #817
first, then this PR after merging `origin/main` (D11); #761 (nats.go 1.56.0) first or after, re-running the
natsclient tests this design cites.

## Open Questions

None. #814 and #815 were placed by the scope ruling (#9 comment 7280983629); D11 records each.
