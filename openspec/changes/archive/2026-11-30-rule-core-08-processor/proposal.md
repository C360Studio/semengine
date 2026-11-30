# Proposal: rule-core-08-processor

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:8b52d4ebf918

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
- Metrics on the given registry and a status page. Nothing reads messages or watches entities yet; that comes next.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A judge reads the design before any code**, as your ruling of 2026-11-29 on #9 allows.
- **One change in three review parts (recommended).** Counted by what it ports, it is under the size guide. The other
  way splits it in two, one part unable to start.
- **Until inputs exist, a rule that could fire is refused (recommended).** Until messages arrive in the next change and
  entities in the one after, an enabled rule or a declared input stops the boot, named, as scheduled rules already do.
  Disabled rules load and are checked. The other way loads enabled rules that silently never fire.
- **Three things promised here move to the changes that bring inputs (recommended; follows the last one).** The
  proof that stopping finishes in-flight messages, semteams' six tests that ran actions and evaluations directly, and a
  metric for messages a rule cannot read all need an input. The other way builds a test-only input.
- **The lifecycle manager and a product's action types arrive at registration (recommended).** semboids and semteams
  create the manager before registering; if they don't, any rule with a lifecycle action stops the boot, named. The
  other way is a setter after construction.
- **Unused and not-yet-supported settings are refused by name (recommended).** Neither product sets the four unused
  keys; semteams' entity-watch setting is refused until entity watching lands.
- **Disabled rules are kept but never evaluated (recommended).** Evaluating one would run its exit actions.
- **The rule-state bucket becomes the rule engine's own (recommended).** It never expires; no rule's key-value action
  can write it. Your ruling on such buckets asks for the shared retry on a read-then-write. A retry would save from a
  newer record the actions never saw, so the record would no longer say what ran; the save writes only if the record is
  unchanged since it was read, else reports it without retrying. The other ways let rules rewrite caps, or waive it.
- **Each rule pack keeps its own records (recommended).** Two packs on one server with one rule ID no longer share
  cooldowns or caps. The other way keeps one shared store and documents the risk.
- **The capped-action statement is declared by the framework (recommended)**, beside the lifecycle statements, not by
  registration as the earlier plan said.
- **Where rule state lives is recorded as notes on two existing decision records, not a new one (recommended).** This
  answers, for rule state, a question the durable-execution record left to its epic. Reclaiming a removed rule's
  records stays open there.
- **Metrics count per pack where packs would mix, and messages by kind, not subject (recommended).** A subject built
  from data cannot grow the series. The per-rule metrics map nothing reads goes.
- **No exported constructor, settings or status type, and no deployment-identity check (recommended).** Nothing in the
  engine mints identities any more.

## Impact

`processor/rule`, `graph` (one bucket name), `graph/kvcatalog`, `vocabulary`, the ledger, the rule docs, the service
docs. About 2,490 SemStreams lines. semboids and semteams change how they register; semboids also needs the live
rule-control methods, which arrive in the hot-reload change, not the message change.
