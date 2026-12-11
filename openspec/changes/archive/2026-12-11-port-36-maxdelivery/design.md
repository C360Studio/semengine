# Design: port-36-maxdelivery

Issue #36. Base `4b4b499d`. Pin `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`. Ledger row: new, `internal/maxdelivery`,
disposition `adapt` (a port refactor, SETUP 03B D4a). Inventory: `inventory.md`; probes: `notes/probes.md`.

## Context

- **The pin** (`inventory.md` §1-3): `observer.go` (309 lines) decodes each notice, counts and logs it, acknowledges
  it; `Start` binds one durable consumer shared by every process and returns a stop function. Its only caller is
  `internal/boot/run.go:184`, after the streams exist (P1, P2: all pin tests pass, shuffled and under `-race`).
- **Already here**: the fixed `MAX_DELIVERY_EVENTS` declaration (`config/streams.go:168-180,210`) that `EnsureStreams`
  creates; natsclient's `ConsumeInternalStreamWithConfig` (`natsclient/stream.go:477`), which refuses a second claim of
  one durable on one connection (`:606-624`), fails with `ErrStreamNotVisible` once a missing stream stays missing
  (`:322`, `:510`), and gives handlers a context the client owns; `WaitConsumerHandlers`
  (`natsclient/owned_delivery.go:232`), the join a handle's `Closed()` is not.
- **Consumers** (`inventory.md` §8): semsource, semconnect, semteams and semboids call `EnsureStreams`, then
  `service.RegisterAll` and `ConfigureFromServices`; `ResolveServiceConfigs` adds `component-manager`,
  `service-manager` and `metrics` to every composition (`service/service_configs.go:86-90`).

## Goals / Non-Goals

Goals: the matrix row "Parked input" (a message that exhausts `MaxDeliver` produces a visible parked occurrence,
record and metric), reached by consumers with no edit. Non-goals: parked messages in readiness or health (ADR-088
Decision 4 keeps them out), graph-ingest's retries (#859), replaying parked messages.

## Decisions

**D1. How a consumer gets the observer.** **(a built-in service on by default, recommended)**
`service/max_delivery_observer.go` adds `NewMaxDeliveryObserverService`; `RegisterAll` registers it as
`max-delivery-observer`; `ResolveServiceConfigs` adds `{"enabled": true, "config": {}}` beside `metrics` when the
configuration names none; `"enabled": false` removes it. The observer stays in `internal/maxdelivery`, its one
importer the service, as `internal/logforwarderpolicy` serves the log forwarder. ADR-058's "Is it a Service?" test
holds on all three counts (lives for the process, holds a consumer, needs a clean stop). Service names are unique, so
a composition has at most one. Seam: a consumer using `RegisterAll` knows nothing; one with its own service registry
gets a boot refusal naming the missing constructor; one with no NATS client is refused at construction and must
disable it. **(off by default)** as `message-logger`: a consumer that adds nothing has no count, the gap #36 records.
**(an exported component)** the 03B row's word: a public package, a `Register` call and a `components` entry in every
consumer, nothing by default; a second instance is refused only at its `Start`; a JetStream input port cannot say
"unlimited deliveries" (`component/port_jetstream.go:129,147`: 0 means 3). **(started by the component manager)** a
second job for `ComponentManager`. **(nothing)** `docs/contract.md:132` keeps "no metric for parked messages".

**D2. A failed start fails the boot.** Start fails, and so `StartAll` does, holding nothing: when the stream stays
missing, after natsclient's 5 s visibility wait, with an error matching `natsclient.ErrStreamNotVisible`; when the
client is not connected; and when the server refuses the consumer. A refused permission is not reported as such: a
denied publish reaches nats.go only as an asynchronous error, so Start fails after the client's 5 s request timeout
with a deadline error, and the client's error-level log names the denied subject (P4, the reviewer's probe at nats.go
v1.56.0; as `config/manager_lifecycle_integration_test.go:426-427`). Kept from the pin (`internal/boot/run.go:184-187`;
P2). ADR-058 R1 asks a best-effort service to degrade instead; its text names the ownership and lifecycle services
(`docs/adr/058-boot-lifecycle-phases.md:147-162`), and a deployment that boots without the signal is the failure #36
exists to prevent. **(degrade)** boots; the operator learns from a log line.

**D3. Names.** `semengine_nats_max_delivery_exhaustions_total{domain,stream,consumer}`,
`semengine_nats_max_delivery_advisory_decode_errors_total{reason}` and
`semengine_nats_max_delivery_advisory_settlement_errors_total{operation}`, through `metric.RegisterOrGet` under
`max-delivery-observer`; durable `semengine-max-delivery-observer`. Earlier ports renamed `semstreams_` (ledger
`natsclient`, `storage`); deployments wipe and rebuild (owner, 2026-10-11). **(keep)** a lone `semstreams` family.

