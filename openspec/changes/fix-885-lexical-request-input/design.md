# Design: fix-885-lexical-request-input

Issue #885. Base `5a6147e7`; every `file:line` is at that commit. D2 follows the judge's ruling on the first version
(<https://github.com/C360Studio/semengine/pull/1024#issuecomment-7769383720>).

## Context

- **What graph-lexical declares.** Only its `ENTITY_STATES` watch: `DefaultConfig`
  (`processor/graph-lexical/config.go:88-95`), and `Validate` passes `follower.CheckInputs` a nil admit function
  (`:53`), so a configuration cannot declare more. The watch may have any name.
- **What the check reads.** `requestConflictFindings` (`composition/analyze.go:252-270`) reads declared `nats-request`
  inputs against `graph.QueryVerbs()`, whose `search` row names `graph-lexical` as responder
  (`graph/query_verbs.go:113`). Its finding is an error (`composition/findings.go:78-91`).
- **One derivation of the ports.** `DeclarePorts` and `CreateGraphLexical` both take their inputs from `resolveConfig`
  (`processor/graph-lexical/component.go:76-94`). Admission refuses a component whose two answers differ
  (`component/registry.go`, "port declaration parity").
- **Ports a component adds itself.** graph-index resolves its configured input and then adds its fixed outputs
  (`ownedOutputs`, `processor/graph-index/component.go:124-132`); graph-clustering and graph-embedding do the same.
- **Port names.** A configuration with two ports of one name in a lane is refused when it is decoded
  (`component/ports.go:146-149`). A port added after decoding does not pass that check.
- **Consumers**, read through the GitHub API; neither was run. semsource sets `text_suffixes` alone
  (`cmd/semsource/run.go:924-933` at `b387cb23`). boxbotix/bbops registers the component
  (`internal/host/config.go:115`) and gives it a `ports` block holding only the watch (`configs/bbops.json:189` at
  `dd29fcf27aadacd874cdd54834bf50be8fc42070`).
- **Who else reads a declared request input.** The message logger, when `monitor_subjects` holds `"*"`, subscribes to it
  (`service/message_logger.go:369`), as it does graph-query's. It is off unless configured.

## Goals / Non-Goals

Goals: a second instance is refused at boot whatever its `ports` block says, and every configuration of one instance
that is accepted today stays accepted. Non-goals: the composition check itself (#911, #886); who declares a follower's
`ENTITY_STATES` watch (#889); how the spatial and temporal indexes declare their request inputs; any change to the
search verb, its request or its reply.

## Decisions

**D1. Declare the verb family as an input (recommended).** A required `nats-request` input on `graph.lexical.query.*`,
interface `graph.lexical` v1. The existing error follows. Blast radius: one component's declaration. Forecloses
nothing. Alternative: a rule in `composition` that refuses two instances of a factory owning a readiness key. That is a
new mechanism for a case the present one covers, and it lands in code #911 and #886 are to change.

**D2. The component adds the input itself (recommended).** `resolveConfig` checks and resolves the configured inputs as
today, then adds the search input after them, once. `Config`, `DefaultConfig`, `ApplyDefaults` and `Validate` do not
change, so the operator's `ports` block is still used as written and never merged with the defaults. A configuration
that lists the request itself is refused as today, naming the port. Adopter seam: a product does nothing.

- *Name.* `lexical_queries`. The watch may already carry that name, and such a configuration boots today, so the added
  input is then named `graph_lexical_queries`. A configuration has exactly one input, so one other name is enough.
- *Alternative.* Require the input in every `ports` block, as the spatial and temporal indexes do. It stops a working
  bbops configuration, and the README's own example, from booting, over a setting with one legal value; the defect
  needs no such break. It also needs a third copy of their check. Neither they nor any shared helper is touched here.

**Measured.** A prototype of D1 and D2 was run with Go's `-overlay`, through `DeclarePorts`, construction and the
composition check:

| graph-lexical configuration | One instance, today and after | Two instances today | Two instances after |
| --- | --- | --- | --- |
| no `ports` | accepted | accepted | refused, on the second |
| watch only (README, bbops) | accepted | accepted | refused, on the second |
| watch named `my_feed` | accepted | accepted | refused, on the second |
| watch named `lexical_queries` | accepted | accepted | refused, on the second |
| watch and `lexical_queries` listed | refused | refused | refused |

The unit tests of `processor/graph-lexical`, `composition`, `service` and the contract guards pass on it.

## Tests

Named examples suffice: the table above is every kind of input list `Validate` accepts, and the added port is a constant.

- `composition`: two instances give one error on the second and one gives none, for no `ports` and for watch-only.
- `processor/graph-lexical`: each accepted list in the table gives, from `DeclarePorts` and from the built component,
  the watch under its configured name and exactly one search input, with unique names. The expected port is written
  out in the test, not read from the package. A listed request is refused by both.

## Risks / Trade-offs

- The composition catalog shows `lexical_queries` among the component's ports. Someone who copies it into a
  configuration is refused; the README says the component adds it.
- The extra composition warning (`orphaned_port`, `optional_api_unused`) appears for each instance whose search no
  component in the configuration declares it calls, as for graph-query today.
