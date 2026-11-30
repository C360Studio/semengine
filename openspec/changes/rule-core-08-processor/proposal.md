# Proposal: rule-core-08-processor

Approved-by:

Track: `design`. Split plan PR 8. Adds `rule-processor`; changes `rule-state` and `rule-firing`. Closes #787.

## Why

Rules load and fire in tests, but nothing a product can register runs them. The SemStreams processor carries its own
start-and-stop machinery, four configuration keys nothing reads, a metrics singleton on the global registry, and a
start that carries on without its state bucket. Two rule packs on one NATS server share one store of rule state.

## What changes

- One registration call for the rule processor, taking a product's action types and its lifecycle manager.
- Strict configuration: an unknown key is refused by name, the four unused keys included.
- Every rule is read and checked when the processor is built; a refused rule stops the boot.
- On start, the processor creates its state bucket as one only it may write, and builds the action runner once.
- Metrics on the registry it is given; a status page that shows how many rules are loaded.
- Nothing reads messages or watches entities yet. That comes in the next two changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A judge reads the design before any code**, as your ruling of 2026-11-29 on #9 allows.
- **One change, reviewed in three parts (recommended).** Counted by what it actually ports, it is well under the size
  guide. The other way splits it in two, with one part that cannot start.
- **Until inputs exist, a rule that could fire is refused (recommended).** Until messages arrive in the next change,
  and entities in the one after, an enabled rule stops the boot, naming the rule, as scheduled rules already do. So
  does a declared input. Disabled rules load and are checked. The other way loads them and they silently never fire.
- **The proof that stopping finishes in-flight messages moves wholly to the message change (recommended).** There is
  nothing to finish yet. The other way builds a test-only input.
- **The lifecycle manager and a product's action types arrive at registration (recommended).** semboids and semteams
  must create their lifecycle manager before registering. If they don't, any lifecycle rule stops the boot, named. The
  other way adds a setter after construction.
- **Unused and not-yet-supported settings are refused by name (recommended).** None of the four unused keys is set by
  either product. semteams' entity-watch setting is refused until entity watching lands.
- **Disabled rules are kept but never evaluated (recommended).** Evaluating one would run its exit actions.
- **The rule-state bucket becomes the rule engine's own (recommended).** It never expires, and no rule's key-value
  action can overwrite it. Because of your earlier ruling on such buckets, a save that finds the record changed since
  it was read is refused and reported, never overwritten. The other ways leave rules able to rewrite their own caps,
  or ask you to waive that ruling here.
- **Each rule pack keeps its own records (recommended).** Two packs on one server with the same rule ID no longer
  share cooldowns or caps. The other way keeps one shared store and documents the risk.
- **The capped-action statement is declared by the framework, not by each program (recommended).** It sits beside the
  lifecycle statements and is always declared. The earlier plan had registration declare it.
- **Metrics count per pack where a count would otherwise mix packs (recommended).** Published messages are counted
  by kind, not by subject, so a subject built from data cannot grow the series without bound. The old per-rule
  metrics map, which nothing reads, goes.
- **No exported constructor, settings type or status type, and no deployment-identity check (recommended).** Nothing
  in the engine mints identities any more.

## Impact

`processor/rule`, `graph` (one bucket name), `graph/kvcatalog`, `vocabulary`, the ledger, the rule docs, the service
docs. About 2,490 SemStreams lines. semboids and semteams change how they register; semboids also needs the live
rule-control methods, which arrive in the hot-reload change, not the message change.
