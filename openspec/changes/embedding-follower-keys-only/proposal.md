# Proposal: embedding-follower-keys-only

Approved-by:

Track: `design`: one Requirement is added to `graph-embedding`. Packages: `processor/graph-embedding`, and
`docs/boot.md`. Closes #750. Design: `design.md`; readers and measurements: `inventory.md`. No gate file changes.

## Why

A program that follows a whole NATS bucket can be sent the stored entries faster than it uses them. nats.go queues up to
64 MiB for one watch, then drops messages, logs `nats: slow consumer, messages dropped` as an error, and fetches them
again. No loss was found, but an operator cannot tell the line from data loss.

graph-index was fixed in PR #772: its watch asks for keys only. Of the readers left, only graph-embedding has been seen
to do it: SemSource's large seeds logged 16 lines (28,467 entities) and 49 (50,833), all from graph-embedding (#1098).
It is sent every entity's full value, uses only its length, and reads the entity again.

## What changes

- graph-embedding's watch of the entities asks for keys only, through the option graph-index already uses.
- `docs/boot.md` names every reader that replays a whole bucket at boot, and says how to work out the NATS server's
  `max_pending` from their number. The advised value stays 512 MiB.
- One restart over a large store with every reader running is measured, before and after, and `docs/boot.md` uses it.

## What this covers of #1098

| Part of #1098 | Here |
| --- | --- |
| graph-embedding's watch of the entities (5 of the 16 lines) | covered |
| the embedding Worker's watch of `EMBEDDING_INDEX` (11 of the 16, inferred there) | **left to #1098** |
| the log line names no stream or consumer | **left to #1098** |

The same cure fits the Worker: keys only, and a read when a lane is free. It is a separate change because the Worker
acts on the record it is sent; reading it later needs rules for a record that has changed or gone.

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
  the spatial and temporal indexes. The first two ran in the reported cases and dropped nothing; the last two were in
  no run that looked. The slowest took in values over four times faster than the rate at which the queue starts to grow.
  The other option, keys only plus a read of each entity, makes every restart slower to prevent a line nobody has seen
  from them. If the measurement shows one of them dropping, work stops and comes back to you.
- **The Worker's watch stays with #1098** (recommended). Doing both here makes a small change wait for a larger one.

## Non-goals

graph-index's restart work (#108, #765), and a reader with its own byte limit, refused on #740.
