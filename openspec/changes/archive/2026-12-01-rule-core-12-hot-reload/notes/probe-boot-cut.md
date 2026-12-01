# Probe: a boot-only completeness check for the rules family

Question (design judge, round 2, PR #827 comment 7324670927): does this check either establish a complete initial set
of the `rules` family or fail startup, at the pinned versions, including on the judge's backlogged witness?

The check: read the family's last stream sequence S1 (`GetLastMsgForSubject("$KV.<bucket>.rules.*")`, 0 when the
family has no message) **before** opening the watch `rules.*`; consume the watch's entries up to its nil marker,
folding puts and deletes into a desired map; then read the family's last sequence S2. The set is declared complete only
when the marker came and S1 = S2. Otherwise startup fails.

Run on 2026-12-01 at base `0420a32d` (PR head `40db0d0b`), Go 1.26.11 darwin/arm64, nats.go v1.55.0 (`go.mod`),
against the pinned server `nats:2.15.0-alpine@sha256:ac8f88a6494bffc2c2a5289a0ca61cb28a9145c11ba5677cf24265d07f46d8d4`
(`internal/harness/natsfixture/nats-image`), on the real configuration bucket (History 5) through the package's shared
fixture. To reproduce, save the file below as `config/zz_probe12_cut_integration_test.go` and run
`go test -tags integration -run TestProbe12Cut -v -count=1 -timeout 25m ./config/`; delete it after. It is not kept
in the tree: it measures the library and the server, not SemEngine code.

**The oracle.** One writer per test records every acknowledged write: a put with the revision `Put` returned, a delete
with the revision of the key's delete marker, read right after the delete (that writer is the key's only writer, and
the probe checks the marker's `KV-Operation` is `DEL`). The desired state at a sequence is the fold of every recorded
write at or below it, deleted members absent. A complete verdict is compared with the state at S1.

## Measurements

| Probe | Case | Result (three runs where repeated) |
| --- | --- | --- |
| P13 | The judge's witness: 768 members of 64 KiB, `x = invalid`, `tail`; S1; open the watch; put `other`, then `x` six times, before draining | `s1=774 s2=781 marker=true entriesAtMarker=770 xAtMarker=false`: the raw marker omits `x`, as the judge saw; the check's verdict is **startup fails**. Same in all three runs. |
| P14 | A stable populated family: the same 768 members, `x`, `tail`, ten members put then deleted, one pad deleted; 50 snapshots, no writer | 50 of 50 complete; 50 of 50 equal the oracle's state at S1 (769 members). |
| P15 | An empty family | `s1=0 s2=0 marker=true entries=0`: complete, empty. |
| P16 | 2,000 snapshots while one writer makes bursts of 1-12 puts and deletes over 8 members with 0-3 ms pauses | complete 925 / 913 / 936, startup fails 1,075 / 1,087 / 1,064, **complete verdicts differing from the oracle: 0 / 0 / 0**. Writes 3,803 / 3,795 / 3,815. Among the failures, 832 / 819 / 786 raw marker sets differed from the state at S2. |
| P17 | The watch stopped before its marker, on the backlogged family | the updates channel closed with no marker (`marker=false`): the path `config.Manager` reports as a lost watch; verdict startup fails. |

P16's seeds are logged (1796156879396648000, 1796156899767884000, 1796156903474389000); they fix the writer's sequence,
not its timing against the reader, so a run is not replayable from its seed.

## What the check guarantees, and what it does not

These are statements about the check, separate from the counts above:

- **Complete when S1 = S2.** A family write gives the stream a new, higher sequence, so S1 = S2 means no family write
  landed between the two reads. The watch was opened after S1, so it starts from the state at S1; with no family
  write in the interval nothing removes a message it is to deliver (the configuration bucket has no age or TTL limit,
  and history pruning happens only on a write), and its marker comes after the last initial entry. P14-P16 found no
  counterexample; P13 is refused.
- **Fails closed otherwise.** Any family write in the interval, including one that only overwrites or deletes, fails
  startup. A writer active at boot can therefore fail a boot that would have been correct (P16: about half the runs
  under a continuous writer); restarting takes a fresh snapshot.
- **Not covered:** removing messages from the stream outside the KV API (an operator's `nats stream purge` or
  `rmm`), which can change the family without a new sequence. The configuration bucket is the deployment's own, so
  this is an operator act, named in the docs.

## zz_probe12_cut_integration_test.go

