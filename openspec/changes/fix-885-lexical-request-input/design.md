# Design: fix-885-lexical-request-input

Issue #885. Base `5a6147e7`; every `file:line` is at that commit.

## Context

- **What graph-lexical declares.** Only its `ENTITY_STATES` watch: `DefaultConfig` (`processor/graph-lexical/config.go:88-95`),
  and `Validate` passes `follower.CheckInputs` a nil admit function (`:53`), so a configuration cannot declare more.
- **What the check reads.** `requestConflictFindings` (`composition/analyze.go:252-270`) reads declared `nats-request`
  inputs against `graph.QueryVerbs()`, whose `search` row names `graph-lexical` as responder
  (`graph/query_verbs.go:113`). Its finding is an error (`composition/findings.go:78-91`).
- **The pattern to follow.** graph-index-spatial and graph-index-temporal declare a required input on their verb family
  and refuse a configuration without it: `queriesPort` and `checkInputs`
  (`processor/graph-index-spatial/config.go:24-37`, `:62-89`; the same in `processor/graph-index-temporal/config.go`),
  proved by `TestTwoSpatialInstancesRefused` and `TestTwoTemporalInstancesRefused` in `composition`. The issue comment
  about #901 holds at this base.
- **Measured.** A prototype of D1 and D2 was run over the tree with Go's `-overlay` on a configuration of graph-ingest,
  graph-index, graph-query and graph-lexical:

  | Configuration | Today | Prototype |
  | --- | --- | --- |
  | one graph-lexical, no ports | warnings only | the same, plus `orphaned_port` (`optional_api_unused`) on `lexical_queries` |
  | two graph-lexical | warnings only, no finding on either | one `request_subject_conflict` error, on the second |
  | one graph-lexical, the README's ports block | accepted | refused, naming `lexical_queries` |

  The unit tests of `processor/graph-lexical`, `composition`, `service` and the contract guards pass on the prototype.
- **Who else reads a declared request input.** The message logger, when `monitor_subjects` holds `"*"`, subscribes to it
  (`service/message_logger.go:369`), as it does graph-query's. It is off unless configured.
- **Consumers.** Read at their `main` by GitHub code search for `graph-lexical`: only semsource runs it, with
  `text_suffixes` alone (`cmd/semsource/run.go:924-933` at `b387cb23`).

## Goals / Non-Goals

Goals: a second instance is refused at boot, and no accepted configuration can hide the responder. Non-goals: the
composition check itself (#911, #886), how a follower's inputs are declared (#889), and any change to the search verb,
its request or its reply.

## Decisions

**D1. Declare the verb family as an input (recommended).** `lexical_queries`, required, `nats-request` on
`graph.lexical.query.*`, interface `graph.lexical` v1, added to `DefaultConfig`. The existing error follows. Blast
radius: one component's declaration. Forecloses nothing. Alternative: a rule in `composition` that refuses two
instances of a factory owning a readiness key. That is a new mechanism for a case the present one covers, and it lands
in code #911 and #886 are to change.

**D2. `Validate` requires exactly that input (recommended).** `follower.CheckInputs` gets an admit function for it;
missing, changed (not required, another subject or interface, retries, a timeout other than the default) or listed
twice is refused as invalid configuration naming the port. The description and the external statement stay the
operator's. Adopter seam: a product with no `ports` block does nothing; one with a block adds the input or deletes the
block, and the boot error says which input. Alternative: append the input when it is absent. No configuration breaks,
but a `ports` block is documented as "used as written, never merged with the defaults" (`config.go:80-81`), and
graph-lexical would then differ from its two siblings.

**D3. Keep the check local (recommended).** `queriesPort` and `checkInputs` are written in graph-lexical as the spatial
and temporal indexes write them. Alternative: one exported helper in `graph/follower` taking the wanted port, with all
three components moved onto it. It is the better end state if operators keep listing these inputs, but #889 decides
that within this milestone and would reshape the helper; it also edits two components outside #885. Adoption list if the
inputs stay after #889: the two sites above, `processor/graph-lexical/config.go`, and graph-query's own form of it
(`processor/graph-query/config.go:78-99`). The handoff names this for whoever rules #889.

## Tests

Named examples suffice: the input is one port compared with one constant, with no order or history.

- `composition`: two instances give one error on the second, and one instance gives none.
- `processor/graph-lexical`: the default declares the input; each wrong form of D2 is refused by construction and by
  `DeclarePorts`. The expected port is written out in the test, not read from the package.

## Risks / Trade-offs

- A `ports` block copied from the README fails at the next upgrade, with an error that states the missing input.
- The extra composition warning appears for every instance, as for graph-query today.
