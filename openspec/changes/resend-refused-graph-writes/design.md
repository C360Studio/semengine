# Design: resend-refused-graph-writes

Issue #1211. Base `1eae65de`; every `file:line` is at that commit. Measurements: `notes/evidence.md`.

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
  so a slow action does not get it delivered again (`input.go:317-345`).
- **Open pull requests.** #1230 changes `processor/rule/input.go`, `docs/operations.md` and the ledger; #1229 changes
  `natsclient` and the ledger. This change touches neither `input.go` nor `natsclient`. The shared documents merge in
  either order.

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
  lifecycle lookup for 15 s. One reply of graph-ingest's append could carry no code after a write, through a fault in
  its own accounting (`processor/graph-ingest/canonical_mutations.go:340-345`); it gets its code, so that the proof
  has no exception.
- **D3. Where.** Around the triple writer, the reconciler and the lifecycle manager, as `Start` hands them to the
  executor. The whole operation is repeated, its read included, so a write is always decided from a fresh read.
- **D4. The limit** is `graphIngestWait`, the start's: 15 s, or `startup_attempts` × `startup_interval_ms`. It runs from
  the outage's first refusal, for all requests of the pack together. After it each request is sent once, until one
  succeeds. A start that waited in vain counts as an outage past its limit. A request is sent again every 100 ms, the
  start's own interval. Alternative: no limit. It loses nothing while the rules run, and holds every lane, so also
  rules that only publish, for the whole outage.
- **D5. Stop.** The wait ends once the processor stops taking input, so `Stop` never waits for graph-ingest. The write
  then fails as today.
- **D6. What is said.** One Warn when an outage begins to hold requests, one when the limit has passed. Each write that
  is then lost keeps its Error line and its count in `semengine_rule_action_failures_total`. No new metric.

### What could go wrong

- **A write applied twice.** Only a request that was certainly not carried out is sent again.
- **A stale write.** An update, a removal, a reconcile and a workflow step read the entity again. An add appends its
  statement up to the limit later than its rule fired, as it does behind a full lane today.
- **A held lane.** At most the limit for each outage. Core NATS messages wait in the client's buffer meanwhile.
- **Restart loops.** A graph-ingest that takes one write and goes away again starts a new limit.

## Risks / Trade-offs

- The refusal mark depends on graph-ingest coding every other transient refusal. A spec Requirement now says so.
- Between an operation's read and its write, graph-ingest would have to stop and start again for the write to meet the
  "not started" refusal. A typed client reports that one as commit-unknown; the mark is still in the error, so it is
  sent again.
- The owner's rule that `natsclient` never retries a mutation stands (`natsclient/errors.go:225-228`): the component
  decides here, on proof.

## Migration Plan

None. The release note names the wait and what is still lost.

## Open Questions

None beyond the two decisions in `proposal.md`.
