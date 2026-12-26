# Probes

Run on 2026-12-26 at `17bd6116` with nats-server 2.15.3 (the pinned test image) and nats.go v1.56.0. Each file was
compiled in with `go test -overlay`, not added to the tree. Lines are trimmed.

## What a `rule_events` port reaches

One rule fires once; `kept` is a key and `doc` an object stored before.

```text
nats      $KV.PROBE_X.evt                       start err=<nil>  evt = {"rule_id":"acted","pack_id":"test-pack",...}
jetstream $KV.PROBE_X.evt                       start err=<nil>  evt = {"rule_id":"acted","pack_id":"test-pack",...}
nats      $O.PROBE_O.M.ZG9j                     start err=<nil>  object "" err=nats: object-store meta information invalid
nats      $JS.API.STREAM.PURGE.KV_PROBE_X       start err=<nil>  kept err=<nil>
jetstream $JS.API.STREAM.PURGE.KV_PROBE_X       start err=<nil>  kept err=<nil>
jetstream $JS.API.STREAM.DELETE.KV_PROBE_X      start err=<nil>  kept err=<nil>
```

The three `$JS.API` rows were read after twenty stream lookups. Why the server left the bucket alone was not looked into.
The code below is the second run; the first had the first three rows and no lookups.

```go
//go:build integration

package rule

import (
  "testing"

  "github.com/nats-io/nats.go/jetstream"
  "github.com/stretchr/testify/require"
)

func TestProbeOutputPort(t *testing.T) {
  in := streamPort("in", "rule.input.events", nil)
  for _, tc := range []struct{ kind, subject string }{
    {"nats", "$JS.API.STREAM.PURGE.KV_PROBE_X"},
    {"jetstream", "$JS.API.STREAM.PURGE.KV_PROBE_X"},
    {"jetstream", "$JS.API.STREAM.DELETE.KV_PROBE_X"},
  } {
    t.Run(tc.kind+" "+tc.subject, func(t *testing.T) {
      rig := newRig(t)
      js, err := rig.client.JetStream()
      require.NoError(t, err)
      kv, err := js.CreateKeyValue(t.Context(), jetstream.KeyValueConfig{Bucket: "PROBE_X"})
      require.NoError(t, err)
      _, err = kv.PutString(t.Context(), "kept", "before")
      require.NoError(t, err)
      obj, err := js.CreateObjectStore(t.Context(), jetstream.ObjectStoreConfig{Bucket: "PROBE_O"})
      require.NoError(t, err)
      _, err = obj.PutString(t.Context(), "doc", "hello")
      require.NoError(t, err)
      cfg := map[string]any{"kind": tc.kind, "subject": tc.subject}
      if tc.kind == "jetstream" {
        cfg = map[string]any{"kind": tc.kind, "stream_name": "KV_PROBE_X", "subjects": []string{tc.subject}}
      }
      rig.p = rig.build(t, testPackID, nil, map[string]any{"ports": map[string]any{
        "inputs": []any{in}, "outputs": []any{map[string]any{"name": "rule_events", "config": cfg}},
      }}, scriptRule("acted", "acted", ""))
      t.Logf("start err=%v", rig.p.Start(t.Context()))
      last := rig.publish(t, "rule.input.events", wireMessage(t, levelFor(droneID(t), 5)))
      rig.awaitAcked(t, "in", last)
      require.NoError(t, rig.client.GetConnection().Flush())
      e, err := kv.Get(t.Context(), "evt")
      if err == nil {
        t.Logf("evt = %s", e.Value())
      } else {
        t.Logf("evt err=%v", err)
      }
      for i := 0; i < 20; i++ { // each STREAM.INFO goes through the same API queue
        _, _ = js.Stream(t.Context(), "KV_PROBE_X")
      }
      _, err = kv.Get(t.Context(), "kept")
      t.Logf("kept err=%v", err)
      v, err := obj.GetString(t.Context(), "doc")
      t.Logf("object %q err=%v", v, err)
    })
  }
}
```

## What the offline check says today

`one` is a rule processor (`rule_events`) or an object store (`stored`); both gave the same result.

```text
nats      $KV.PROBE_X.evt                                  no error
jetstream $KV.ENTITY_STATES.>  (no stream_name)            config_invalid: stream "$KV" ... missing max_age, max_bytes, discard
jetstream $KV.ENTITY_STATES.a  stream_name KV_ENTITY_STATES  config_invalid: ... is the backing stream for KV bucket "ENTITY_STATES"
jetstream $KV.ENTITY_STATES.a  stream_name X, declared     no error
nats      graph.mutation.entity.delete                     connection_pattern_error
jetstream graph.mutation.entity.delete                     config_invalid, connection_pattern_error, reserved_subject_capture
nats      a..b                                             malformed_subject
```

With a candidate check in `resolveAndProjectPort`, the four `$KV` rows gave `config_invalid` and
`port_declaration_error`, and the same ports on a disabled component gave no error.

## The candidate check against the existing tests

`go test -overlay <candidate> ./...` and, with `-tags integration`, `./processor/... ./storage/... ./service/...
./gateway/... ./output/... ./config/... ./composition/... ./internal/smoke/...` reported no failure.

## Consumers

Searched on 2026-12-26 in the local checkouts of semsource, semconnect, semteams, semboids, semmachina and bbops, `.go`,
`.json`, `.yaml` and `.yml` files, for a `subject` or `subjects` value that starts with `$`. The hits are rule actions
that fill the subject of a triple (`$entity.id`), not ports. The checkouts' commits were not recorded.
