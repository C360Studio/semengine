# Design: port-36-maxdelivery

Issue #36. Base `4b4b499d`. Pin `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`. Ledger row: new, `internal/maxdelivery`,
disposition `adapt` (a port refactor, SETUP 03B D4a). Inventory: `inventory.md`; probes: `notes/probes.md`.

## Context

- **The pin** (`inventory.md` §1-3): `observer.go` (309 lines) decodes each notice, counts and logs it, acknowledges
  it; `Start` binds one durable consumer shared by every process and returns a stop function. Its only caller is
  `internal/boot/run.go:184`, after the streams exist (P1, P2: all pin tests pass, shuffled and under `-race`).
- **Already here**: the fixed `MAX_DELIVERY_EVENTS` declaration (`config/streams.go:168-180,210`) that every consumer's
  `EnsureStreams` creates; natsclient's `ConsumeInternalStreamWithConfig` (`natsclient/stream.go:477`), which refuses a
  second claim of one durable on one connection (`:606-624`), waits out a stream not yet visible and then fails with
  `ErrStreamNotVisible` (`:322`, `:510`), and gives handlers a context the client owns; `WaitConsumerHandlers`
  (`natsclient/owned_delivery.go:232`), the join a handle's `Closed()` is not.
- **How consumers compose today**: semsource, semconnect, semteams and semboids call `EnsureStreams`, then
  `service.RegisterAll` and `ConfigureFromServices` (`inventory.md` §8); `ResolveServiceConfigs` adds
  `component-manager`, `service-manager` and `metrics` to every composition (`service/service_configs.go:86-90`).

## Goals / Non-Goals

Goals: the matrix row "Parked input" (a message that exhausts `MaxDeliver` produces a visible parked occurrence,
record and metric) reached by consumers with no edit. Non-goals: reporting parked messages in readiness or health
(ADR-088 Decision 4 keeps them out), changing graph-ingest's retries (#859), replaying parked messages.

## Decisions

**D1. How a consumer gets the observer.** **(a built-in service on by default, recommended)**
`service/max_delivery_observer.go` adds `NewMaxDeliveryObserverService`; `RegisterAll` registers it as
`max-delivery-observer`, and `ResolveServiceConfigs` adds `{"enabled": true, "config": {}}` beside `metrics` when the
configuration names none. `"enabled": false` removes it. The observer stays in `internal/maxdelivery`, whose one
importer is the service, as `internal/logforwarderpolicy` serves the log forwarder. ADR-058's "Is it a Service?" test
holds on all three counts: it lives for the process, holds a consumer, and needs a clean stop. Service names are
unique, so a composition has at most one. Seam: a consumer using `RegisterAll` knows nothing; one with its own service
registry gets a boot refusal naming the missing constructor; a composition with no NATS client is refused at
construction and must disable it. **(a service off by default)** as `message-logger`: one configuration line per
consumer, and a consumer that adds nothing has no count, the gap #36 records. **(an exported component)** the 03B
row's word: a new public package, a `Register` call and a `components` entry in every consumer; nothing by default; a
second instance is refused only at its `Start`, by natsclient; and a JetStream input port cannot say "unlimited
deliveries" (`component/port_jetstream.go:129,147`: 0 means 3), so its ports would not describe what it reads.
**(started by the component manager)** a second job for `ComponentManager`, and every component-manager test then
needs NATS and the stream. **(nothing)** `docs/contract.md:132` keeps "no metric for parked messages"; #859's premise
("the parked record and its metric") stays false.

**D2. A failed start fails the boot.** Start refuses, and so `StartAll` fails, when the stream stays absent past
natsclient's visibility budget (error matches `natsclient.ErrStreamNotVisible`), when the server refuses the consumer
(permissions), or when the client is not connected; nothing is held after a refused Start. Kept from the pin
(`internal/boot/run.go:184-187`; P2 `TestStartFailsLoudlyWhenCaptureStreamIsMissing`, 6.4 s). ADR-058 R1 asks a
best-effort Phase-B service to degrade instead; its text names the ownership and lifecycle services
(`docs/adr/058-boot-lifecycle-phases.md:147-162`), and a deployment that boots without the signal is the failure #36
exists to prevent. **(degrade)** log at error, run without it: boots, and the operator learns from a log line.

**D3. Names.** Metrics `semengine_nats_max_delivery_exhaustions_total{domain,stream,consumer}`,
`semengine_nats_max_delivery_advisory_decode_errors_total{reason}`,
`semengine_nats_max_delivery_advisory_settlement_errors_total{operation}`, registered through `metric.RegisterOrGet`
under `max-delivery-observer`; durable `semengine-max-delivery-observer`. Every earlier port renamed `semstreams_`
(ledger `natsclient`, `storage`); deployments wipe and rebuild (owner, 2026-10-11). **(keep `semstreams`)** the only
`semstreams` metric family left in the tree.

**D4. No metrics registry.** The observer runs; the counters are registered nowhere and the log record is the signal
(`metric-registry` spec, Purpose: "nowhere when it is given none"). The pin refused (`observer.go:122-124`).
**(refuse)** a composition with no registry must disable the observer.

