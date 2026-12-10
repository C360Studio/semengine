# maxdelivery

Counts and logs each message a JetStream consumer gives up on.

A JetStream consumer has a delivery limit: how many times the server delivers a message before it stops trying. A
SemEngine JetStream input gets 3 unless its configuration says otherwise. When a message reaches that limit without
being acknowledged, the server stops delivering it to that consumer, and the message is *parked*: it stays in its
stream, but that consumer will not be given it again. The server also publishes a max-deliver notice saying which
stream, consumer and message it gave up on. `config.StreamsManager.EnsureStreams` creates the `MAX_DELIVERY_EVENTS`
stream to keep those notices for up to 7 days, and the observer in this package reads them.

## What it records

For each notice the observer:

1. increments `semengine_nats_max_delivery_exhaustions_total{domain, stream, consumer}`, where `domain` is the
   JetStream domain (empty when the server runs none);
2. writes an error-level log record, `JetStream message reached its delivery limit and is parked`, with the notice's
   `advisory_id`, `advisory_timestamp`, `domain`, `stream`, `consumer`, `stream_sequence` and `deliveries`;
3. acknowledges the notice.

The `stream_sequence` field is the parked message's position in its own stream, so you can read the message back.

An event in the stream that is not a usable notice is counted in
`semengine_nats_max_delivery_advisory_decode_errors_total{reason}` (`reason` is `malformed`, `wrong_type`,
`missing_field` or `subject_mismatch`), logged, and acknowledged: it cannot become valid on a later delivery. A
failed acknowledgement is counted in `semengine_nats_max_delivery_advisory_settlement_errors_total{operation}`
(`ack_valid` or `ack_poison`) and logged; the notice stays unacknowledged.

The counters are registered under `max-delivery-observer` on the metrics registry the observer is given. With no
registry they are registered nowhere, and the log records are the only signal.

## At least once

A notice is counted and logged before it is acknowledged. If the acknowledgement is lost, the notice may be
delivered and counted again: a notice can be counted twice, but none is acknowledged before it is counted. The
observer's consumer has no delivery limit of its own: a limit would park the observer's own notices.

Notices stored while no observer is running are kept, within the stream's limits (7 days and 64 MiB, the oldest
dropped first), and the next observer to start handles them (`TestNoticeRetainedUntilObserverStarts`).

## One durable per NATS account

Every observer binds the same durable consumer, `semengine-max-delivery-observer`, on `MAX_DELIVERY_EVENTS`. Several
processes on one NATS account, or several nodes of a cluster, therefore share one durable, and the server hands each
notice to one of them (`TestTwoObserversShareOneDurable`,
`TestThreeNodeClusterReplicasOneRetainsAndHandlesOccurrenceOnce`). A second observer on one NATS connection is
refused. Stopping an observer keeps the durable and what it has acknowledged, so a restart resumes where it left off.

## Starting and stopping

`New(client, registry, logger)` builds an observer; it refuses a nil client or logger. `Start(ctx)` binds the durable
and returns once delivery has begun. It never creates `MAX_DELIVERY_EVENTS`; run `EnsureStreams` first. `Start`
fails, holding nothing, when:

- the stream is missing, after the NATS client's wait for it to become visible (an error matching
  `natsclient.ErrStreamNotVisible`);
- the client is not connected;
- the server refuses the consumer. A refused permission is not reported as such: the server's refusal reaches the
  client only as an error-level `NATS error` log record naming the denied subject, and `Start` fails when the
  client's request times out, with an error matching `context.DeadlineExceeded`
  (`TestRestrictiveAuthorizationRuntimeContract`).

`Stop(ctx)` stops delivery and returns nil once no handler is running. If `ctx` ends first it returns that context's
error, and a later `Stop` finishes the job.

## NATS permissions

A NATS user that provisions the framework streams and runs the observer needs to publish to:

```text
$JS.API.STREAM.INFO.*
$JS.API.STREAM.CREATE.*
$JS.API.STREAM.UPDATE.*
$JS.API.CONSUMER.INFO.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer
$JS.API.CONSUMER.CREATE.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer.>
$JS.API.CONSUMER.MSG.NEXT.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer
$JS.ACK.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer.>
```

and to subscribe to its reply inbox, `_INBOX.>` by default. It needs no subscription to the notice subjects
themselves. The stream create and update subjects are for `EnsureStreams`, which creates the framework streams and
puts back a drifted declaration. `TestRestrictiveAuthorizationRuntimeContract` runs a user holding exactly this set,
and users missing a part of it.

## Turning it off, and what that costs

Compositions run the observer as the `max-delivery-observer` service, which `service.RegisterAll` registers and every
configuration runs unless it turns it off:

```json
{
  "services": {
    "max-delivery-observer": { "enabled": false }
  }
}
```

A process whose observer cannot start does not boot. Turn it off, or meet its needs, when:

- the composition builds its own service registry instead of calling `service.RegisterAll`: register the observer's
  constructor, or the boot fails naming the missing constructor;
- the composition has no NATS client, or its NATS server has no `MAX_DELIVERY_EVENTS` stream;
- the process's NATS user is restricted: grant the permissions above.

With the observer off, nothing in SemEngine counts or logs parked messages.
