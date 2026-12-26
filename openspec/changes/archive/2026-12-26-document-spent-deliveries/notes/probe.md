# Probe: a crash uses up deliveries of messages no handler was given

Run on 2026-12-26 at `c2e72891` with nats-server 2.15.3 (the pinned image) and nats.go v1.56.0. The stop half was run by
the review that filed #1146; its output is in the issue.

Six messages, a consumer with `MaxDeliver` 3 and an `AckWait` of 1 second. Three times, a program connects, reads with
`Consume` and no options, as natsclient does, holds the first message it is given, and has its connection closed with
nothing settled. A closed connection stands in for a crash: the server sees the same thing. A fourth program then asks
for messages. One run, 6.3 seconds:

```text
program 1: server handed out 6 in all; handler entered for sequences [1]
program 2: server handed out 12 in all; handler entered for sequences [1]
program 3: server handed out 18 in all; handler entered for sequences [1]
program 4: given 0 messages; ack_pending=0 num_pending=0
max-deliver notices stored: 6
```

Sequences 2 to 6 were parked, and no handler was ever given them.

Not run: graph-ingest itself being killed. The probe uses the same client call, not the component.

The source, compiled into `internal/maxdelivery` with `go test -tags integration -overlay`, not kept as a test:

```go
//go:build integration

package maxdelivery

import (
    "context"
    "sync"
    "testing"
    "time"

    "github.com/nats-io/nats.go"
    "github.com/nats-io/nats.go/jetstream"
    "github.com/stretchr/testify/require"
)

// Six messages, MaxDeliver 3. Three times a program connects, starts working on one message, and its
// connection is closed with nothing settled. Then a fourth program takes what it is given.
func TestProbeCrashSpendsDeliveries(t *testing.T) {
    client := fixtureClient(t)
    ensureStreams(t, client)
    js, err := client.JetStream()
    require.NoError(t, err)
    s, err := js.CreateStream(t.Context(), jetstream.StreamConfig{Name: "CRASH", Subjects: []string{"crash.in"},
        Storage: jetstream.MemoryStorage, MaxAge: time.Hour, MaxBytes: 1 << 20})
    require.NoError(t, err)
    c, err := s.CreateOrUpdateConsumer(t.Context(), jetstream.ConsumerConfig{Durable: "crash", FilterSubject: "crash.in",
        AckPolicy: jetstream.AckExplicitPolicy, MaxDeliver: 3, AckWait: time.Second})
    require.NoError(t, err)
    for range 6 {
        _, err := js.Publish(t.Context(), "crash.in", []byte("x"))
        require.NoError(t, err)
    }
    info := func() *jetstream.ConsumerInfo {
        i, err := c.Info(t.Context())
        require.NoError(t, err)
        return i
    }
    poll := func(what string, ok func() bool) {
        ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
        defer cancel()
        tick := time.NewTicker(20 * time.Millisecond)
        defer tick.Stop()
        for !ok() {
            select {
            case <-ctx.Done():
                t.Fatalf("%s: %+v", what, info())
            case <-tick.C:
            }
        }
    }
    run := func(n int) {
        nc, err := nats.Connect(client.GetConnection().ConnectedUrl(), nats.UserInfo("", ""))
        if err != nil {
            nc, err = nats.Connect(client.GetConnection().Opts.Url)
        }
        require.NoError(t, err)
        pjs, err := jetstream.New(nc)
        require.NoError(t, err)
        pc, err := pjs.Consumer(t.Context(), "CRASH", "crash")
        require.NoError(t, err)
        var mu sync.Mutex
        var tried []uint64
        release := make(chan struct{})
        cc, err := pc.Consume(func(m jetstream.Msg) {
            md, _ := m.Metadata()
            mu.Lock()
            tried = append(tried, md.Sequence.Stream)
            mu.Unlock()
            <-release
        })
        require.NoError(t, err)
        want := uint64(6 * n)
        poll("all six handed out", func() bool { return info().Delivered.Consumer >= want })
        // The handler was entered before the read below only if it has recorded a sequence.
        poll("handler entered", func() bool { mu.Lock(); defer mu.Unlock(); return len(tried) > 0 })
        mu.Lock()
        t.Logf("program %d: server handed out %d in all; handler entered for sequences %v", n, info().Delivered.Consumer, tried)
        mu.Unlock()
        nc.Close()
        cc.Stop()
        close(release)
    }
    run(1)
    run(2)
    run(3)
    msgs, err := c.Fetch(6, jetstream.FetchMaxWait(4*time.Second))
    require.NoError(t, err)
    got := 0
    for range msgs.Messages() {
        got++
    }
    i := info()
    t.Logf("program 4: given %d messages; ack_pending=%d num_pending=%d", got, i.NumAckPending, i.NumPending)
    capture, err := js.Stream(t.Context(), captureStream)
    require.NoError(t, err)
    poll("six notices", func() bool {
        ci, err := capture.Info(t.Context())
        return err == nil && ci.State.Msgs >= 6
    })
    ci, err := capture.Info(t.Context())
    require.NoError(t, err)
    t.Logf("max-deliver notices stored: %d", ci.State.Msgs)
}
```
