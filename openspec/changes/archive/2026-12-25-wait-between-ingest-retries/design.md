# Design: wait-between-ingest-retries

Issue #859. Base `be825038`; every `file:line` is at that commit.

## Context

- **Where the retry is chosen.** `processIngest` builds a delivery policy for each input with
  `natsclient.ImmediateDeliveryRetry()` (`processor/graph-ingest/keyed_ingest.go:236-240`). `applyIngest` returns Retry
  for a failed read or write of the applied-sequence record, a record it cannot decode, a damaged stored entity, and
  any write failure that is neither invalid nor fatal.
- **The limit.** `max_deliver` on the port, else 3 (`component/port_jetstream.go:129`).
- **The delay exists already.** `natsclient.DelayedDeliveryRetry` (`natsclient/delivery_settlement.go:119`), used by the
  rule processor with 5 s (`processor/rule/input.go:31`).
- **Other places that send an input back**, none of them a failed application: a submit refused at stop
  (`consume.go:298`), a policy refused at stop (`keyed_ingest.go:250`), a panic in the lane's own code
  (`keyed_ingest.go:211`).
- **Readiness** counts delivered and unfinished inputs as backlog (`readiness.go:307-310`), waiting ones included.

Open pull requests #1129, #1130 and #1131 touch no file of this change today. #1129 and #1130 work in `config/`, #1131
in `processor/rule`; if one edits `docs/contract.md`, the later merges `main`. No order is needed.

## Measurements

Run on 2026-12-25 against the pinned image (nats-server v2.15.3, nats.go v1.56.0), one server. `notes/probe.md` has the
output and the probe.

| Question | Result |
| --- | --- |
| graph-ingest today, its record bucket gone: publish to parked | 12, 34 and 22 ms |
| `NakWithDelay` of 2 s, then 5 s | redelivered 2.0 s and 5.0 s later |
| a delay longer than the ack wait (40 s against 30 s) | honoured: 40.0 s |
| a waiting input counts as unfinished and holds a `max_ack_pending` slot | yes; with one slot, the next message waited until the first was parked |
| the parked notice after the last delivery | after a plain Nak 0.5 to 1.1 ms; after a 5 s delay, 5.0 s |
| `max_deliver` raised on an existing durable consumer | accepted |

The ruling points to a measurement of today's three deliveries in #1128. I did not find one there; the first row is new.

## Goals / Non-Goals

Goals: an input that fails only because storage is briefly unavailable is applied once storage is back.
Non-goals: outages longer than the deliveries last; republishing parked inputs; the rule processor's wait;
the shared default of `component.GetConsumerConfig`; an outage of the whole broker, where nothing is delivered.

## Decisions

- **D1. The wait depends on the delivery count.** When another delivery is allowed, wait 5 s after the first and
  30 s after later ones. Use the count in the delivery metadata. Graph-ingest keeps no retry counter across restarts.
  Not chosen: the consumer's `BackOff`. The settlement helper takes the shortest entry as the ack wait its in-progress
  signals must beat (`delivery_settlement.go:206-229`), and it would change the consumer on the server.
- **D2. The last delivery is sent back plainly.** A delay there gives no further delivery; it only postpones the parked
  notice and holds the slot and the backlog.
- **D3. The stop and panic paths stay immediate.** At a stop nothing failed, and a delay would let newer inputs overtake
  after a quick restart. An application cut because `Stop` ran out of time does wait: it is a failed application.
- **D4. No new key and no new exported name.** Two constants in the package.

An operator who opens none of this gets the longer survival. One who alerts on parked inputs sees them 35 seconds later.

## How it is proved

| Behaviour | Test |
| --- | --- |
| the wait asked for at deliveries 1, 2, 3 of 3; 1 of 1; 2 and 19 of 20 | unit table on `processIngest` with a message that records its settlement |
| each kind of retried failure waits | unit: record read, record write, entity write, damaged entity |
| the stop paths still send back at once | the existing tests, made to tell a plain Nak from a delayed one |
| an input whose storage is gone at its first delivery, and back before its second, is applied and not parked | integration, on the real 5 s wait |

The integration test takes at least 5 s: the wait is the behaviour, and there is no test-only way to shorten it. The
30 s wait is proved by the value handed to the server; the probe shows the server keeps such a value. The input is a delivery
count against a limit, so named examples at each boundary suffice; no generated check.

## Risks

- With 1,000 slots and the default waits, about 29 permanently failing inputs a second can stall the port.
  Document how `max_ack_pending` and server policy affect the available slots in the README.
- A server restart while an input waits was not measured. When that input returns is not promised here.
