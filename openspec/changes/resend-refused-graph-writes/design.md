# Design: resend-refused-graph-writes

Issue #1211. Base `2d249375`; every `file:line` is at that commit. Measurements: `notes/evidence.md`.

## Context

- **A failed action counts as done** (`processor/rule/fire.go:236-238`). The record is saved with the firing in it, and
  a rule that attempted an action is never evaluated again for that update (`processor/rule/entity_input.go:497-516`).
- **How graph-ingest goes away and comes back.** `Stop` ends its inputs, then drains its request subscriptions, which
  answers what they hold (`processor/graph-ingest/component.go:550-576`). From then on a request finds no responder. At
  its next start it takes inputs first, then subscribes, then sets `startCompleted` (`:465-486`); until that it refuses
  each request as transient with no code (`:497-509`).
- **What the mutation client proves.** `graphmutation.TransportUnavailable`: not connected, or no responder
  (`internal/graphmutation/client.go:168-172`). A timeout or an unreadable reply is commit-unknown (`:173`).
- **Who sends a rule's requests.** The processor's own triple writer (`processor/rule/processor.go:391-397`), the
  predicate reconciler the composition gives it (`:398-400`) and the product's lifecycle manager (`:401-403`). Each
  operation reads the entity and then makes one write, except an add, which only writes.
- **A lookup can lose a firing too.** With a lifecycle manager, an entity rule's evaluation reads graph-ingest before
  it matches (`evaluation.go:189-193`). "No responders" is not classified transient, so the evaluation is counted
  `invalid` and not tried again (`entity_input.go:561-573`; read, not run).
- **Lanes.** A pack runs its work on 8 lanes of 64 places (`delivery.go:25-28`). A message waits under its heartbeat,
  so a slow action neither gets it delivered again nor acknowledged early
  (`input.go:295-323`, `natsclient/delivery_settlement.go:368-382`).
- **Open pull requests.** #1229 changes `natsclient` and the ledger, #1234 the stop order (#1210) and `internal/smoke`.
  Only the ledger is shared; any merge order works.

## Goals / Non-Goals

