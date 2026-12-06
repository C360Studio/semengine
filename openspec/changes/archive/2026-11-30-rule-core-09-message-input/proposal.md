# Proposal: rule-core-09-message-input

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:19eaa847726d

Track: `design`. Split plan PR 9. Changes `rule-processor`, `rule-matching` and `harness-boundaries`. Closes #788, #814.

## Why

The rule processor loads and starts a rule pack but reads nothing, so no rule fires. SemStreams' message path
acknowledged every message whatever happened to it, keyed most messages by their own ID and kept a stored record for
each one forever, classified its errors by searching their text, and ended its stop without proving that a message
in progress had finished.

## What changes

- The processor reads messages from core NATS subjects and JetStream streams, and fires the rules that match them.
- Each JetStream message is settled from the outcomes of all its rules and saves. Core NATS inputs use the same rule
  evaluation and have no acknowledgement.
- Stopping finishes every message already taken before the processor lets go of its work.
- New metrics count messages, firings, failures by reason, and payloads a rule cannot read.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A judge reads the design before any code**, as your ruling of 2026-11-29 allows.
- **One change in three review parts (recommended).** It is under the size guide. The other way splits core NATS from
  JetStream and writes the settlement rules twice.
- **Message inputs are accepted; entity inputs still are not (recommended).** A pack with an enabled message rule now
  boots when it has a message input. The other way also accepts rules no input can feed.
- **Keep rule state per entity (recommended).** A GenericJSON payload with a valid string `entity_id` gets per-entity
  cooldowns, counts and caps. An invalid ID fails evaluation before any action. Unkeyed messages are counted and
  evaluated with fresh state, with one warning per rule. A match is a fresh entry, so a rule set to fire every second or
  later match never reaches that count.
- **Every message rule sees every message input (recommended),** as today, and the docs say so. The other way adds a
  per-rule subject setting no one has asked for.
- **Process one message per key at a time within each processor (recommended).** Each admitted JetStream delivery starts
  sending progress before decode or a lane wait and continues through the lane's result.
- **Settle once from the whole delivery (recommended).** Acknowledge completed evaluations, including reported action
  failures, and unreadable payloads. Retry after five seconds only if every evaluation error was transient, no action
  was attempted and another delivery is allowed. A terminal outcome wins in either rule order. A failed settlement call
  is logged and counted once. Even a locally successful call can be lost without a reported error, so a later delivery
  can repeat an action.
- **Use explicit acknowledgements and bound live deliveries per stream input (recommended).** Omitting the ack policy
  selects explicit; `none`, `all` and unlimited `max_ack_pending` are refused. Each attempt takes a helper slot,
  including redeliveries. If capacity is full or the helper signals its owner to stop, leave the affected delivery
  unsettled, stop intake on every input and report degraded health until restart. Core NATS messages sent during that
  stop can be lost.
- **Each rule pack reads a stream through its own subscription (recommended).** Two packs on one stream each see every
  message; copies of one pack share the work. The other way lets two packs split each other's messages.
- **Stopping waits for messages in progress, proved with a real held action (recommended).**
- **Seven SemStreams metrics become four, one of them a count of firings (recommended).** That count replaces the old
  trigger total. The other way carries all seven renamed.
- **The rule-event notice stays, as a plain JSON object (recommended).** The other way wraps it in a registered message
  type no consumer reads.
- **Tests waiting for entity input move to the entity change (recommended).** Measured: none of them needs messages.
- **A rule's message to a stream named by a wildcard is sent to the stream and confirmed (recommended),** or the
  action fails, logged and counted. Today it goes out unconfirmed and is lost if the stream is missing. The other way
  keeps that, logged and counted.

## Impact

`processor/rule`, the consumer allowlist in `internal/harness/contract`, the rule docs, the ledger. About 670 production
and 1,050 test SemStreams lines. semboids still cannot boot: it requires the live rule controls, which come with the
hot-reload change. semteams is unaffected until entity input lands. This PR merges after #817. The duplicate pack check
(#815) is a separate service change before the entity-input PR (#789).