```go
//go:build integration

package config

import (
    "bytes"
    "context"
    "errors"
    "fmt"
    "math/rand"
    "sync"
    "testing"
    "time"

    "github.com/nats-io/nats.go/jetstream"
    "github.com/stretchr/testify/require"

    "github.com/c360studio/semengine/natsclient"
)

// The check under qualification: read the family's last stream sequence (S1)
// before opening the watch, consume the watch's initial entries up to its nil
// marker, then read the family's last sequence again (S2). The snapshot is
// declared complete only when S1 == S2; otherwise startup fails.

type probeEnv struct {
    store  *natsclient.KVStore
    stream jetstream.Stream
    family string // "$KV.<bucket>.rules.*"
    bucket string
}

func newProbeEnv(t *testing.T, ctx context.Context) *probeEnv {
    t.Helper()
    tc := fixtureClient(t)
    manager := newIdentityManager(t, tc, "acme", "dep")
    require.NoError(t, manager.Start(ctx))
    t.Cleanup(func() { stopManager(t, manager) })
    js, err := tc.JetStream()
    require.NoError(t, err)
    stream, err := js.Stream(ctx, "KV_"+manager.bucketName)
    require.NoError(t, err)
    return &probeEnv{store: mustStore(t, manager), stream: stream,
        family: "$KV." + manager.bucketName + ".rules.*", bucket: manager.bucketName}
}

// lastSeq is the family's last stream sequence, 0 when it has no message.
func (e *probeEnv) lastSeq(ctx context.Context, subject string) (uint64, error) {
    msg, err := e.stream.GetLastMsgForSubject(ctx, subject)
    if errors.Is(err, jetstream.ErrMsgNotFound) {
        return 0, nil
    }
    if err != nil {
        return 0, err
    }
    return msg.Sequence, nil
}

// record is the independent record of acknowledged writes: every put and
// delete the test's one writer made, each with the revision the server gave it.
type record struct {
    mu  sync.Mutex
    ops []op
}

type op struct {
    key      string // member name, without "rules."
    value    []byte // nil for a delete
    revision uint64
}

func (r *record) add(o op) { r.mu.Lock(); r.ops = append(r.ops, o); r.mu.Unlock() }

// stateAt folds every acknowledged op with revision <= seq: the desired map at
// that stream sequence, deleted members absent.
func (r *record) stateAt(seq uint64) map[string][]byte {
    r.mu.Lock()
    defer r.mu.Unlock()
    latest := map[string]op{}
    for _, o := range r.ops {
        if o.revision <= seq && o.revision > latest[o.key].revision {
            latest[o.key] = o
        }
    }
    state := map[string][]byte{}
    for k, o := range latest {
        if o.value != nil {
            state[k] = o.value
        }
    }
    return state
}

func (e *probeEnv) put(ctx context.Context, r *record, key string, value []byte) error {
    rev, err := e.store.Put(ctx, "rules."+key, value)
    if err == nil && r != nil {
        r.add(op{key: key, value: value, revision: rev})
    }
    return err
}

// del deletes key and records the delete marker's revision: the writer is the
// key's only writer, so the key's last message right after the delete is it.
func (e *probeEnv) del(ctx context.Context, r *record, key string) error {
    if err := e.store.Delete(ctx, "rules."+key); err != nil {
        return err
    }
    msg, err := e.stream.GetLastMsgForSubject(ctx, "$KV."+e.bucket+".rules."+key)
    if err != nil {
        return err
    }
    if op := msg.Header.Get("KV-Operation"); op != "DEL" {
        return fmt.Errorf("last message of %s is %q, not a delete", key, op)
    }
    if r != nil {
        r.add(op{key: key, revision: msg.Sequence})
    }
    return nil
}

type cut struct {
    s1, s2   uint64
    marker   bool // false when the updates channel closed first
    desired  map[string][]byte
    complete bool // the check's verdict: S1 == S2 and the marker came
}

// snapshot runs the check. between, when set, runs after the watch opens and
// before any entry is read.
func (e *probeEnv) snapshot(t *testing.T, ctx context.Context, between func(jetstream.KeyWatcher)) cut {
    t.Helper()
    var c cut
    var err error
    c.s1, err = e.lastSeq(ctx, e.family)
    require.NoError(t, err)
    watcher, err := e.store.Watch(ctx, "rules.*")
    require.NoError(t, err)
    if between != nil {
        between(watcher)
    }
    c.desired = map[string][]byte{}
    for {
        var entry jetstream.KeyValueEntry
        var ok bool
        select {
        case entry, ok = <-watcher.Updates():
        case <-ctx.Done():
            t.Fatalf("no marker and no close before the context ended: %v", ctx.Err())
        }
        if !ok {
            break
        }
        if entry == nil {
            c.marker = true
            break
        }
        name := entry.Key()[len("rules."):]
        if entry.Operation() == jetstream.KeyValuePut {
            c.desired[name] = entry.Value()
        } else {
            delete(c.desired, name)
        }
    }
    c.s2, err = e.lastSeq(ctx, e.family)
    require.NoError(t, err)
    c.complete = c.marker && c.s1 == c.s2
    _ = watcher.Stop()
    return c
}

func sameState(a, b map[string][]byte) bool {
    if len(a) != len(b) {
        return false
    }
    for k, v := range a {
        if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
            return false
        }
    }
    return true
}

func backlog(t *testing.T, ctx context.Context, e *probeEnv, r *record) {
    t.Helper()
    pad := bytes.Repeat([]byte("p"), 64<<10)
    for i := 0; i < 768; i++ {
        require.NoError(t, e.put(ctx, r, fmt.Sprintf("pad%d", i), pad))
    }
    require.NoError(t, e.put(ctx, r, "x", []byte("invalid")))
    require.NoError(t, e.put(ctx, r, "tail", []byte("same")))
}

// P13: the judge's backlog witness, with S1 read before the watch opens.
func TestProbe12CutBacklogWitness(t *testing.T) {
    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
    defer cancel()
    e := newProbeEnv(t, ctx)
    r := &record{}
    backlog(t, ctx, e, r)
    var fence uint64
    c := e.snapshot(t, ctx, func(jetstream.KeyWatcher) {
        var err error
        fence, err = e.lastSeq(ctx, e.family) // the round-2 rule's fence
        require.NoError(t, err)
        require.NoError(t, e.put(ctx, r, "other", []byte("another")))
        for i := 0; i < 6; i++ {
            require.NoError(t, e.put(ctx, r, "x", []byte("invalid")))
        }
    })
    _, xAtMarker := c.desired["x"]
    t.Logf("P13 backlog witness: s1=%d fence=%d s2=%d marker=%v entriesAtMarker=%d xAtMarker=%v verdict=%s",
        c.s1, fence, c.s2, c.marker, len(c.desired), xAtMarker, verdict(c))
    require.False(t, c.complete && !xAtMarker, "a complete verdict that omits x is a false sync")
    if c.complete {
        require.True(t, sameState(c.desired, r.stateAt(c.s1)), "a complete verdict must equal the acknowledged state at S1")
    }
}

func verdict(c cut) string {
    if c.complete {
        return "complete"
    }
    return "startup fails"
}

// P14: a stable populated family, deleted members included, many snapshots.
func TestProbe12CutStableFamily(t *testing.T) {
    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
    defer cancel()
    e := newProbeEnv(t, ctx)
    r := &record{}
    backlog(t, ctx, e, r)
    for i := 0; i < 10; i++ {
        require.NoError(t, e.put(ctx, r, fmt.Sprintf("gone%d", i), []byte("v")))
        require.NoError(t, e.del(ctx, r, fmt.Sprintf("gone%d", i)))
    }
    require.NoError(t, e.del(ctx, r, "pad7"))
    const runs = 50
    complete, matched := 0, 0
    for i := 0; i < runs; i++ {
        c := e.snapshot(t, ctx, nil)
        if c.complete {
            complete++
            if sameState(c.desired, r.stateAt(c.s1)) {
                matched++
            }
        }
    }
    t.Logf("P14 stable family (768 pads at 64 KiB, x, tail, 11 deletes): runs=%d complete=%d matchedRecord=%d members=%d",
        runs, complete, matched, len(r.stateAt(^uint64(0))))
    require.Equal(t, runs, complete)
    require.Equal(t, runs, matched)
}

// P15: an empty family completes at once.
func TestProbe12CutEmptyFamily(t *testing.T) {
    ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
    defer cancel()
    e := newProbeEnv(t, ctx)
    c := e.snapshot(t, ctx, nil)
    t.Logf("P15 empty family: s1=%d s2=%d marker=%v entries=%d verdict=%s", c.s1, c.s2, c.marker, len(c.desired), verdict(c))
    require.True(t, c.complete)
    require.Empty(t, c.desired)
}

// P16: many snapshots against a bursty writer of puts and deletes; every
// complete verdict must equal the acknowledged state at S1.
func TestProbe12CutConcurrentWriter(t *testing.T) {
    ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
    defer cancel()
    e := newProbeEnv(t, ctx)
    r := &record{}
    for i := 0; i < 8; i++ {
        require.NoError(t, e.put(ctx, r, fmt.Sprintf("k%d", i), []byte("0")))
    }
    seed := time.Now().UnixNano()
    rng := rand.New(rand.NewSource(seed))
    stop := make(chan struct{})
    done := make(chan error, 1)
    go func() {
        wrng := rand.New(rand.NewSource(seed + 1))
        n := 0
        for {
            select {
            case <-stop:
                done <- nil
                return
            default:
            }
            // A burst of 1-12 writes, then a pause of 0-3 ms.
            for b := wrng.Intn(12) + 1; b > 0; b-- {
                n++
                key := fmt.Sprintf("k%d", wrng.Intn(8))
                var err error
                if wrng.Intn(5) == 0 {
                    err = e.del(ctx, r, key)
                    if err != nil && errors.Is(err, natsclient.ErrKVKeyNotFound) {
                        err = nil
                    }
                } else {
                    err = e.put(ctx, r, key, []byte(fmt.Sprint(n)))
                }
                if err != nil {
                    done <- err
                    return
                }
            }
            select {
            case <-stop:
                done <- nil
                return
            case <-time.After(time.Duration(wrng.Intn(3000)) * time.Microsecond):
            }
        }
    }()
    const runs = 2000
    complete, failed, mismatched, rawIncompleteCaught := 0, 0, 0, 0
    for i := 0; i < runs; i++ {
        _ = rng
        c := e.snapshot(t, ctx, nil)
        if c.complete {
            complete++
            if !sameState(c.desired, r.stateAt(c.s1)) {
                mismatched++
            }
            continue
        }
        failed++
        // Was the raw marker snapshot short of the state at S2? Only a
        // measurement: the check refused it either way.
        if !sameState(c.desired, r.stateAt(c.s2)) {
            rawIncompleteCaught++
        }
    }
    close(stop)
    require.NoError(t, <-done)
    t.Logf("P16 concurrent writer: seed=%d runs=%d writes=%d complete=%d startupFails=%d mismatchedComplete=%d rawMarkerNotStateAtS2AmongFails=%d",
        seed, runs, len(r.ops), complete, failed, mismatched, rawIncompleteCaught)
    require.Zero(t, mismatched, "a complete verdict must equal the acknowledged state at S1")
}

// P17: a watch stopped before its marker closes its updates channel without a
// marker, the path config reports as a lost watch.
func TestProbe12CutWatchStoppedBeforeMarker(t *testing.T) {
    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
    defer cancel()
    e := newProbeEnv(t, ctx)
    backlog(t, ctx, e, nil)
    c := e.snapshot(t, ctx, func(w jetstream.KeyWatcher) { require.NoError(t, w.Stop()) })
    t.Logf("P17 watch stopped before the marker: marker=%v entries=%d verdict=%s", c.marker, len(c.desired), verdict(c))
    require.False(t, c.marker)
    require.False(t, c.complete)
}
```

