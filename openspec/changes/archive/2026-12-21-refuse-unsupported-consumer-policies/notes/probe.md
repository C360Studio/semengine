# Probe: what the pinned server does today

Run on 2026-12-21 at base `de04db2b`, nats-server v2.15.3 (the `natsfixture` image), nats.go v1.56.0:
`go test -tags integration -run TestProbe1041 -v -count=1 ./natsclient/`. The test file was temporary and is not
committed; its source and output follow. Each case calls one entry path with `AutoCreate` set, then asks the server
whether the stream and the consumer exist. (`class=transient` on a nil error is `errs.Classify`'s default, not a
finding.)

## Source

```go
package natsclient

import (
    "context"
    "errors"
    "testing"

    "github.com/nats-io/nats.go/jetstream"
    "github.com/stretchr/testify/require"

    "github.com/c360studio/semengine/pkg/errs"
)

// Probe for #1041/#1042 at the pinned nats-server and nats.go.
func TestProbe1041(t *testing.T) {
    ctx := t.Context()
    client, err := NewClient(startFixture(t).URL())
    require.NoError(t, err)
    require.NoError(t, client.Connect(ctx))
    defer closeClient(t, client)
    js, err := client.JetStream()
    require.NoError(t, err)

    for _, tc := range []struct{ name, deliver, ack string }{
        {"by_start_time", "by_start_time", ""},
        {"deliver_typo", "nwe", ""},
        {"ack_typo", "", "bogus"},
    } {
        t.Run(tc.name, func(t *testing.T) {
            stream := "PROBE_" + tc.name
            subject := "probe." + tc.name
            for i, call := range []string{"port", "internal"} {
                name := stream + "_" + call
                cfg := StreamConsumerConfig{
                    StreamName: name, ConsumerName: "c", FilterSubject: subject + "." + call,
                    DeliverPolicy: tc.deliver, AckPolicy: tc.ack, AutoCreate: true,
                    AutoCreateConfig: &StreamAutoCreateConfig{Subjects: []string{subject + "." + call + ".>", subject + "." + call}, Storage: "memory", MaxAge: testStreamMaxAge, MaxBytes: testStreamMaxBytes},
                }
                var h jetstream.ConsumeContext
                var cerr error
                if i == 0 {
                    h, cerr = client.ConsumeStreamWithConfig(ctx, PortConsumerContext{Component: "probe", Port: "p"}, cfg, func(context.Context, jetstream.Msg) {})
                } else {
                    h, cerr = client.ConsumeInternalStreamWithConfig(ctx, cfg, func(context.Context, jetstream.Msg) {})
                }
                var apiErr *jetstream.APIError
                code := 0
                if errors.As(cerr, &apiErr) {
                    code = int(apiErr.ErrorCode)
                }
                t.Logf("%s/%s: err=%v class=%v apicode=%d", tc.name, call, cerr, errs.Classify(cerr), code)
                if h != nil {
                    drainNativeConsume(t, h)
                }
                _, serr := js.Stream(ctx, name)
                t.Logf("%s/%s: stream exists after call: %v", tc.name, call, serr == nil)
                if cons, e := js.Consumer(ctx, name, "c"); e == nil {
                    info, _ := cons.Info(ctx)
                    t.Logf("%s/%s: consumer deliver=%v ack=%v", tc.name, call, info.Config.DeliverPolicy, info.Config.AckPolicy)
                } else {
                    t.Logf("%s/%s: no consumer: %v", tc.name, call, e)
                }
            }
        })
    }
}
```

## Output

```text
zz_probe_1041_integration_test.go:53: by_start_time/port: err=Client.ConsumeStreamWithConfig: consumer policy operation failed failed: nats: API error: code=400 err_code=10094 description=consumer delivery policy is deliver by start time, but optional start time is not set class=transient apicode=10094
zz_probe_1041_integration_test.go:58: by_start_time/port: stream exists after call: true
zz_probe_1041_integration_test.go:63: by_start_time/port: no consumer: nats: API error: code=404 err_code=10014 description=consumer not found
zz_probe_1041_integration_test.go:53: by_start_time/internal: err=Client.ConsumeInternalStreamWithConfig: consumer policy operation failed failed: nats: API error: code=400 err_code=10094 description=consumer delivery policy is deliver by start time, but optional start time is not set class=transient apicode=10094
zz_probe_1041_integration_test.go:58: by_start_time/internal: stream exists after call: true
zz_probe_1041_integration_test.go:63: by_start_time/internal: no consumer: nats: API error: code=404 err_code=10014 description=consumer not found
zz_probe_1041_integration_test.go:53: deliver_typo/port: err=<nil> class=transient apicode=0
zz_probe_1041_integration_test.go:58: deliver_typo/port: stream exists after call: true
zz_probe_1041_integration_test.go:61: deliver_typo/port: consumer deliver=all ack=AckExplicit
zz_probe_1041_integration_test.go:53: deliver_typo/internal: err=<nil> class=transient apicode=0
zz_probe_1041_integration_test.go:58: deliver_typo/internal: stream exists after call: true
zz_probe_1041_integration_test.go:61: deliver_typo/internal: consumer deliver=all ack=AckExplicit
zz_probe_1041_integration_test.go:53: ack_typo/port: err=<nil> class=transient apicode=0
zz_probe_1041_integration_test.go:58: ack_typo/port: stream exists after call: true
zz_probe_1041_integration_test.go:61: ack_typo/port: consumer deliver=all ack=AckExplicit
zz_probe_1041_integration_test.go:53: ack_typo/internal: err=<nil> class=transient apicode=0
zz_probe_1041_integration_test.go:58: ack_typo/internal: stream exists after call: true
zz_probe_1041_integration_test.go:61: ack_typo/internal: consumer deliver=all ack=AckExplicit
```

## What it shows

- `by_start_time` with no start time: refused by the server with error 10094 at both paths, classed transient by
  `ClassifyConsumerPolicyError`; the stream the call auto-created exists afterwards; no consumer.
- A misspelled delivery name (`nwe`) or ack name (`bogus`): no error; the stream is created and the consumer has
  `deliver=all`, `ack=AckExplicit`.
