# Probes

Run on 2026-12-26 at `17bd6116`, nats-server 2.15.3, nats.go v1.56.0. Each file was compiled into `processor/rule` with
`go test -overlay`, not added to the tree. Lines are trimmed.

## Subjects on a server, without and with a JetStream domain

```text
domain="" $KV.ENTITY_STATES.k0 stored=true err=<nil>
domain="" $JS.edge.API.$KV.ENTITY_STATES.k1 stored=false err=nats: key not found
domain="" $JS.API.$KV.ENTITY_STATES.k2 stored=false err=nats: key not found
domain="" $JS.other.API.$KV.ENTITY_STATES.k3 stored=false err=nats: key not found
domain="" object after publish to $O.CONTENT.M.ZG9j (nuid MqoapGE1sj9S9qAFIIkTXG): "" err=nats: object-store meta information invalid
domain="" object after chunk publish: "" err=nats: received a corrupt object, digests do not match
core "a..b" pub err=<nil> delivered="" nats: timeout lasterr=<nil>
core "a." pub err=<nil> delivered="" nats: timeout lasterr=<nil>
core "a.*.b" pub err=<nil> delivered="a.*.b" <nil> lasterr=<nil>
core "a.>" pub err=<nil> delivered="a.>" <nil> lasterr=<nil>
core "a.x*" pub err=<nil> delivered="a.x*" <nil> lasterr=<nil>
core ".a" pub err=<nil> delivered="" nats: timeout lasterr=<nil>
stream "b..b" err=nats: no response from stream
stream "b." err=nats: no response from stream
stream "b.*.b" err=<nil>
stream "b.>" err=<nil>
stream "b.x*" err=<nil>
stream "b.ok" err=<nil>
domain="edge" $KV.ENTITY_STATES.k0 stored=true err=<nil>
domain="edge" $JS.edge.API.$KV.ENTITY_STATES.k1 stored=true err=<nil>
domain="edge" $JS.API.$KV.ENTITY_STATES.k2 stored=false err=nats: key not found
domain="edge" $JS.other.API.$KV.ENTITY_STATES.k3 stored=false err=nats: key not found
domain="edge" object after publish to $O.CONTENT.M.ZG9j (nuid MqoapGE1sj9S9qAFIIkUtA): "" err=nats: object-store meta information invalid
domain="edge" object after chunk publish: "" err=nats: received a corrupt object, digests do not match
```

```go
package rule

import (
  "testing"
  "time"
  "context"

  "github.com/nats-io/nats-server/v2/server"
  "github.com/nats-io/nats.go"
  "github.com/nats-io/nats.go/jetstream"
)

func TestProbe(t *testing.T) {
  for _, domain := range []string{"", "edge"} {
    s, err := server.NewServer(&server.Options{Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: t.TempDir(), JetStreamDomain: domain})
    if err != nil { t.Fatal(err) }
    s.Start()
    if !s.ReadyForConnections(10*time.Second) { t.Fatal("not ready") }
    nc, err := nats.Connect(s.ClientURL())
    if err != nil { t.Fatal(err) }
    js, _ := jetstream.New(nc)
    ctx := context.Background()
    kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "ENTITY_STATES"})
    if err != nil { t.Fatal(err) }
    os, err := js.CreateObjectStore(ctx, jetstream.ObjectStoreConfig{Bucket: "CONTENT"})
    if err != nil { t.Fatal(err) }
    if _, err := os.PutString(ctx, "doc", "hello"); err != nil { t.Fatal(err) }
    for i, sub := range []string{"$KV.ENTITY_STATES.k0", "$JS.edge.API.$KV.ENTITY_STATES.k1", "$JS.API.$KV.ENTITY_STATES.k2", "$JS.other.API.$KV.ENTITY_STATES.k3"} {
      nc.Publish(sub, []byte("x")); nc.Flush()
      _, err := kv.Get(ctx, []string{"k0","k1","k2","k3"}[i])
      t.Logf("domain=%q %s stored=%v err=%v", domain, sub, err == nil, err)
    }
    info, _ := os.GetInfo(ctx, "doc")
    msub := "$O.CONTENT.M.ZG9j"
    nc.Publish(msub, []byte("{}")); nc.Flush()
    v, err := os.GetString(ctx, "doc")
    t.Logf("domain=%q object after publish to %s (nuid %s): %q err=%v", domain, msub, info.NUID, v, err)
    _, err = os.PutString(ctx, "doc2", "hello"); i2, _ := os.GetInfo(ctx, "doc2")
    nc.Publish("$O.CONTENT.C."+i2.NUID, []byte("extra")); nc.Flush()
    v, err = os.GetString(ctx, "doc2")
    t.Logf("domain=%q object after chunk publish: %q err=%v", domain, v, err)
    if domain != "" { nc.Close(); s.Shutdown(); continue }
    js.CreateStream(ctx, jetstream.StreamConfig{Name: "A", Subjects: []string{"b.>"}})
    sub, _ := nc.SubscribeSync("a.>")
    for _, subj := range []string{"a..b", "a.", "a.*.b", "a.>", "a.x*", ".a"} {
      err := nc.Publish(subj, []byte("x")); nc.Flush()
      m, e2 := sub.NextMsg(200*time.Millisecond)
      got := ""; if m != nil { got = m.Subject }
      t.Logf("core %q pub err=%v delivered=%q %v lasterr=%v", subj, err, got, e2, nc.LastError())
    }
    for _, subj := range []string{"b..b", "b.", "b.*.b", "b.>", "b.x*", "b.ok"} {
      c, cancel := context.WithTimeout(ctx, time.Second)
      _, err := js.Publish(c, subj, []byte("x")); cancel()
      t.Logf("stream %q err=%v", subj, err)
    }
    nc.Close(); s.Shutdown()
  }
}
```

