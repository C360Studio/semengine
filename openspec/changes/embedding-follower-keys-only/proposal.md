# Proposal: embedding-follower-keys-only

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:6312a4905d7a

Track: `design`: one Requirement is added to `graph-embedding`. Packages: `processor/graph-embedding`, and
`docs/boot.md`. Closes #750. Design: `design.md`; readers and measurements: `inventory.md`. No gate file changes.

## Why

A program that follows a whole NATS bucket can be sent the stored entries faster than it uses them. nats.go queues up to
64 MiB for one watch, then drops messages, logs `nats: slow consumer, messages dropped` as an error, and fetches them
again. No loss was found, but an operator cannot tell the line from data loss.

graph-index was fixed in PR #772: its watch asks for keys only. graph-embedding is sent every entity's full value, uses
only its length, and reads the entity again. SemSource's large seeds logged the line 16 and 49 times, all from
graph-embedding (#1098). Measured here with 20,000 entities (181 MB) and every reader running:

| graph-embedding's watch of the entities | Today | Keys only |
| --- | --- | --- |
| first seed | 67 MB queued, 2,387 messages dropped | 1 MB, none dropped |
| restart over the full store | 33 MB queued, none dropped | 1 MB, none dropped |

So the drops come in the first seed. On a restart this machine used half the limit; a slower one has less room.

## What changes

- graph-embedding's watch of the entities asks for keys only, through the option graph-index already uses.
- `docs/boot.md` names every reader that replays a whole bucket at boot, and says how to work out the NATS server's
  `max_pending` from their number. The advised value stays 512 MiB.

## What this covers of #1098

- **Covered:** graph-embedding's watch of the entities.
- **Left:** the embedding Worker's watch of `EMBEDDING_INDEX`, which dropped about 17,000 and 19,000 messages in the two
  seeds here, so a large seed still logs the line until #1098; and the line naming no stream or consumer.

The same cure fits the Worker, as a change of its own: the Worker acts on the record it is sent, so reading it later
needs rules for a record that has changed or gone.

## Who notices

- Nothing in configuration, stored records, wire format or the exported Go API changes. No build or file breaks.
- graph-embedding's input count (`DataFlow`) changes meaning, as graph-index's did: see the first decision. The
  component manager's HTTP answer shows it; a graph with many deletes or merged writes shows a lower one.
- At boot, graph-embedding's replay carries keys instead of values. The order of the start, what `Start` waits for and
  when queries are answered stay the same.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **graph-embedding counts one input for each entity it reads** (recommended), with the bytes read. Deletes count none,
  writes merged into one count once, retries count. You chose this for graph-index. The other option keeps one count
  for each delivery, but its bytes would then always be 0.
- **The readers that use the value they are sent stay as they are** (recommended): graph-lexical, graph-clustering and
  the spatial and temporal indexes. None dropped a message in either run, and the largest queue was half the limit.
  Keys only plus a read of each entity would make every restart slower to prevent a line not seen from them.
- **The Worker's watch stays with #1098** (recommended). Doing both here makes a small change wait for a larger one.

Not part of this: graph-index's restart work (#108, #765), and a reader with its own byte limit, refused on #740.
