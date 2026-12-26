# Proposal: document-spent-deliveries

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:16b20d23202d

Track: `quick`: two documents, and one sentence and one scenario of one spec. No spec Requirement is added, one capability
is touched, and no default, behaviour or exported surface changes. Closes #1146.

## Why

The server counts deliveries, not attempts. When graph-ingest stops and the stop's deadline passes first, every input
still queued is sent back untried, and each send-back uses one of its deliveries. A crash does the same to every input
the program was holding (measured: [notes/probe.md](notes/probe.md)). With the default of three deliveries, three of
these in a row park inputs that were never tried. The documents say an input is parked after "3 failed deliveries", so a
reader takes a parked input for one that failed three times. On 2026-12-26 the owner decided on #1146 to keep the
default and document this.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Correct the spec sentence too.** `openspec/specs/graph-ingest-recovery/spec.md` says "An input sent back because
  graph-ingest is stopping SHALL carry no delay". That holds for an input still queued. An application the stop cuts
  short, when it fails, waits like any other failure (`natsclient/delivery_settlement.go`,
  `ConsumeDeliveryWithHeartbeat`). Recommended: narrow the sentence to an input sent back untried, which is
  all its scenario says, and add a scenario for the application cut short. Other option: leave the
  spec and correct the README alone, so the two disagree.

## What changes

- `docs/contract.md`, "Delivery and parked input": the server stops after 3 deliveries, not 3 failed ones; a stop that
  runs out of time or a crash can use one up, so a parked input may never have been tried. The "about 35 seconds"
  sentence holds only when no delivery was spent that way.
- `processor/graph-ingest/README.md`, "When an input cannot be applied": the same, with what to do (give `Stop` time to
  finish, publish a parked input again, or raise `max_deliver`), and the last sentence narrowed as above.
- The spec sentence and scenario above.

## Not in scope

The default `max_deliver`, the waits, and any code or doc comment. The rule processor's pages. #1145 follows as its own
pull request.

## Impact

Documents only. No open pull request edits these three files (#1160, #1162 and #1163 were checked).
