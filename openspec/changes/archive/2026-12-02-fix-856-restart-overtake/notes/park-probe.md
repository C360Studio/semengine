# Probe: what the server does with an input sent back on its last delivery

Carried from the change this one replaces (PR #853, commit 596eabd0, which also holds the repository test named
below). This change does not depend on it; it is evidence for `docs/contract.md`'s parked-message text.

Run 2026-12-02, Go 1.26, darwin/arm64, nats.go v1.55.0 (this repository's `go.mod`).

## Question

When graph-ingest sends an input back unapplied on its last delivery (`MaxDeliver`), does the server then deliver
the input no more and publish a max-deliveries advisory, which the `MAX_DELIVERY_EVENTS` stream records? Two ways
an input leaves its last delivery are checked: a negative acknowledgement asking for a redelivery delay of the
consumer's `AckWait` (a retried or held input), and no answer until `AckWait` runs out (an interrupted application).

## Two runs, one result

1. `TestIntegration_LastDeliveryIsParkedAndRecorded` in `processor/graph-ingest/last_delivery_integration_test.go`
   runs on the NATS image the repository pins for integration tests, `nats:2.15.0-alpine` (by digest,
   `internal/harness/natsfixture/nats-image`), with `MAX_DELIVERY_EVENTS` created by `config.StreamsManager`'s
   framework declaration. Command: `go test -tags integration -count=1 -run
   TestIntegration_LastDeliveryIsParkedAndRecorded -v ./processor/graph-ingest/`.
2. The same steps in a scratch module outside the repository, on an in-process nats-server v2.15.3 (the version in
   `go.mod`), with `MAX_DELIVERY_EVENTS` declared with the framework's subject, storage, age, size, discard and
   retention. Command: `GOFLAGS=-mod=mod GOPROXY=off go test -count=1 -v ./...`. It is a probe, not a repository
   test; the steps match the repository test line for line.

Steps, `AckWait` 2 s, `MaxDeliver` 2, `MaxAckPending` 1: publish one input; take delivery 1 and negatively
acknowledge it; take delivery 2 (the last) and settle it the case's way; wait for the next `MAX_DELIVERY_EVENTS`
message; read the consumer's state; publish a second input and take the next delivery.

Both runs, both cases, observed the same:

```text
delivery: stream seq 1, delivered 1
delivery: stream seq 1, delivered 2
MAX_DELIVERY_EVENTS: {"type":"io.nats.jetstream.advisory.v1.max_deliver",...,"stream":"PROBE_INPUT","consumer":"probe","stream_seq":1,"deliveries":2}
consumer after the advisory: delivered 1, ack floor 0, ack pending 0, redelivered 1, pending 0
next delivery: stream seq 2, delivered 1
```

So: the advisory names the input and its two deliveries; the input is no longer outstanding (`ack pending 0`); the
next delivery is the new input, not the parked one. With `MaxAckPending` 1, that delivery also shows the parked
input no longer takes a place in the consumer's window of outstanding inputs, so inputs parked after being held do
not shrink it. (The `MaxAckPending` reading was added after the first run, at the design read's request; both runs
were repeated with it and gave the output above.) For the delayed negative acknowledgement, the advisory came when
the requested delay ran out (about 2 s after the call), not at the call.

## What the source says

nats-server v2.15.3 `server/consumer.go`: when a sequence due for redelivery would pass `MaxDeliver`, `getNextMsg`
(lines 5143-5156) sends the advisory, deletes the sequence from the consumer's pending set and skips it; the
acknowledgement-wait path does the same in `hasMaxDeliveries` (lines 2449-2465). A sequence below the consumer's
delivered position that is in neither the pending set nor the redelivery queue is not delivered again. `redelivered`
in the consumer's state is `len(o.rdc)`, the per-sequence delivery counts (line 3711), which keep the parked
input's entry; it is not a queue, so it is logged, not asserted.

## Not shown

- The ack floor stays at 0 after the park: the consumer's acknowledgement position does not move past a parked
  input. graph-ingest does not read it; it is no applied-through signal (#823).
- The time the advisory takes is not promised; the probe waits on the advisory itself, never a clock.
- Shown able to fail: with `MaxDeliver` 3 in a copy of the repository test, delivery 2 is not the last, the server
  delivers the input a third time, and the advisory assertion fails (`Deliveries` 3, not 2). The file was restored
  from a copy, checked by sha256 (`0d494106...`).