## Output

```text
zz_probe12_cut_integration_test.go:211: P13 backlog witness: s1=774 fence=774 s2=781 marker=true entriesAtMarker=770 xAtMarker=false verdict=startup fails
zz_probe12_cut_integration_test.go:249: P14 stable family (768 pads at 64 KiB, x, tail, 11 deletes): runs=50 complete=50 matchedRecord=50 members=769
zz_probe12_cut_integration_test.go:261: P15 empty family: s1=0 s2=0 marker=true entries=0 verdict=complete
zz_probe12_cut_integration_test.go:337: P16 concurrent writer: seed=1796156879396648000 runs=2000 writes=3803 complete=925 startupFails=1075 mismatchedComplete=0 rawMarkerNotStateAtS2AmongFails=832
zz_probe12_cut_integration_test.go:350: P17 watch stopped before the marker: marker=false entries=0 verdict=startup fails
ok   github.com/c360studio/semengine/config 5.054s

zz_probe12_cut_integration_test.go:211: P13 backlog witness: s1=774 fence=774 s2=781 marker=true entriesAtMarker=770 xAtMarker=false verdict=startup fails
zz_probe12_cut_integration_test.go:337: P16 concurrent writer: seed=1796156899767884000 runs=2000 writes=3795 complete=913 startupFails=1087 mismatchedComplete=0 rawMarkerNotStateAtS2AmongFails=819
ok   github.com/c360studio/semengine/config 2.876s

zz_probe12_cut_integration_test.go:211: P13 backlog witness: s1=774 fence=774 s2=781 marker=true entriesAtMarker=770 xAtMarker=false verdict=startup fails
zz_probe12_cut_integration_test.go:337: P16 concurrent writer: seed=1796156903474389000 runs=2000 writes=3815 complete=936 startupFails=1064 mismatchedComplete=0 rawMarkerNotStateAtS2AmongFails=786
ok   github.com/c360studio/semengine/config 2.714s
```
