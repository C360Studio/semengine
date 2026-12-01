# Probe: the rules family's initial snapshot under concurrent writes

> **Superseded conclusion.** The completion rule this note proposed (marker plus an entry at or past the family's last
> sequence read after the watch opened) is refuted: the design judge's backlog witness (PR #827 comment 7324670927)
> declares it complete while a continuously present member is missing. The check the design now uses, and its
> qualification, are in `notes/probe-boot-cut.md` (P13-P17). P10's measurement of the raw marker still stands.

Question: when the config manager opens the family watch `rules.*` on the configuration bucket (History 5) while
another writer overwrites and deletes members, is the watch's end-of-snapshot marker a safe sign that every member has
been delivered, and can a stale value replace a newer one? If the marker is not safe, which rule is?

Run on 2026-12-01 at base `0420a32d`, Go 1.26.11 darwin/arm64, nats.go v1.55.0 (`go.mod`), against the repository's
pinned server `nats:2.15.0-alpine@sha256:ac8f88a6494bffc2c2a5289a0ca61cb28a9145c11ba5677cf24265d07f46d8d4`
(`internal/harness/natsfixture/nats-image`), through the package's shared fixture. To reproduce, save the file below as
`config/zz_probe12_boot_integration_test.go` and run
`go test -tags integration -run TestProbe12 -v -count=1 -timeout 9m ./config/`; delete it after. It is not kept in
the tree: it measures the library and the server.

Each of 2,000 runs opens the watch while one goroutine puts `rules.a` in a loop and, every third put, deletes and
re-puts `rules.b`. `rules.c` and `rules.e` are never written during the run; `rules.d` is deleted before it. Right after
opening the watch the probe reads the family's last stream sequence with `GetLastMsgForSubject("$KV.<bucket>.rules.*")`.

| Probe | Result |
| --- | --- |
| P10 | The marker is **not** safe. In 23 of 2,000 runs the entries before the marker left out `rules.a`, a member that existed for the whole run; it arrived after the marker. Untouched members were never left out (0). An earlier run of the same check: 24 of 2,000. |
| P10 | Delivery order never put an older revision of a member after a newer one (0 of 2,000 runs, before or after the marker), and applying every entry in delivery order always reached the bucket's final state (0 mismatches). |
| P10 | The completion rule (the marker has come, and an entry at or past the last family sequence read after the watch opened has been delivered) left nothing out (0 of 2,000) and saw no stale value (0). |
| P11 | For a family with no message, the lookup returns `jetstream.ErrMsgNotFound` (`code=404 err_code=10037`): the family is complete at the marker. |
| P12 | For a family whose last message is a delete, the lookup returns the delete marker's sequence, and the watch delivers that delete with that revision. |

## zz_probe12_boot_integration_test.go

