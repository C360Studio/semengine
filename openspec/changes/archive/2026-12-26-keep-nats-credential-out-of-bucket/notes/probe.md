# Probe: what a start from stored settings connects with

Run on 2026-12-26 at `17bd6116` (unchanged code) on the pinned NATS image, whose fixture requires a token in the URL's user
part. Each case starts a `config.Manager` over the bucket, then dials the URLs `GetConfig` returns with a new client.
A `user:password` URL was not run; the token stands in for it.

```text
1 first boot
  stored nats: {"urls":["nats://<TOKEN>@localhost:59878"],"jetstream":{"enabled":false}}
  effective urls: nats://<TOKEN>@localhost:59878
  a client dialling them: connected
2 second boot, same version
  stored nats: {"urls":["nats://<TOKEN>@localhost:59878"],"jetstream":{"enabled":false}}
  effective urls: nats://<TOKEN>@localhost:59878
  a client dialling them: connected
3 stored without the user part
  stored nats: {"urls":["nats://localhost:59878"],"jetstream":{"enabled":true}}
  effective urls: nats://localhost:59878
  a client dialling them: Client.Connect: establish connection failed: nats: Authorization Violation
4 stored without urls
  stored nats: {"jetstream":{"enabled":true}}
  effective urls: nats://<TOKEN>@localhost:59878
  a client dialling them: connected
5 stored holds a credential since replaced
  stored nats: {"urls":["nats://rotated-away@localhost:59878"],"jetstream":{"enabled":true}}
  effective urls: nats://rotated-away@localhost:59878
  a client dialling them: Client.Connect: establish connection failed: nats: Authorization Violation
6 after overwriting nats without it: 4 versions kept, 1 hold the credential
7 after a purge of the key: 1 versions kept, 0 hold the credential
8 start after the purge: effective urls nats://<TOKEN>@localhost:59878, dial <nil>
```

The purge used the Go client (`KeyValue.Purge`), not the `nats` command line tool, which is not installed here.

## The probe

Compiled into `package config` with `go test -tags integration -overlay`, so nothing in the tree changed.

```go
//go:build integration

package config

import (
    "net/url"
    "strings"
    "testing"

    "github.com/nats-io/nats.go/jetstream"
    "github.com/stretchr/testify/require"

    "github.com/c360studio/semengine/natsclient"
)

func probeDial(t *testing.T, urls []string) error {
    c, err := natsclient.NewClient(strings.Join(urls, ","), natsclient.WithMaxReconnects(0))
    if err != nil {
        return err
    }
    defer func() { _ = c.Close(t.Context()) }()
    return c.Connect(t.Context())
}

func TestProbe1149(t *testing.T) {
    ctx := testContext(t)
    tc := fixtureClient(t)
    server := tc.URLs()
    u, err := url.Parse(server)
    require.NoError(t, err)
    secret := u.User.Username()
    require.NotEmpty(t, secret)
    bare := *u
    bare.User = nil
    hide := func(s string) string { return strings.ReplaceAll(s, secret, "<TOKEN>") }
    file := func(v string) *Config {
        c := arbitrationConfig(v, nil, nil)
        c.NATS.URLs = []string{server}
        return c
    }
    start := func(v string) *Manager {
        m, err := NewConfigManager(file(v), tc, nil)
        require.NoError(t, err)
        require.NoError(t, m.Start(ctx))
        require.NoError(t, m.Stop(t.Context()))
        return m
    }
    report := func(what string, m *Manager) {
        urls := m.GetConfig().Get().NATS.URLs
        stored := bucketEntries(t, ctx, tc, m.bucketName)["nats"]
        err := probeDial(t, urls)
        msg := "connected"
        if err != nil {
            msg = err.Error()
        }
        t.Logf("%s\n  stored nats: %s\n  effective urls: %s\n  a client dialling them: %s", what, hide(stored), hide(strings.Join(urls, ",")), hide(msg))
    }
    m := start("1.0.0")
    report("1 first boot", m)
    report("2 second boot, same version", start("1.0.0"))
    kv := directBucket(t, ctx, m)
    put := func(v string) { _, err := kv.Put(ctx, "nats", []byte(v)); require.NoError(t, err) }
    put(`{"urls":["` + bare.String() + `"],"jetstream":{"enabled":true}}`)
    report("3 stored without the user part", start("1.0.0"))
    put(`{"jetstream":{"enabled":true}}`)
    report("4 stored without urls", start("1.0.0"))
    old := bare
    old.User = url.User("rotated-away")
    put(`{"urls":["` + old.String() + `"],"jetstream":{"enabled":true}}`)
    report("5 stored holds a credential since replaced", start("1.0.0"))
    history := func(what string) {
        h, err := kv.History(ctx, "nats")
        require.NoError(t, err)
        n := 0
        for _, e := range h {
            if strings.Contains(string(e.Value()), secret) {
                n++
            }
        }
        t.Logf("%s: %d versions kept, %d hold the credential", what, len(h), n)
    }
    history("6 after overwriting nats without it")
    require.NoError(t, kv.Purge(ctx, "nats"))
    history("7 after a purge of the key")
    _, err = kv.Get(ctx, "nats")
    require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
    m, err = NewConfigManager(file("1.0.0"), tc, nil)
    require.NoError(t, err)
    require.NoError(t, m.Start(ctx))
    t.Logf("8 start after the purge: effective urls %s, dial %v", hide(strings.Join(m.GetConfig().Get().NATS.URLs, ",")), probeDial(t, m.GetConfig().Get().NATS.URLs))
    require.NoError(t, m.Stop(t.Context()))
}
```
