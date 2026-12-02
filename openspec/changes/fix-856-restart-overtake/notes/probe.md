# Probe: delivery order after a consumer's process goes away

Run 2026-12-02, Go 1.26.11, darwin/arm64, nats.go v1.55.0 (this repository's `go.mod`).

## Question

After a restart, does a durable pull consumer deliver an input the old process received but never settled before an
input the old process never received? If not, the newer input of an entity applies first and the older one is then
acknowledged as a redelivery without being applied.

## Two servers, one result

1. An in-process nats-server v2.15.3 (the version in `go.mod`), 8 runs.
2. The image the integration tests pin, `nats:2.15.0-alpine` by digest (`internal/harness/natsfixture/nats-image`),
   started with `-js` as a container named `semengine-probe-856`, 4 runs.

The probe is a scratch module outside the repository (source below), run with
`GOFLAGS=-mod=mod GOPROXY=off go run .` (in-process) or `go run . nats://127.0.0.1:<port>` (image). It is a probe,
not a repository test. Stream with file storage; durable pull consumer, explicit acknowledgement, `AckWait` 3 s,
`MaxDeliver` 5, deliver all; both processes use `Consume`. Process B acknowledges every delivery.

| Case | What process A did | B's first delivery | B's second delivery | Runs |
| --- | --- | --- | --- | --- |
| 1 | received seq 1, left it unsettled; connection closed; seq 2 published | seq 2 (delivered 1) at once | seq 1 (delivered 2) after `AckWait` | 8/8, 4/4 |
| 2 | as 1, but negatively acknowledged seq 1 while its pull was open, then closed | seq 2 (delivered 1) at once | seq 1 (delivered 3) after `AckWait` | 7/8, 4/4 |
| 2b | as 2, but stopped its `Consume` and waited for it to report closed before the negative acknowledgement | seq 1 (delivered 2) at once | seq 2 (delivered 1) at once | 8/8, 4/4 |
| 3 | received seq 1 and 2, left both unsettled; connection closed | seq 1 (delivered 2) after `AckWait` | seq 2 (delivered 2) after `AckWait` | 8/8, 4/4 |

In case 2 the server handed the negatively acknowledged input back to A's still-open pull (delivered 2), where nobody
settled it, so it came back to B only after `AckWait`. The one in-process run of case 2 that kept order is the same
race lost the other way.

## What this means for graph-ingest

- A crash or kill with an input in flight is case 1: an input of the entity published after the crash, or one the old
  process had not yet pulled, is applied first. The reading in the issue holds at both versions; it needs no failure
  beyond the stop.
- A negative acknowledgement sent while the pull is still open (case 2) does the same. graph-ingest's release drains
  the consumer before its pool shuts down (`processor/graph-ingest/component.go:527-580`), which is closer to case 2b;
  that path was not probed through graph-ingest itself.
- Inputs that were all in the old process's hands (case 3) come back in sequence order. Not promised by the server;
  observed only.

## Not shown

- The probe waits on deliveries, never a clock; the `+3s` arrival times are logged, not asserted, and `AckWait` is not
  a promised redelivery time.
- graph-ingest itself was not run; the restart test the change adds is that proof.

## Source

```go
// Probe for semengine #856: delivery order after a consumer's process goes away.
package main

import (
    "context"
    "fmt"
    "os"
    "time"

    "github.com/nats-io/nats-server/v2/server"
    "github.com/nats-io/nats.go"
    "github.com/nats-io/nats.go/jetstream"
)

const ackWait = 3 * time.Second

type delivery struct {
    seq, delivered uint64
    at             time.Duration
}

func must(err error) {
    if err != nil {
        panic(err)
    }
}

func setup(ctx context.Context, url, name string) (*nats.Conn, jetstream.JetStream, jetstream.Consumer) {
    nc, err := nats.Connect(url)
    must(err)
    js, err := jetstream.New(nc)
    must(err)
    _ = js.DeleteStream(ctx, name)
    _, err = js.CreateStream(ctx, jetstream.StreamConfig{Name: name, Subjects: []string{name + ".>"}, Storage: jetstream.FileStorage})
    must(err)
    c, err := js.CreateOrUpdateConsumer(ctx, name, jetstream.ConsumerConfig{Durable: "ingest", AckPolicy: jetstream.AckExplicitPolicy, AckWait: ackWait, MaxDeliver: 5, DeliverPolicy: jetstream.DeliverAllPolicy})
    must(err)
    return nc, js, c
}

// run: process A takes `received` messages without settling (or naks them when nak), then its
// connection closes; then `after` more are published; process B binds and we record the first
// `want` deliveries.
func run(url, name string, before, after int, nak bool) { runOrder(url, name, before, after, nak, false) }

func runOrder(url, name string, before, after int, nak, stopFirst bool) {
    ctx := context.Background()
    ncA, js, _ := setup(ctx, url, name)
    for i := 0; i < before; i++ {
        _, err := js.Publish(ctx, name+".e", []byte(fmt.Sprintf("in-%d", i+1)))
        must(err)
    }
    cA, err := js.Consumer(ctx, name, "ingest")
    must(err)
    got := make(chan jetstream.Msg, 100)
    ccA, err := cA.Consume(func(m jetstream.Msg) { got <- m })
    must(err)
    var held []jetstream.Msg
    for i := 0; i < before; i++ {
        held = append(held, <-got)
    }
    if stopFirst {
        ccA.Stop()
        <-ccA.Closed()
    }
    for _, m := range held {
        md, _ := m.Metadata()
        if nak {
            must(m.Nak())
        }
        fmt.Printf("  A received seq %d (delivered %d)%s\n", md.Sequence.Stream, md.NumDelivered, map[bool]string{true: ", nak", false: ", unsettled"}[nak])
    }
    if nak {
        // The server handles a Nak before a later request on the same connection.
        must(ncA.Flush())
    }
    ccA.Stop()
    ncA.Close()

    ncP, err := nats.Connect(url)
    must(err)
    jsP, _ := jetstream.New(ncP)
    for i := 0; i < after; i++ {
        _, err := jsP.Publish(ctx, name+".e", []byte(fmt.Sprintf("in-%d", before+i+1)))
        must(err)
    }
    ncP.Close()

    ncB, err := nats.Connect(url)
    must(err)
    jsB, _ := jetstream.New(ncB)
    cB, err := jsB.Consumer(ctx, name, "ingest")
    must(err)
    start := time.Now()
    gotB := make(chan delivery, 100)
    ccB, err := cB.Consume(func(m jetstream.Msg) {
        md, _ := m.Metadata()
        gotB <- delivery{md.Sequence.Stream, md.NumDelivered, time.Since(start)}
        must(m.Ack())
    })
    must(err)
    for i := 0; i < before+after; i++ {
        d := <-gotB
        fmt.Printf("  B delivery %d: seq %d (delivered %d) at +%s\n", i+1, d.seq, d.delivered, d.at.Round(100*time.Millisecond))
    }
    ccB.Stop()
    ncB.Close()
}

func main() {
    url := ""
    if len(os.Args) > 1 {
        url = os.Args[1]
    } else {
        dir, _ := os.MkdirTemp("", "probe856")
        defer os.RemoveAll(dir)
        s, err := server.NewServer(&server.Options{Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: dir, NoLog: true})
        must(err)
        go s.Start()
        if !s.ReadyForConnections(10 * time.Second) {
            panic("server not ready")
        }
        defer s.Shutdown()
        url = s.ClientURL()
        fmt.Println("server: in-process nats-server", server.VERSION)
    }
    fmt.Println("nats.go", nats.Version, "AckWait", ackWait)
    fmt.Println("case 1: A received seq 1, unsettled; A's connection closes; seq 2 published; B binds")
    run(url, "P1", 1, 1, false)
    fmt.Println("case 2: as case 1, but A naks seq 1 before its connection closes (graph-ingest Stop)")
    run(url, "P2", 1, 1, true)
    fmt.Println("case 2b: as case 2, but A stops its consume (and it reports closed) before the nak")
    runOrder(url, "P2B", 1, 1, true, true)
    fmt.Println("case 3: A received seq 1 and 2, both unsettled; A's connection closes; B binds")
    run(url, "P3", 2, 0, false)
}
```
