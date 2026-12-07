# Design: follower-shared-blocks

Issue #874; owner placement 2026-12-06 (milestone `v0.1.0-alpha.13`, order #875 -> #873 -> #874). Base `8c83318a`.

## Context

- **Verb subscribe.** `processor/graph-lexical/query.go:27-51`, `processor/graph-index/query.go:50-74` and
  `processor/graph-embedding/query.go:28-52` are identical but the responder (`diff` after substituting it: empty).
  graph-query's loop (`processor/graph-query/query.go:116-140`) types its map as `queryHandler`; graph-ingest's
  (`processor/graph-ingest/query.go:40-64`) gates each handler on start completion (`component.go:500-512`) and keeps
  another subscription type (`component.go:193`). The proofs read the subjects of the "query handlers registered" line
  (`processor/graph-index/query_integration_test.go:297-302`). A failed Start drains `c.subscriptions`
  (`processor/graph-lexical/component.go:263-284`). The `graph` root may not import NATS (`graph-transport-boundary`,
  "The graph root imports no transport"); `graph/follower` imports `graph` and `natsclient`, and all three adopters
  import it (`go list`).
- **Config decode.** graph-lexical `config.go:128-145`, graph-index `component.go:108-127`, graph-embedding
  `component.go:126-145`. `component` has an unexported `decodeStrict` (`component/port_codec.go:215-227`).
  `SafeUnmarshal` validates before defaults (`component/validation.go:174-221`); `CreateComponent` and `Declare`
  already run `ValidateFactoryConfig` (`component/registry.go:217,287`). Letter case: `internal/keycase.Check`
  (`keycase.go:29`), used by `config/config.go:744` and `service/service_configs.go:143`; it skips embedded structs
  and self-decoding types such as `PortConfig` (`keycase.go:26-28`).
- **Input check.** Exactly one watch: graph-lexical `config.go:73-93`, graph-clustering `config.go:88-108`. Every
  input the watch, any count: graph-index `config.go:43-57`. One watch plus store reads, duplicates admitted:
  graph-embedding `config.go:78-107`. Default `entity_watch`: graph-lexical `config.go:121`, graph-index `:135`,
  graph-embedding `:138`.
- **Startup wait.** Defaults 30 and 500 in five places (graph-lexical `config.go:103-108`, graph-index `:117-122`,
  graph-embedding `:121-126`, graph-clustering `:134-139`, `processor/rule/config.go:70-71`); `follower.Config` zero
  means 10 × 500 ms (`graph/follower/follower.go:85-88`, `internal/resource/watcher.go:66-85`), which no production
  caller uses (five `follower.Open` callers, each passing 30/500). resource turns a negative into 10, so graph-index
  and graph-embedding, which do not refuse one, wait 10 attempts. The schema generator skips an embedded struct
  (`component/schema_tags.go:384-392`).
- **Request decode.** graph-lexical `query.go:137-153` = graph-embedding `query.go:220-232` (`diff`: empty).
  graph-index decodes six verbs leniently (`query.go:134,269,315,480,511,649`); graph-query forwards request bytes
  unchanged (`processor/graph-query/query.go:142-144`).
- **Overlap.** #879 (#875, claim only) rewrites graph-index `config.go:59-100,137-142`, `component.go:150-158` and
  graph-embedding `config.go:54-59`; #880 (#873, proposal) rewrites `component/README.md:44-125` naming graph-lexical
  the reference follower with verbs. #109 stays (closed by #870).

## Goals / Non-Goals

Goals: one shared piece per block, adopted by graph-lexical, graph-index and graph-embedding with their observable
behaviour unchanged except the three refusals the proposal lists. Non-goals: lifecycle; the other seven components;
graph-index's and graph-ingest's lenient request decodes; keys inside `ports` in another letter case.

## Decisions

**D1. Verb serving.** **(follower, recommended)** `follower.ServeQueries(ctx, client, logger, responder, handlers)
([]*natsclient.Subscription, error)`: refuses a declared verb with no handler, naming verb and subject, before any
subscribe; subscribes the rest in table order; logs the one "query handlers registered" line with the subjects; on a
subscribe failure returns every subscription made with the error. About 35 lines in, 60 out. **(new package
`graph/queryserve`)** a neutral home graph-query could share: a package, map row and README for one function.
**(natsclient)** the transport learns graph's verb table, against natsclient's pass-through rule. **(nothing)** #869
and #870 add copies six and seven. Seam: pass the responder and handler map; write
`c.subscriptions, err = follower.ServeQueries(...)`. Doing nothing on the subscribe-failure path, by returning before
storing, leaves subscriptions cleanup never drains: found by review only (Open Question 1). The implementation keeps
the partial-success handles on a subscribe failure, proven by its own test (task 2.4).