## A running graph-ingest, and an output port

```text
envelope publish err=<nil>
after envelope: get err=<nil>
product delete publish err=<nil>
after product delete with triples off: get err=nats: key not found
KV publish err=<nil>
stored rev 4 (created 3): {"entity_id":"c360.platform1.robotics.mav1.drone.001","subject":"graph.mutation.entity.delete","timestamp":"x","source":"rule_engine","properties":null}
graph-ingest read err=graph_state_reset_required: noncanonical_entity_id: entity c360.platform1.robotics.mav1.drone.001: entity state contract violation: id
start err=<nil>
stored {"rule_id":"acted","pack_id":"test-pack","entity_id":"c360.platform1.robotics.mav1.drone.001","event_type":"triggered","timestamp":"2026-12-26T11:56:56.937867Z"}
```

```go
//go:build integration

package rule

import (
  "encoding/json"
  "testing"
  "time"

  "github.com/nats-io/nats.go/jetstream"
  "github.com/stretchr/testify/require"

  "github.com/c360studio/semengine/graph"
  "github.com/c360studio/semengine/metric"
)

func TestProbeMutation(t *testing.T) {
  declareTestPredicates()
  stack := startGraphStack(t)
  id := droneID(t)
  rev := stack.create(t, id)
  js, err := stack.client.JetStream()
  require.NoError(t, err)
  kv, err := js.KeyValue(t.Context(), "ENTITY_STATES")
  require.NoError(t, err)
  pub, err := newNATSPublisher(stack.client, nil, metric.NewMetricsRegistry().CoreMetrics().MessagesPublished.WithLabelValues("a","b"))
  require.NoError(t, err)
  out := &ruleOutputs{ruleID: "r", publisher: pub}
  // the built-in envelope on the delete subject
  env, _ := json.Marshal(publishEnvelope{EntityID: id, Subject: "graph.mutation.entity.delete", Timestamp: "x", Source: "rule_engine"})
  t.Logf("envelope publish err=%v", out.Publish(t.Context(), "graph.mutation.entity.delete", env))
  time.Sleep(300 * time.Millisecond)
  _, err = kv.Get(t.Context(), id)
  t.Logf("after envelope: get err=%v", err)
  req, _ := json.Marshal(graph.DeleteEntityRequest{EntityID: id, ExpectedRevision: rev})
  t.Logf("product delete publish err=%v", out.Publish(t.Context(), "graph.mutation.entity.delete", req))
  time.Sleep(300 * time.Millisecond)
  _, err = kv.Get(t.Context(), id)
  t.Logf("after product delete with triples off: get err=%v", err)

  rev = stack.create(t, id)
  t.Logf("KV publish err=%v", out.Publish(t.Context(), "$KV.ENTITY_STATES."+id, env))
  time.Sleep(300 * time.Millisecond)
  e, err := kv.Get(t.Context(), id)
  require.NoError(t, err)
  t.Logf("stored rev %d (created %d): %s", e.Revision(), rev, e.Value())
  _, err = stack.reader.ReadExactEntity(t.Context(), id)
  t.Logf("graph-ingest read err=%v", err)
}

func TestProbeRuleEventsPort(t *testing.T) {
  rig := newRig(t)
  kv, err := rig.js.CreateOrUpdateKeyValue(t.Context(), jetstream.KeyValueConfig{Bucket: "PROBE_X"})
  require.NoError(t, err)
  rig.p = rig.build(t, testPackID, nil, map[string]any{"ports": map[string]any{
    "inputs": []any{streamPort("in", "rule.input.events", nil)}, "outputs": []any{eventsOutput("$KV.PROBE_X.evt")},
  }}, scriptRule("acted", "acted", ""))
  t.Logf("start err=%v", rig.p.Start(t.Context()))
  seq := rig.publish(t, "rule.input.events", wireMessage(t, levelFor(droneID(t), 5)))
  rig.awaitAcked(t, "in", seq)
  e, err := kv.Get(t.Context(), "evt")
  if err == nil { t.Logf("stored %s", e.Value()) } else { t.Logf("get err=%v", err) }
}
```