```go
//go:build integration

package config

import (
    "context"
    "errors"
    "strconv"
    "sync"
    "sync/atomic"
    "testing"
    "time"

    "github.com/nats-io/nats.go/jetstream"
    "github.com/stretchr/testify/require"

    "github.com/c360studio/semengine/natsclient"
)

type seen struct {
    value    string
    revision uint64
    deleted  bool
}

// TestProbe12BootBoundary opens the family watch ("rules.*") on the real
// configuration bucket (History 5) many times while one writer overwrites
// rules.a and deletes and re-puts rules.b, and checks what the watch's
// initial snapshot (entries before the nil marker) and the live entries
// after it deliver.
func TestProbe12BootBoundary(t *testing.T) {
    tc := fixtureClient(t)
    ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
    defer cancel()
    manager := newIdentityManager(t, tc, "acme", "dep")
    require.NoError(t, manager.Start(ctx))
    defer stopManager(t, manager)
    store := mustStore(t, manager)
    for _, k := range []string{"a", "b", "c", "d", "e"} {
        _, err := store.Put(ctx, "rules."+k, []byte("0"))
        require.NoError(t, err)
    }
    require.NoError(t, store.Delete(ctx, "rules.d"))

    js, err := tc.JetStream()
    require.NoError(t, err)
    stream, err := js.Stream(ctx, "KV_"+manager.bucketName)
    require.NoError(t, err)
    const runs = 2000
    var ruleOmitted, ruleStale, ruleEmptyLast int
    var omittedA, omittedUntouched, staleAfterNewer, finalMismatch, bDeletedInitial int
    var counter atomic.Int64
    for run := 0; run < runs; run++ {
        stop := make(chan struct{})
        var wg sync.WaitGroup
        var writes atomic.Int64
        wg.Add(1)
        go func() {
            defer wg.Done()
            for i := 0; ; i++ {
                select {
                case <-stop:
                    return
                default:
                }
                n := strconv.FormatInt(counter.Add(1), 10)
                if _, err := store.Put(ctx, "rules.a", []byte(n)); err != nil {
                    return
                }
                writes.Add(1)
                if i%3 == 0 {
                    if err := store.Delete(ctx, "rules.b"); err != nil {
                        return
                    }
                    if _, err := store.Put(ctx, "rules.b", []byte(n)); err != nil {
                        return
                    }
                    writes.Add(2)
                }
            }
        }()
        // Let the writer get going before the watch opens.
        for writes.Load() < 3 {
        }
        watcher, err := store.Watch(ctx, "rules.*")
        require.NoError(t, err)
        // The completion rule: the family's last stream sequence, read once
        // after the watch opened; the set is complete once the marker has come
        // and an entry at or past that sequence has been delivered.
        last, err := stream.GetLastMsgForSubject(ctx, "$KV."+manager.bucketName+".rules.*")
        var lastSeq uint64
        if err == nil {
            lastSeq = last.Sequence
        } else if errors.Is(err, jetstream.ErrMsgNotFound) {
            ruleEmptyLast++
        } else {
            require.NoError(t, err)
        }
        // all is every entry in delivery order; pre is those before the marker.
        type delivered struct {
            key string
            s   seen
        }
        var all []delivered
        preCount, markerSeen := -1, false
        ruleDoneAt := -1 // index in all after which the completion rule holds
        if lastSeq == 0 {
            ruleDoneAt = 0
        }
        for !(markerSeen && ruleDoneAt >= 0) {
            e := <-watcher.Updates()
            if e == nil {
                markerSeen = true
                preCount = len(all)
                continue
            }
            all = append(all, delivered{e.Key(), seen{string(e.Value()), e.Revision(), e.Operation() != jetstream.KeyValuePut}})
            if ruleDoneAt < 0 && e.Revision() >= lastSeq {
                ruleDoneAt = len(all)
            }
        }
        close(stop)
        wg.Wait()
        fold := func(entries []delivered) (map[string]seen, bool) {
            m, stale := map[string]seen{}, false
            for _, d := range entries {
                if d.s.revision < m[d.key].revision {
                    stale = true
                }
                m[d.key] = d.s
            }
            return m, stale
        }
        initial, staleInitial := fold(all[:preCount])
        ruleSet, staleRule := fold(all[:ruleDoneAt])
        if staleInitial || staleRule {
            ruleStale++
        }
        if _, ok := initial["rules.a"]; !ok {
            omittedA++
        }
        for _, k := range []string{"rules.c", "rules.e"} {
            if _, ok := initial[k]; !ok {
                omittedUntouched++
            }
        }
        for _, k := range []string{"rules.a", "rules.c", "rules.e"} {
            if _, ok := ruleSet[k]; !ok {
                ruleOmitted++
            }
        }
        if s, ok := initial["rules.b"]; ok && s.deleted {
            bDeletedInitial++
        }
        // Final state, then read live entries until each key reaches it.
        final := map[string]uint64{}
        for _, k := range []string{"rules.a", "rules.b"} {
            entry, err := store.Get(ctx, k)
            var rev uint64
            if err == nil {
                rev = entry.Revision
            } else if !errors.Is(err, natsclient.ErrKVKeyNotFound) {
                require.NoError(t, err)
            }
            final[k] = rev
        }
        applied, staleAll := fold(all)
        if staleAll {
            staleAfterNewer++
        }
        deadline := time.After(10 * time.Second)
        for applied["rules.a"].revision < final["rules.a"] || (final["rules.b"] > 0 && applied["rules.b"].revision < final["rules.b"]) {
            select {
            case e := <-watcher.Updates():
                if e == nil {
                    continue
                }
                k := e.Key()
                if e.Revision() < applied[k].revision {
                    staleAfterNewer++
                }
                applied[k] = seen{string(e.Value()), e.Revision(), e.Operation() != jetstream.KeyValuePut}
            case <-deadline:
                finalMismatch++
                goto done
            }
        }
    done:
        require.NoError(t, watcher.Stop())
    }
    t.Logf("completion rule: omitted=%d stale=%d emptyFamilyLast=%d", ruleOmitted, ruleStale, ruleEmptyLast)
    t.Logf("runs=%d writes=%d omittedA=%d omittedUntouched=%d bDeletedInInitial=%d staleAfterNewer=%d finalMismatch=%d",
        runs, counter.Load(), omittedA, omittedUntouched, bDeletedInitial, staleAfterNewer, finalMismatch)
}

// TestProbe12EmptyAndDeletedFamily checks the last-sequence lookup the
// completion rule relies on, for an empty family and for a family whose last
// message is a delete marker.
func TestProbe12EmptyAndDeletedFamily(t *testing.T) {
    tc := fixtureClient(t)
    ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
    defer cancel()
    manager := newIdentityManager(t, tc, "acme", "dep")
    require.NoError(t, manager.Start(ctx))
    defer stopManager(t, manager)
    store := mustStore(t, manager)
    js, err := tc.JetStream()
    require.NoError(t, err)
    stream, err := js.Stream(ctx, "KV_"+manager.bucketName)
    require.NoError(t, err)
    subject := "$KV." + manager.bucketName + ".rules.*"
    _, err = stream.GetLastMsgForSubject(ctx, subject)
    t.Logf("P11 empty family: err=%v isErrMsgNotFound=%v", err, errors.Is(err, jetstream.ErrMsgNotFound))
    _, err = store.Put(ctx, "rules.x", []byte("1"))
    require.NoError(t, err)
    require.NoError(t, store.Delete(ctx, "rules.x"))
    last, err := stream.GetLastMsgForSubject(ctx, subject)
    require.NoError(t, err)
    watcher, err := store.Watch(ctx, "rules.*")
    require.NoError(t, err)
    defer func() { require.NoError(t, watcher.Stop()) }()
    e := <-watcher.Updates()
    t.Logf("P12 deleted-only family: last seq=%d; first watch entry op=%v revision=%d", last.Sequence, e.Operation(), e.Revision())
}
```

## Output

```text
zz_probe12_boot_integration_test.go:191: completion rule: omitted=0 stale=0 emptyFamilyLast=0
zz_probe12_boot_integration_test.go:192: runs=2000 writes=7918 omittedA=23 omittedUntouched=0 bDeletedInInitial=0 staleAfterNewer=0 finalMismatch=0
ok   github.com/c360studio/semengine/config 4.562s
zz_probe12_boot_integration_test.go:213: P11 empty family: err=nats: API error: code=404 err_code=10037 description=message not found isErrMsgNotFound=true
zz_probe12_boot_integration_test.go:223: P12 deleted-only family: last seq=6; first watch entry op=KeyValueDeleteOp revision=6
ok   github.com/c360studio/semengine/config 0.671s
```

The first version of this probe (marker only, no completion rule) reported `omittedA=24` of 2,000 with the other
counts 0.
