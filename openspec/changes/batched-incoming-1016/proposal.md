# Proposal: batched-incoming-1016

Approved-by:

Track: `design`. Adds spec requirements to four capabilities: `fusion`, `graph-index`, `graph-query`,
`transport-client`. Closes #1016. Milestone `v0.1.0-alpha.21`. Breaks consumers of `fusion.RetrievalClient`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An impact question reads each level of the graph in one lookup instead of one lookup per entity** (D1). On a store
  the size of SemSource's, reading 200 entities drops from 5.0 s to 0.22 s. The time still grows with the store. The
  other choice is a lookup whose time does not grow with the store, about 0.05 s for the same 200, and which would
  break no consumer. It is only right if deleted rows leave nothing behind in the store, so it means changing how rows
  are deleted and cleaning existing stores first, and a mistake there shows removed links as live. It can still come
  later without another break.
- **SemSource's build stops until it changes its two filters** (D2). The one existing way to read links now takes a
  list of entities. Every program that wraps or supplies that read fails to compile at the exact lines to change, and
  its filter then covers the lookup for a whole level. The other choices add a second way to read links: SemSource
  would build cleanly and show links its filters are there to hide, or would build cleanly and stay slow.
- **The two existing request types accept a list of entities** (D3). Requests for one entity work as before. The other
  choice adds two new request types.
- **When a lookup for a whole level fails, it is tried again in halves** (D4). One entity with too many links to
  answer then costs only its own links, as today. When everything is failing, this can send up to twice as many
  requests as today. The other choice drops the whole level from the count and marks the answer as partial.

## Why

SemSource's impact question takes about 7 s on a 66,000-entity graph (C360Studio/semsource#730). The walk reads
incoming edges one entity at a time, and each read costs more as the index grows. SemSource is waiting on this, and
alpha.21 is the last release meant to break consumers.

## What Changes

- `fusion.RetrievalClient.Neighbors` takes a list of IDs and returns edges by ID; the impact walk calls it once per
  level.
- `graph.query.relationships` (incoming) and `graph.index.query.incoming` accept `entity_ids`, up to 256, served by one
  listing. Each incoming row now also names the entity it points at.
- `KVStore.KeysByFilter` accepts several filters.
- `pkg/fusion/MIGRATION.md` and the upgrade notes say what a consumer changes.

## Non-goals

Other walks that read one entity at a time (`design.md`, Who else could use it); the walk's one entity read per
affected node; leaving stale entities out of the count (#899); prefix paging (#1017).

## Impact

`pkg/fusion`, `pkg/fusion/fusionnats`, `graph`, `processor/graph-index`, `processor/graph-query`, `natsclient`.
SemSource must change four places before it can take this release (`design.md`, What SemSource changes). SemTeams and
SemMachina need no change. No stored data changes. No gate file is touched.
