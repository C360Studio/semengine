# Proposal: wait-between-ingest-retries

Approved-by:

Track: `design` (adds a Requirement to `graph-ingest-recovery`). Closes #859. **Breaking**: a default. No gate file changes.

## Why

When graph-ingest cannot apply an input because storage is failing, it sends the input back and gets it again at once.
The server allows three deliveries by default. Measured on the pinned server, all three are used up 12 to 34 ms after
the message is published. The server then gives the input up ("parks" it): its writes are missing until someone
publishes it again. So a storage failure of a tenth of a second can lose an input that only had to wait.

The owner ruled on 2026-12-25 that graph-ingest waits between retries, so that a short outage does not use up all three.

## What changes

After a failed application that a retry can fix, graph-ingest asks for the input again:

| Failed delivery | Next delivery comes after |
| --- | --- |
| the first | 5 seconds |
| any later one that is not the last | 30 seconds |
| the last one `max_deliver` allows | none; the server parks it at once, as today |

With the default of three deliveries, an input now survives an outage of about 35 seconds. `max_deliver` on the input
port stretches that: each delivery above three adds 30 seconds, so 20 gives about nine minutes.

## Who notices

- **Nothing to edit.** No configuration key, Go name or stored data changes, and the consumer on the server is untouched.
- **An input that can never succeed**, for example one for an entity whose stored value is damaged, is parked after
  35 seconds, not at once. Until then graph-ingest reports a backlog, so it does not report ready.
- **Waiting inputs take up room.** The server hands out at most 1,000 unfinished inputs unless `max_ack_pending` says
  otherwise. When 1,000 are waiting, other inputs wait too. In an outage that helps: the rest keep their three
  deliveries. But about 29 failing inputs a second for damaged entities would hold up healthy ones.
- **More inputs are applied late.** A newer input of the same entity can be applied while an older one waits. The README's
  "Inputs applied late" lists the few cases where that ends differently.

## What does not change

Inputs sent back while graph-ingest stops still return at once. Damaged messages are still dropped at once. The rule
processor keeps its own wait of 5 seconds between three deliveries.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Wait 5 seconds, then 30** (recommended). A brief fault costs 5 seconds, and a server restart or a new storage leader
  has 35 seconds. The other option is 30 seconds each time: it covers 60 seconds, but every brief fault delays its
  input by 30.
- **Keep three deliveries by default** (recommended). An operator who needs more raises `max_deliver`. The other option
  is a larger default for graph-ingest alone, for example five (95 seconds). Inputs that can never succeed would then
  hold their room almost three times as long.
- **The two waits are fixed, not settings** (recommended). `max_deliver` already sets how long an outage may last, and
  settings can be added after beta without a break. The other option adds two port settings now.

## Impact

`processor/graph-ingest`, its README and tests; `docs/contract.md`; the graph-ingest ledger row.