**D2. Config decode.** **(DecodeConfig, recommended)** `component.DecodeConfig(raw, target) error` reuses
`decodeStrict` and the existing `keycase.Check` traversal. It refuses case-only field matches on the ordinary struct
fields, pointers and map values that traversal checks. It does not add case checking within slices or arrays, promoted
embedded fields, or custom-decoded representations, including keys inside `ports`; those keep their existing decoder
behaviour. Unknown-field and type refusals follow `decodeStrict` and any custom decoder; a nil or non-pointer target
is refused; all refusals are invalid class; empty `raw` leaves the target. It performs neither the factory security
check (the registry ran it) nor value validation (the caller runs `Validate` after defaults); keycase and the decoder
are not extended. **(without letter case)** smaller,
keeps `"Workers"` accepted. **(change SafeUnmarshal)** reorders rule's and websocket's decode. **(nothing)** eight
copies stay. Seam: decode, apply defaults, validate. A copied `json.Decoder` still decodes strictly but misses case.

**D3. Follower input.** **(shared check, operator-listed, recommended)** `follower.InputPort()` returns `entity_watch`,
a kv-watch of every `ENTITY_STATES` key; `follower.CheckInputs(definitions, admit)` requires exactly one such watch,
under any name, and refuses any other input `admit` does not accept (nil admits none), invalid class, naming the port.
graph-index and graph-embedding then refuse a second watch, which advertises a feed nothing reads. **(predicate only)**
`follower.IsInput(port) bool`: no behaviour change; each component keeps its count and message. **(code-declared)**
`DeclarePorts` returns the watch whatever `ports.inputs` says, as #875 rules for written buckets. #875 ruled writes
only, and what an owner does with a configuration that still spells a code-declared port is #879's open question; this
option follows that answer. Consistency with #875: (shared check) reads inputs only, never outputs, and `InputPort` is
a code-built definition as #879's outputs will be. Seam: one call in `Validate`, one in `DefaultConfig`.

**D4. Startup wait.** **(follower owns the default, recommended)** a zero `StartupAttempts` means 30 and a zero
`StartupInterval` 500 ms; `Open` refuses a negative one, invalid, before waiting. Adopters drop their default lines and
keep their two field declarations. **(embedded `follower.Startup`)** one line per component, but the schema generator
and `keycase` must learn embedded fields, which reaches the configuration file and service checks. **(exported
constants)** callers still compute the default. **(nothing)** five default blocks stay. Seam: declare two fields and
pass them through; zero gets the right wait.

**D5. Request decode.** **(shared, two adopters, recommended)** `graph.DecodeQueryRequest(data, req) error`, class
invalid, code `invalid_request`, message "invalid request: ..."; graph-lexical and graph-embedding adopt it unchanged.
graph-index's six and graph-ingest's four lenient decodes are filed: strict decoding refuses fields callers may send
today through graph-query's forward. **(filed entirely)** #869 and #870 copy a fifth and sixth decoder. **(fix
graph-index here)** a wire change with no measurement of what callers send.

**D6. Adopters.** **(the three, recommended)** as the issue names. The rest go in one tracking issue: graph-clustering,
rule, graph-query, graph-ingest, graph-gateway, objectstore. **(all)** about four times the diff, mostly optional.

## Risks / Trade-offs

- graph-index and graph-embedding config files conflict with #879; this branch merges `main` after #879 and re-reads.
- A consumer configuration with two `ENTITY_STATES` watches, or a negative startup value, fails after upgrade
  (sister repositories not read). An external `follower.Open` with zero now waits 15 s, not 5 s.
- A key in another letter case inside a slice or array, a promoted embedded field or a custom-decoded value (`ports`
  included) stays accepted (`keycase.go:26-28`): a declared limit of D2, stated in the doc comment and README.

## Migration Plan

No stored state. Operators correct a key's letter case, drop a duplicate watch input, or a negative startup value.

## Open Questions

1. `ServeQueries` returns the subscriptions, or appends to a caller's slice through a pointer so the store is
   unavoidable. Recommended: return them, with the one-line form in the doc comment and the three adopters.
2. Should reads follow #875 (D3 code-declared)? **Decided** (hold-my-beer judge, 2026-12-06, PR #881 comment
   7465920233): keep operator-listed follower inputs checked by `CheckInputs` in this change. After #879 settles how a
   configuration that still lists a code-declared port is handled, file the code-declared follower-input question as
   its own issue, linked from this PR without a closing keyword (task 4.2). Filing authorizes no implementation and does
   not widen the milestone.
3. Should `SafeUnmarshal` reuse `DecodeConfig`, adding the letter-case check to rule and websocket? Recommended: no;
   rule has its own and websocket's change is unasked.
