# Proposal: refuse-heartbeat-ack-policies

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:4ab4c24dae73

Track: `design` (adds a Requirement to `transport-client`). Closes #1089. **Breaking.** No gate file changes.

## Why

A component that finishes messages one by one needs the `explicit` ack policy. With `all`, finishing one message also
finishes every earlier one, including one still being worked on. With `none`, the server counts a message as finished on
delivery. Either way a failure or a restart can lose messages; graph-ingest and objectstore did lose them (#1039, #1040).

`natsclient.ValidateHeartbeatDeliveryPolicy` is the setup check for heartbeat delivery, which finishes each message on
its own. It receives the consumer's configuration, ack policy included, checks only the timing, and accepts all three.

## What changes

The check refuses every ack policy except `explicit` and empty (which means `explicit`), before the caller creates its
consumer. The error names the value and what to write.

## What the refusal reaches

`ConsumeDeliveryWithHeartbeat` runs no work without a policy, and only this check builds one. So every heartbeat
delivery passes through it. The callers:

- **Here:** graph-ingest and the rule processor, at `Start` and for each message. Both already refuse `all` and `none`
  when they are built, so nothing changes for them.
- **semteams:** seven calls. Four write `explicit`. **Three take the policy from the port's configuration**, in its
  tools, model and loop components, and nothing there refuses `all` or `none`: the #1039 defect, in a consumer.
- **semmachina:** three calls, all `explicit`. semsource, semconnect, semboids and bbops do not call it.

## What it does not reach

- **`SettleDelivery` and `SettleDeliveryWithRetry`.** They take a message, and a message does not say its consumer's ack
  policy. A caller can use them without this check. semteams' loop does, on its lanes without a heartbeat (signals,
  approvals), with the policy again from the port. Those lanes keep the defect until semteams checks the policy itself.
- **A caller that checks one configuration and creates its consumer from another.** Forbidden by comment, not detected.
- **Code that acknowledges messages itself**, as objectstore does (#1089 says it uses the helper). It has its own refusal.

## Who breaks

A Go call passing `all`, `none` or an unknown name. No value written in the six consumers read breaks. A semteams
deployment that sets either on a heartbeat lane's port stops starting. Its operator removes the setting and replaces the
durable consumer, whose ack policy NATS does not change; `processor/graph-ingest/README.md` lists the checks to make
first. Configurations kept outside the repositories could not be read.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A program that asks for heartbeat delivery with `all` or `none` is refused at setup** (recommended). The other
  option, a logged warning, leaves messages being lost.
- **Settling without a heartbeat stays unchecked, and the comments there say so** (recommended). The other option makes
  both functions take the consumer's configuration. It breaks every caller, and after beta it is no longer open.
- **The components' own refusals stay** (recommended). They name the port and run in the offline check, before any
  server is involved. The other option removes them, and the mistake shows only at start.

## Impact

`natsclient/delivery_settlement.go`, its comments and tests; the `natsclient` ledger row.
