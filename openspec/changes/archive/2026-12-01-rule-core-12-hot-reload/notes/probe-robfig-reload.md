# Probe: robfig/cron v3.0.1, entries added and removed while the timer runs

Question: can the processor add and remove one rule's entry on its running timer, and does `Stop` still wait for a
tick of a removed entry that is already running? Run on 2026-12-01 at base `0420a32d`, Go 1.26.11 darwin/arm64,
`github.com/robfig/cron/v3 v3.0.1` (the version `go.mod` pins). To reproduce, save the file below as
`processor/rule/zz_probe12_test.go` and run `go test -run TestProbe12 -v -count=1 ./processor/rule/`; delete it after.
It uses wall-clock waits because it measures the library, and it is not kept in the tree.

Source lines it relies on (module cache, `cron.go`): `Schedule` `:158-176` and `Remove` `:204-213` take `runningMu`
and, while the timer runs, hand the change to its loop; otherwise they change the entry list directly. `Stop`
`:323-336` waits on `jobWaiter`, which every started job joins (`:309-311`), removed entries' jobs included.

| Probe | Result |
| --- | --- |
| P6 | An entry scheduled on a running timer fires. |
| P7 | After `Remove`, the entry does not fire again (runs stayed at 1 for 200 ms on a 20 ms schedule), and `Stop().Done()` stays open until the removed entry's running job returns. |
| P8 | `Remove` after `Stop` returns without blocking. |
| P9 | `Schedule` after `Stop` returns without blocking. |

## zz_probe12_test.go

```go
package rule

import (
    "sync/atomic"
    "testing"
    "time"

    cronlib "github.com/robfig/cron/v3"
)

type everyMs struct{ d time.Duration }

func (s everyMs) Next(t time.Time) time.Time { return t.Add(s.d) }

// P6: Schedule on a running Cron adds an entry that fires.
// P7: Remove on a running Cron stops further runs of that entry; a run already
//     started keeps running, and Stop().Done() waits for it.
// P8: Remove after Stop returns without blocking.
func TestProbe12(t *testing.T) {
    c := cronlib.New()
    c.Start()
    var a atomic.Int64
    started := make(chan struct{}, 100)
    release := make(chan struct{})
    id := c.Schedule(everyMs{20 * time.Millisecond}, cronlib.FuncJob(func() {
        if a.Add(1) == 1 {
            started <- struct{}{}
            <-release
        }
    }))
    <-started
    t.Logf("P6: entry scheduled on a running cron fired (runs=%d)", a.Load())
    c.Remove(id)
    before := a.Load()
    deadline := time.After(200 * time.Millisecond)
    <-deadline
    t.Logf("P7a: runs before remove=%d, 200ms after remove=%d (job 1 still blocked)", before, a.Load())
    done := c.Stop().Done()
    select {
    case <-done:
        t.Logf("P7b: Stop().Done() closed while removed entry's job runs: NOT waited")
    case <-time.After(100 * time.Millisecond):
        t.Logf("P7b: Stop().Done() still open while removed entry's job runs: waited")
    }
    close(release)
    <-done
    t.Logf("P7c: Stop().Done() closed after the job returned")
    ch := make(chan struct{})
    go func() { c.Remove(id); c.Remove(cronlib.EntryID(999)); close(ch) }()
    select {
    case <-ch:
        t.Logf("P8: Remove after Stop returned")
    case <-time.After(time.Second):
        t.Fatalf("P8: Remove after Stop blocked")
    }
    id2 := c.Schedule(everyMs{time.Hour}, cronlib.FuncJob(func() {}))
    t.Logf("P9: Schedule after Stop returned id=%d without blocking; entries=%d", id2, len(c.Entries()))
}
```

## Output

```text
zz_probe12_test.go:32: P6: entry scheduled on a running cron fired (runs=1)
zz_probe12_test.go:37: P7a: runs before remove=1, 200ms after remove=1 (job 1 still blocked)
zz_probe12_test.go:43: P7b: Stop().Done() still open while removed entry's job runs: waited
zz_probe12_test.go:47: P7c: Stop().Done() closed after the job returned
zz_probe12_test.go:52: P8: Remove after Stop returned
zz_probe12_test.go:57: P9: Schedule after Stop returned id=2 without blocking; entries=1
--- PASS: TestProbe12 (0.32s)
ok   github.com/c360studio/semengine/processor/rule 0.681s
```