**D4. No metrics registry.** The observer runs; the counters are registered nowhere and the log record is the signal
(`metric-registry` spec, Purpose). The pin refused (`observer.go:122-124`). **(refuse)** such a composition disables it.

**D5. The retry path.** The pin NAKs a notice when `reportOccurrence` fails (`observer.go:205-213`), but the one
production implementation never fails (`:168-181`); the `telemetry` interface (`:108-112`) exists so tests can fake
it. Dropped with the NAK branch and the `nak_retry` label (optional under Bounded port scope; the handler is rewritten
for `RegisterOrGet` anyway). Deliveries stay unlimited: a notice whose acknowledgement is lost is delivered and counted
again, and a limit would park the observer's own notices. **(carry)** a branch no deployment runs.

**D6. Tests** (`inventory.md` §11 maps every pin test). Carried, on natsfixture's shared server through
`natsfixture.Open` (#195): decode, disposition, bounded labels, retained-before-start, unlimited deliveries, Stop keeps
the durable, two observers share one durable, a second on one connection refused, missing stream. Every wait uses
`probe.Await` under `t.Context()`: on the server's acknowledgement floor reaching the notice, or on the observer's log
record, written after counting; "counted once" is shown from server state and the counter sum, never from a silence.
A context bound stays only on the one call that must fail. The proving test parks a message through the default limit
a SemEngine JetStream input gets, 3 (`component/port_jetstream.go:129`). On an embedded `nats-server`
(`// Own server:`): `TestRestrictiveAuthorizationRuntimeContract` (permissions natsfixture cannot set) and, by ruling
(b), `TestThreeNodeClusterReplicasOneRetainsAndHandlesOccurrenceOnce`, its ports picked without the bind-close-bind
race or retried once on "address already in use" (`internal/harness/natsfixture/fixture.go:350`), its convergence
awaited without a timer of its own. Not carried, nine functions: the three boot-order tests (`internal/boot` is not
here); the cold-node cluster test (its comment: passes with the wait removed; natsclient's
`TestConsumerSetupWaitsForStreamThatBecomesVisible` holds that proof); `TestObserverEmissionFailureRedelivers` (D5);
`TestCaptureStreamIsBoundedDiscardOldOnFreshServer` and `TestCentralProvisionerReconcilesCaptureStream`, config's
behaviour that `TestEnsureStreams_FrameworkStreamsCarryDeclaredBounds` and `stream_drift_integration_test.go` prove
for every framework stream (a new decision); and two tests of nats-server and nats.go (#707).

**D7. One pull request**: one package and its service, about 330 production and 1,100 test lines (pin 309, 1,702).

**D8. Decision records and shape sweep** (`inventory.md` §3, §6). ADR-058: D1, D2 (R1, owner question). ADR-113: the
pin's run context derives from `Start`'s (`observer.go:251`); here only natsclient's consumer outlives `Start`, its
handlers under the client's context, so none exists. ADR-112: Stop joins with `WaitConsumerHandlers`, not `Closed()`
(pin `:284-289`; required, completed joins). ADR-088 Decision 4: kept; this is the visibility it names. ADR-111
(`:144-145`) cites the observer. Required by the sweep: the stop state (`:259-296`) moves to `internal/lifecycleguard`
(AGENTS.md § 1); the run context; the join; `RegisterCounterVec` becomes `RegisterOrGet`. Optional and taken: D5.
Optional and kept: the stream name and subject spelled in `config/streams.go:173,210` and `observer.go:29,36`; the
proving test binds after `EnsureStreams`, so a drift fails it.

## Issues

Closed: #36. Comments: #195, whose `internal/maxdelivery` site this PR moves to `natsfixture.Open`; #859, whose
premise now holds. Merge order: #939 first, then this branch merges `origin/main` (both edit the ledger and
`docs/repository-map.md:13`); draft #943 (Closes #195) hands this site to this PR, which merges before it, as the
milestone orders. #941: no overlap.

## Risks / Trade-offs

- Counts are at least once: a notice whose acknowledgement is lost is counted again.
- One durable per NATS account: each process counts a share; a deployment's total is the sum, and two products on
  one account count each other's notices (labels name the stream and consumer).
- A consumer deleted or a permission revoked after Start is not detected; health stays running (as at the pin).

## Migration Plan

Consumers using `RegisterAll` need nothing; with restricted NATS permissions they add the subjects the package
`README.md` lists (the pin's set, renamed). A composition with its own service registry registers the constructor or
goes without; one with no NATS client, or without `EnsureStreams`, sets `"max-delivery-observer": {"enabled": false}`.

## Open Questions

1. **Owner:** on by default as a service (D1)? Recommended: yes.
2. **Owner:** fail the boot when the observer cannot start, reading ADR-058 R1 as not covering it (D2)? Yes.
3. **Owner:** drop the two stream tests config already proves (D6)? Recommended: yes.
4. Names (D3), no registry (D4), retry path (D5), the other tests (D6), one PR (D7): recommended as written.
