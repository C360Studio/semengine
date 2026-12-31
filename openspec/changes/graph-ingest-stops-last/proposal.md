# Proposal: graph-ingest-stops-last

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:a9eb611ae7bd

Track: `quick`: it changes one Requirement of one capability and adds none. Closes #1210. Milestone `v0.1.0-beta.3`.
No gate file changes.

## Why

A program stops its components one at a time, in reverse order of their instance names. A rule pack whose name sorts
before `graph-ingest`, such as `alerts`, is therefore stopped after it. The pack still evaluates the entity updates it
has queued, but nothing answers its graph writes any more. Each write fails, the firing is recorded as done, and nothing
runs it again.

Reproduced on `main` in 5 of 5 runs of the nine graph components and one such pack, stopped with SIGTERM right after
3,000 matching entities were published: 867 to 872 entities still had no statement after the next start.

## What changes

graph-ingest stops after every other component except those that provide stores, whatever the instances are called. A
pack then finishes what it has queued while graph-ingest still answers, and reads the rest at the next start.

With a prototype, the same test lost nothing in 9 of 9 runs, and the stop took 0.25 to 0.27 s instead of 0.34 s. The
fix is one more group in the order the component manager already keeps.

## Who notices

- Configuration, stored records, wire format, exported Go API and metrics stay the same. Nothing is added to them.
- Start is unchanged: these components start at the same time, whatever their place in the order.
- **The components that stopped after graph-ingest now stop before it:** graph-index and its spatial and temporal forms,
  graph-embedding, graph-clustering, graph-gateway, and a product's own whose name sorts there, such as semteams'
  `agentic-tools`. Their order among themselves stays. graph-query, graph-lexical and the packs of semteams and
  semmachina already stop before it.
- Entities stored after such a component has stopped are read at its next start, which reads the whole store anyway. A
  pack named like `alerts` sees only an entity's last state from that short time, as other packs do today.
- **A component that is slow to stop now takes its time from graph-ingest's**, if its name sorts before it. When the
  time given to the stop runs out, graph-ingest sends the inputs it has queued back untried, as it does today behind a
  slow component whose name sorts after it. The broker delivers them again, up to the port's limit of 3 deliveries.

## Still lost, as today

- A write still queued when the time given to the stop runs out.
- A write that fails because graph-ingest is a program of its own and is stopped first: #1211.
- A graph request that a component providing a store sends while it stops. objectstore, the only one in this repository,
  sends none.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **graph-ingest moves behind all components, not only behind rule packs** (recommended). Any component can write the
  graph through it, and one rule is easier to state. The other option moves only the rule packs in front of it. It
  leaves the other components where they are, and leaves a product's own graph writes at a stop open to the same loss.

## Impact

`service/component_manager.go`, tests in `service` and `internal/smoke`, `service/README.md`, `service/doc.go`,
`component/README.md` and the `service` ledger row. #1229 (natsclient) shares only the ledger, in another row. #1233
(#1211) shares no file now and plans another ledger row. The merge order is free.
