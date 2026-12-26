# Probe: how retries behave on the pinned server

2026-12-25, base `be825038`, nats-server v2.15.3 image, nats.go v1.56.0, one server, macOS host. The file was compiled
into `processor/graph-ingest` with `go test -tags integration -overlay` and is not in the tree. In the second test,
`entity.a` is sent back at every delivery and `entity.b` is acknowledged; `max_deliver` is 3 and the ack wait 30 s.
"Last nak to notice" is the time until the server's max-deliveries advisory arrived.

## Output

```text
ingest run 0: publish to parked 11.9785ms
ingest run 1: publish to parked 34.477833ms
ingest run 2: publish to parked 21.702625ms
plain: +5.2ms entity.a delivery 1
plain: while waiting: ack pending 2, pending 0
plain: +11.4ms entity.b delivery 1
plain: +11.4ms entity.a delivery 2
plain: +12.5ms entity.a delivery 3
plain: last nak to notice 1.1ms
plain: raise max_deliver on existing durable: err=<nil>
delayed: +7.1ms entity.a delivery 1
delayed: while waiting: ack pending 2, pending 0
delayed: +9.2ms entity.b delivery 1
delayed: +2.0093s entity.a delivery 2
delayed: +7.0109s entity.a delivery 3
delayed: last nak to notice 5.0013s
delayed: raise max_deliver on existing durable: err=<nil>
delayed-one-slot: +600µs entity.a delivery 1
delayed-one-slot: while waiting: ack pending 1, pending 1
delayed-one-slot: +2.0052s entity.a delivery 2
delayed-one-slot: +7.0123s entity.a delivery 3
delayed-one-slot: last nak to notice 5.0013s
delayed-one-slot: +12.0136s entity.b delivery 1
delayed-one-slot: raise max_deliver on existing durable: err=<nil>
delayed-last-plain: +500µs entity.a delivery 1
delayed-last-plain: while waiting: ack pending 2, pending 0
delayed-last-plain: +1.3ms entity.b delivery 1
delayed-last-plain: +2.0026s entity.a delivery 2
delayed-last-plain: +7.0041s entity.a delivery 3
delayed-last-plain: last nak to notice 600µs
delayed-last-plain: raise max_deliver on existing durable: err=<nil>
delay-longer-than-ackwait: +1ms entity.a delivery 1
delay-longer-than-ackwait: while waiting: ack pending 2, pending 0
delay-longer-than-ackwait: +2.7ms entity.b delivery 1
delay-longer-than-ackwait: +2.7ms entity.a delivery 2
delay-longer-than-ackwait: +40.0037s entity.a delivery 3
delay-longer-than-ackwait: last nak to notice 500µs
delay-longer-than-ackwait: raise max_deliver on existing durable: err=<nil>
```

## Probe

```go
//go:build integration

package graphingest

import (
    "testing"
    "time"

    "github.com/nats-io/nats.go"
    "github.com/nats-io/nats.go/jetstream"
    "github.com/stretchr/testify/require"

    "github.com/c360studio/semengine/graph"
    "github.com/c360studio/semengine/message"
)

// today: graph-ingest with its applied-sequence bucket's stream gone.
func TestProbe859Ingest(t *testing.T) {
    ctx := t.Context()
    client := newFixtureClient(t, entityStream)
    js, err := client.JetStream()
    require.NoError(t, err)
    adv, err := client.GetConnection().SubscribeSync("$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES.>")
    require.NoError(t, err)
    owner := startIngestOn(ctx, t, client)
    defer owner.finish(ctx, t)
    require.NoError(t, js.DeleteKeyValue(ctx, graph.BucketGraphIngestAppliedSeq))
    for i, id := range []string{"c360.test.wire.probe.entity.001", "c360.test.wire.probe.entity.002", "c360.test.wire.probe.entity.003"} {
        at := time.Now()
        publishTriples(ctx, t, client, id, message.Triple{Subject: id, Predicate: "test.content.body", Object: "x", Timestamp: fixtureTime, Confidence: 1})
        _, err = adv.NextMsg(2 * time.Minute)
        require.NoError(t, err)
        t.Logf("ingest run %d: publish to parked %s", i, time.Since(at))
    }
}

func TestProbe859Nak(t *testing.T) {
    ctx := t.Context()
    client := newFixtureClient(t, entityStream)
    js, err := client.JetStream()
    require.NoError(t, err)
    adv, err := client.GetConnection().SubscribeSync("$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES.>")
    require.NoError(t, err)
    run := func(name string, maxPending int, settle func(m jetstream.Msg, n uint64) error) {
        s, err := js.Stream(ctx, entityStream.name)
        require.NoError(t, err)
        require.NoError(t, s.Purge(ctx))
        cfg := jetstream.ConsumerConfig{Durable: name, AckPolicy: jetstream.AckExplicitPolicy, AckWait: 30 * time.Second, MaxDeliver: 3, MaxAckPending: maxPending}
        c, err := s.CreateOrUpdateConsumer(ctx, cfg)
        require.NoError(t, err)
        it, err := c.Messages()
        require.NoError(t, err)
        _, err = js.Publish(ctx, "entity.a", []byte("a"))
        require.NoError(t, err)
        _, err = js.Publish(ctx, "entity.b", []byte("b"))
        require.NoError(t, err)
        start := time.Now()
        done := 0
        for done < 2 {
            m, err := it.Next()
            require.NoError(t, err)
            md, err := m.Metadata()
            require.NoError(t, err)
            t.Logf("%s: +%s %s delivery %d", name, time.Since(start).Round(100*time.Microsecond), m.Subject(), md.NumDelivered)
            if m.Subject() == "entity.b" {
                require.NoError(t, m.Ack())
                done++
                continue
            }
            require.NoError(t, settle(m, md.NumDelivered))
            if md.NumDelivered == 1 {
                require.NoError(t, client.GetConnection().Flush())
                i, err := c.Info(ctx)
                require.NoError(t, err)
                t.Logf("%s: while waiting: ack pending %d, pending %d", name, i.NumAckPending, i.NumPending)
            }
            if md.NumDelivered == 3 {
                done++
                at := time.Now()
                _, err := adv.NextMsg(time.Minute)
                require.NoError(t, err)
                t.Logf("%s: last nak to notice %s", name, time.Since(at).Round(100*time.Microsecond))
            }
        }
        it.Stop()
        cfg.MaxDeliver = 10
        _, err = s.CreateOrUpdateConsumer(ctx, cfg)
        t.Logf("%s: raise max_deliver on existing durable: err=%v", name, err)
        require.NoError(t, s.DeleteConsumer(ctx, name))
    }
    run("plain", 0, func(m jetstream.Msg, _ uint64) error { return m.Nak() })
    delayed := func(m jetstream.Msg, n uint64) error {
        return m.NakWithDelay(map[uint64]time.Duration{1: 2 * time.Second, 2: 5 * time.Second, 3: 5 * time.Second}[n])
    }
    run("delayed", 0, delayed)
    run("delayed-one-slot", 1, delayed)
    run("delayed-last-plain", 0, func(m jetstream.Msg, n uint64) error {
        if n == 3 {
            return m.Nak()
        }
        return delayed(m, n)
    })
    run("delay-longer-than-ackwait", 0, func(m jetstream.Msg, n uint64) error {
        if n == 2 {
            return m.NakWithDelay(40 * time.Second)
        }
        return m.Nak()
    })
    _ = nats.ErrTimeout
}
```
