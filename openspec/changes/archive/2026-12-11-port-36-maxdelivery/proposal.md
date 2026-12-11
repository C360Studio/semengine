# Proposal: port-36-maxdelivery

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:71a2c79fbe17

Track: `design` (adds the `max-delivery-observability` capability; changes `service-lifecycle` and `object-store`).
Closes #36. Milestone `v0.1.0-alpha.17` (#919 -> #36 -> #68 -> ...).

## Why

A JetStream consumer stops delivering a message after its delivery limit (`MaxDeliver`, 3 by default) and the
message is *parked*: never delivered again. The NATS server writes a notice for each one, and SemEngine already keeps
those notices in the `MAX_DELIVERY_EVENTS` stream, but nothing reads them: no count, no log line. At the pin,
`internal/maxdelivery` counts and logs each notice, but only SemStreams' own boot started it, no consumer used that
boot, and SemEngine has no such boot.

## What changes

- `internal/maxdelivery` is ported: it reads each notice once per deployment, counts it on
  `semengine_nats_max_delivery_exhaustions_total{domain,stream,consumer}`, logs it at error level, then acknowledges it.
- `service` gains a built-in `max-delivery-observer` service that runs it; `service.RegisterAll` registers it and
  every composition runs it unless its configuration says `"enabled": false` (D1).
- `docs/contract.md` and the object-store spec stop saying a parked message is not counted.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Every composition runs the observer unless told not to** (recommended): a built-in service, on by default like
  `metrics`. semsource, and semconnect, semteams and semboids once on SemEngine, call `service.RegisterAll` and get
  it with no edit; a consumer with its own service registry gets a boot error naming the missing constructor.
  The 2026-10-01 matrix row says "a tier-0 component"; a component each consumer registers and configures, or a
  service that is off until configured, leaves a consumer that does nothing with no count, as today. Cost: a
  composition with no NATS client or no `MAX_DELIVERY_EVENTS` stream must say `"enabled": false`; about ten of this
  repository's service tests change (D1).
- **A process whose observer cannot start does not boot** (recommended), as at the pin. A missing stream fails with
  an error naming it; a refused NATS permission fails after the client's 5 s request timeout, with the client's error
  log naming the denied subject. ADR-058's rule R1 (a best-effort service degrades to disabled) is read as covering
  the ownership and lifecycle services it names, not this one (D2).
- **Names say `semengine`, not `semstreams`** (recommended): metrics `semengine_nats_max_delivery_*` and the shared
  durable consumer `semengine-max-delivery-observer`; nothing is migrated (your rule of 2026-10-11) (D3).
- **With no metrics registry the observer still runs and logs** (recommended), as the ported components do; the
  pin refused to start (D4).
- **The pin's retry when counting fails is dropped** (recommended): counting cannot fail in production, so the branch
  and the interface that exists only to fake that failure in tests go. Optional cleanup under Bounded port scope (D5).
- **Nine pin test functions are not carried** (recommended): the three boot-order tests (`internal/boot` is not
  here); the cold-node cluster test (its comment says it passes with or without the fix it guards); the retry test
  (D5); two tests of NATS library behaviour (your rule on #707); and, a new decision, two stream tests (bounds, drift
  repair) that config's own tests prove for every framework stream. The first cluster test is carried on an embedded
  `nats-server`, as ruling (b) of 2026-10-01 says (D6).
- **One pull request** (recommended) (D7).

## Impact

Pin: 2,011 Go lines, 309 production. Here about 220 production lines in `internal/maxdelivery`, 110 in
`service/max_delivery_observer.go`, 1,100 test lines; one admission-ledger row; the `max-delivery-observability` spec;
`service`'s default services gain one. Consumers: a NATS user with restricted permissions needs the observer's subjects
(listed in the package `README.md`). No `go.mod` change. Merges after #939 and before #943; #941 does not
overlap.
