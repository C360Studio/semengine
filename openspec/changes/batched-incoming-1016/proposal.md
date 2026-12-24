# Proposal: batched-incoming-1016

Approved-by:

Track: `design`. Adds spec requirements to two capabilities: `transport-client`, `graph-index`. Closes #1016. Milestone
`v0.1.0-alpha.21`. Nothing breaks: no consumer code, request, reply, configuration or stored data changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Reading what points at an entity becomes a lookup instead of a walk through the store** (D1). A 200-entity impact
  question took 3 to 6 s on a store the size of SemSource's and takes under 1 s with a prototype. An entity with more
  than 1,024 links pointing at it is read as today. The other choice is the earlier design, one walk per level of the
  graph: slower, still slowing as the store grows, and it breaks SemSource's build.
- **We write the request ourselves, about 65 lines in `natsclient`, instead of adding Synadia's `orbit.go`** (D2). This
  goes against the standing rule that `natsclient` does not reinvent NATS, so it is yours to make. The reason: when an
  answer is cut short or the account is not allowed to ask, orbit.go's call reports success with some or none of the
  links. A caller would show an entity as unused when it is not. The other choice is orbit.go with checks around it,
  which saves perhaps 30 lines and still leaves one such case open.
- **When the server declines the request, the read is done today's way; when it does not answer, the read fails** (D3).
  A NATS account that forbids this one new request and allows today's gets no answer, so the read fails after 5 s. No
  consumer's NATS configuration restricts accounts today. The other choice, refusing on every decline, would stop
  reads on NATS servers older than 2.11.

## Why

SemSource's impact question takes about 7 s on a 66,000-entity graph (C360Studio/semsource#730). The walk reads
incoming edges one entity at a time, and each read walks the store. The owner accepted this direction on 2026-12-24
"if it's a clean and pragmatic way to improve reads for certain use cases" (#1016).

## What Changes

- `natsclient` gains one method, `KVStore.KeysByPrefixDirect`: the live keys under a prefix, in one request.
- graph-index's `incoming` query calls it in place of `KeysByPrefix`.

## Non-goals

Moving any other reader (`design.md` names those that would gain); a list of entities in one request; the walk's one
entity read per affected node; clearing deleted rows from the index (#1110); #899; #1017.

## Impact

`natsclient`, `processor/graph-index`. No new dependency. A restricted NATS account needs one more permitted subject
(`design.md`, D3). No gate file is touched.