Goals: the issue's *Done when*, for both cases. Non-goals: a write lost when the rules' program stops (#1210); sending
again a write that may have arrived; a product action that writes the graph over a connection of its own.

## Decisions

- **D1. What runs again: the one refused request.** Options:

  | | Repeats an earlier action | Rule kinds covered | Size |
  | --- | --- | --- | --- |
  | **a. The request waits in place** (recommended) | no | all | one new file, three wrappers |
  | b. The failure does not count as an attempt, so the existing retries evaluate the rule again | yes, unless the write is first in its list | entity and message rules; a cron tick is lost | small |
  | c. Save which actions of a list are done and resume it later | no | all | a new stored record and a driver |

  b fails the issue's own case. c changes a stored record, which the issue rules out. a keeps a list's order and its
  firing-cap counts, as the action is still in its one run.
- **D2. What proves that graph-ingest did nothing.** No responder; `ErrNotConnected`, which `natsclient` returns only
  before it sends; and the refusal before `startCompleted`. That refusal is the only transient one with no code. The
  exact reader and the mutation client, which read the reply, mark it with `errs.ErrNotStarted`, so nothing else
  that is transient is taken for it. A first prototype took any uncoded transient error, and it held a failing
  lifecycle lookup for 15 s.
  The proof must not rest on each handler remembering its code. So the one wrapper every mutation passes
  (`processor/graph-ingest/canonical_mutations.go:37-69`) gives code `internal` to any transient error without one. The
  "not started" check sits outside it (`component.go:503-507`), so only that refusal can leave without a code.
- **D2a. The typed client's reading stays.** `projection.ClassifyMutationError` calls a refusal with no known code
  commit-unknown (`pkg/projection/mutation_client.go:496-508`). That stays, as changing it would change what an exported
  function returns. It is cautious, not false: the client says what it can prove, and the mark proves more. The specs
  state the exception: a commit-unknown error that carries the mark is sent again. It can be met only when graph-ingest
  stops and starts between an operation's read and its write. The alternative, reporting it as not committed, is
  cleaner and is a later, owner-ruled change.
- **D3. Where.** Around the triple writer, the reconciler, the engine's own lifecycle actions and its lifecycle lookup.
  The whole operation is repeated, its read included, so the revision it writes at is always fresh. The engine's three
  make at most one graph write in a call (`triple_writer.go:107-137`, `pkg/projection/mutation_client.go:168-196`,
  `pkg/lifecycle/manager.go:542-660`). A product can supply the other two, so `rule.LifecycleManager`,
  `projection.PredicateReconciler` and `SetPredicateReconciler` say that a call can be made again and that repeating it
  must be safe: one write, or writes that end in the same state when made again. "At most one write" would be too
  narrow: semmachina's reconciler writes the group and then clears other sources' statements of it, one request each.
  Repeating it is safe, as it gets no revision from the engine, reads again, writes the same statement and clears what
  is left. The engine already repeats this call after a revision mismatch (`outputs.go:120-145`).
  `ExecutionContext.Lifecycle` stays the product's own manager (`evaluation.go:183`), so a product action that asks for
  its type still finds it, and a call it makes there does not wait.
- **D4. The limit** is `graphIngestWait`, the start's: 15 s, or `startup_attempts` × `startup_interval_ms`. It runs from
  the outage's first refusal, for all requests of the pack together. After it each request is sent once, until
  graph-ingest replies to one, with a refusal such as "entity not found" too: a pack that writes seldom would otherwise
  stay past the limit and lose the next outage's writes at once. A refusal made in this process is no reply. A start
  that waited in vain counts as an outage past its limit. A request is sent again every 100 ms, the start's own
  interval. Alternative: no limit. It loses nothing while the rules run, and holds every lane, so also
  rules that only publish, for the whole outage.
- **D5. Stop.** The wait ends once the processor stops taking input, so `Stop` never waits for graph-ingest, and once
  the context of the work ends, as when a delivery's heartbeat fails. The write then fails as today. Work that was
  already accepted and runs during a stop does not wait either.
- **D6. What is said.** One Warn when an outage begins to hold requests, one when the limit has passed. Each write that
  is then lost keeps its Error line and its count in `semengine_rule_action_failures_total`. No new metric.

### What could go wrong

- **A write applied twice.** Only a request that was certainly not carried out is sent again.
- **A stale value.** The value is fixed when the rule fires; only the revision is read again. For one entity the lane
  keeps the order. Rules that write one named subject from different entities can land up to eight waiting writes in
  any order after an outage.
- **A held lane.** At most the limit for each outage.
- **A core NATS input.** Its messages wait in the client's buffer, 500,000 messages or 64 MiB for a subscription, and
  nats.go drops what comes after (v1.56.0, `nats.go:6117-6119`, `:4143-4145`; read, not probed). `natsclient` logs the
  drop (`client.go:1950-1955`); the rule processor counts nothing. Today such a pack loses the graph writes and still
  evaluates every message.
- **`max_live_deliveries` set low.** A held lane lets deliveries reach it, and the processor then stops taking input
  until it is restarted (`input.go:259-292`). The default, twice `max_ack_pending`, cannot be reached.
- **Restart loops.** A graph-ingest that takes one write and goes away again starts a new limit.

## Risks / Trade-offs

- **Is 15 s enough?** Measured: 0.14 to 0.47 s from the stop to the first answer over 22,002 entities (26 and 90 MB),
  0.64 s over 100,000 and 1.9 s over 300,000 (361 MB). The time follows the bytes stored, so by these numbers 15 s is
  reached near 3 GB. The start of the process and a slower disk come on top.
- An older graph-ingest beside newer rules lacks the wrapper's guarantee; semteams, semmachina and semboids each run
  both in one program.
- The owner's rule that `natsclient` never retries a mutation stands (`natsclient/errors.go:225-228`): the component
  decides here, on proof.

## Migration Plan

None. The release note names the wait and what is still lost.

## Open Questions

None beyond the two decisions in `proposal.md`.