**D5. The retry path.** The pin acknowledges a notice only after `reportOccurrence` succeeds and NAKs it otherwise
(`observer.go:205-213`), but the one production implementation never fails (`:168-181`, returns nil); the `telemetry`
interface (`:108-112`) exists so tests can fake the failure. Dropped, with the NAK branch and the `nak_retry` label
(optional under Bounded port scope; the handler is rewritten for `RegisterOrGet` anyway). The consumer keeps unlimited
deliveries: a notice whose acknowledgement is lost, or whose handler is stopped, is delivered again and counted again,
and a limit would park the observer's own notices. **(carry)** a test-only interface and a branch no deployment runs.

**D6. Tests.** Carried, rewritten for natsfixture's shared server through `natsfixture.Open` (#195): decode,
disposition, bounded labels, retained-before-start, unlimited deliveries, Stop keeps the durable, two observers share
one durable, a second on one connection is refused, missing stream. Wall-clock waits go: each assertion waits on the
observer's own completion (the server's acknowledgement floor reaching the notice, or the observer's log record, which
it writes after counting), and "counted once" is shown from server state (one consumer; floor at the notice; nothing
pending) and the counter sum, not from a 500 ms silence. Carried on an embedded `nats-server` (`// Own server:`):
`TestRestrictiveAuthorizationRuntimeContract` (permissions natsfixture cannot set; config's precedent
`config/manager_lifecycle_integration_test.go:400`) and, by ruling (b),
`TestThreeNodeClusterReplicasOneRetainsAndHandlesOccurrenceOnce`, its ports picked without the bind-close-bind race or
retried once on "address already in use" as natsfixture does (`internal/harness/natsfixture/fixture.go:350`). Not
carried: `boot_order_test.go` (651 lines; parses `internal/boot/run.go`, absent);
`TestThreeNodeClusterObserverStartsBeforeColdNodeAppliesAssignment` (its comment: passes with the wait removed; P2
logged the window closed; natsclient's `TestConsumerSetupWaitsForStreamThatBecomesVisible` holds that proof); the
stream-bounds and reconcile tests (config's `TestEnsureStreams_FrameworkStreamsCarryDeclaredBounds` and
`stream_drift_integration_test.go` prove them); `TestHeldObjectStoreHandleFailsAfterBackingStreamSeal` and
`TestRetryWhileStreamNotFoundToleratesARawAPIError` (they test nats-server and nats.go, #707). New:
`FuzzDecodeAdvisory`, the lifecycle suite on the service, `TestDefaultCompositionCountsAParkedMessage`.

**D7. One pull request**: one package and the service that starts it, about 330 production and 1,100 test lines
against the pin's 309 and 1,702.

**D8. Decision records and shape sweep** (`inventory.md` §3, §6). ADR-058: applied (D1) and R1 read as not binding
(D2, owner question). ADR-113: the pin derives its run context from `Start`'s (`observer.go:251`); here nothing
outlives `Start` but natsclient's consumer, whose handlers run under the client's context, so no run context exists.
ADR-112: Stop's join is `WaitConsumerHandlers`, not `Closed()` (pin `:284-289`; required, completed joins). ADR-088
Decision 4: kept; this is the visibility it names. ADR-111 (`:144-145`) cites the observer; true once ported. Sweep,
required: the hand-written stop state (`:259-296`) becomes `internal/lifecycleguard` (AGENTS.md § 1); the run context
(ADR-113); the join (ADR-112); `RegisterCounterVec` becomes `RegisterOrGet` (not in this tree; `metric-registry`).
Optional and taken: D5. Optional and kept: the stream name and subject are spelled in `config/streams.go:173,210` and
`observer.go:29,36`; the proving test runs `EnsureStreams` and then the observer, which binds without creating, so a
drift fails it. The pin's one export, `Start`, had one caller (`internal/boot`); here the package exports only what
the service calls.

## Issues

Closed: #36. Comment: #195 (this package's one site is on `natsfixture.Open`); #859 (its premise now holds). No other
open issue names the package (`inventory.md` §5). Merge order: #939 first, as the milestone orders; this branch then
merges `origin/main` (both edit `docs/admission-ledger.yaml` and `docs/repository-map.md:13`). #941 touches only its
own change directory.

## Risks / Trade-offs

- Counts are at least once: a notice counted whose acknowledgement is lost is counted again (pin requirement text).
- One durable per NATS account: every process counts a share, so a deployment's total is the sum over its processes,
  and two products on one account count each other's notices (labels name the stream and consumer).
- A consumer deleted or a permission revoked after Start is not detected; health stays running (as at the pin; not
  measured).
- The cluster test needs fixed port numbers inside its server configs; if neither port approach holds, the task notes
  say so and the owner decides (ruling (b) option 3).

## Migration Plan

Consumers using `RegisterAll` need nothing; with restricted NATS permissions they add the subjects the package
`README.md` lists (the pin's set, renamed). semmachina constructs the service by hand or goes without. A composition
with no NATS client, or without `EnsureStreams`, sets `"max-delivery-observer": {"enabled": false}`. Listed in the PR.

## Open Questions

1. **Owner:** on by default as a service (D1)? Recommended: yes.
2. **Owner:** fail the boot when the observer cannot start, reading ADR-058 R1 as not covering it (D2)?
   Recommended: yes.
3. Names (D3), no registry (D4), the retry path dropped (D5), tests (D6), one PR (D7): recommended as written.
