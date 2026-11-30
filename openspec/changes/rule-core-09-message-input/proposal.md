# Proposal: rule-core-09-message-input

Approved-by:

Track: `design`. Split plan PR 9. Changes `rule-processor`, `rule-matching` and `harness-boundaries`. Closes #788, #814.

## Why

The rule processor loads and starts a rule pack but reads nothing, so no rule fires. SemStreams' message path
acknowledged every message whatever happened to it, keyed most messages by their own ID and kept a stored record for
each one forever, classified its errors by searching their text, and ended its stop without proving that a message
in progress had finished.

## What changes

- The processor reads messages from core NATS subjects and JetStream streams, and fires the rules that match them.
- Each message is settled by what happened to its rules: done, tried again only when nothing ran yet, or ended.
- Stopping finishes every message already taken before the processor lets go of its work.
- New metrics count messages, firings, failures by reason, and payloads a rule cannot read.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A judge reads the design before any code**, as your ruling of 2026-11-29 allows.
- **One change in three review parts (recommended).** It is under the size guide. The other way splits core NATS from
  JetStream and writes the settlement rules twice.
- **Message inputs are accepted; entity inputs still are not (recommended).** A pack with an enabled message rule now
  boots when it has a message input. The other way also accepts rules no input can feed.
- **A message's own entity ID decides its stored state; other messages keep none (recommended).** A plain JSON message
  carrying an entity ID gets cooldowns, counts and caps per entity. Any other message fires its rules every time it
  matches and is counted and warned about, instead of leaving a record behind forever. The other ways keep a record per
  message, or also treat graph payloads as keyed.
- **Every message rule sees every message input (recommended),** as today, and the docs say so. The other way adds a
  per-rule subject setting no one has asked for.
- **Messages for one entity are handled one at a time, and the server hears they are in progress from the moment
  they arrive (recommended),** so a message waiting behind a slow one is not delivered twice while the connection
  holds. The other ways start the progress signal only when work begins, or handle each message where it arrives.
- **A message is tried again only when nothing ran and every error was temporary (recommended).** Otherwise it is
  logged, counted and ended. If the connection drops mid-message, the processor stops taking messages until a restart;
  they wait on the stream. A lost confirmation can still bring a message back, so a product's action can repeat; that is
  logged and counted, not prevented. The other ways acknowledge or retry everything, or keep the line running.
- **Stream inputs confirm each message on its own, with a limit on unconfirmed ones (recommended);** else boot stops.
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
hot-reload change. semteams is unaffected until entity input lands. The duplicate pack check (#815) is its own change.
