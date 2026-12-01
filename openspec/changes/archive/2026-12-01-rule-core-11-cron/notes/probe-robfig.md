# Probe: robfig/cron v3.0.1 (P1-P5)

Run 2026-11-30, Go 1.26.4, darwin/arm64, in a scratch module outside the repository that requires only
`github.com/robfig/cron/v3 v3.0.1` (the pin's `go.mod:16`; `go.sum` lines copied from the pin). Command:
`GOFLAGS=-mod=mod GOPROXY=off go test -count=1 -v ./...`. The scratch tests sleep and set no deadlines of their own;
they are probes, not repository tests.

## go.mod

```text
module probe11

go 1.26

require github.com/robfig/cron/v3 v3.0.1
```

## probe_test.go

```go
package probe11

import (
    "testing"
    "time"

    cronlib "github.com/robfig/cron/v3"
)

var parser = cronlib.NewParser(cronlib.Minute | cronlib.Hour | cronlib.Dom | cronlib.Month | cronlib.Dow | cronlib.Descriptor)

// P1: which specs the pin's parser accepts.
func TestP1Parse(t *testing.T) {
    for _, spec := range []string{"0 9 * * *", "@daily", "@every 1s", "@every 90m", "0 0 9 * * *", "0 9 * * MON-FRI", "TZ=UTC 0 9 * * *", "CRON_TZ=Asia/Tokyo 0 9 * * *", "@reboot", "*/0 * * * *", ""} {
        s, err := parser.Parse(spec)
        if err != nil {
            t.Logf("P1 %-32q refused: %v", spec, err)
            continue
        }
        base := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
        t.Logf("P1 %-32q accepted: next after %s = %s", spec, base.Format(time.RFC3339), s.Next(base).Format(time.RFC3339))
    }
}

// P2: the schedule's location when the spec names none: the time it is given.
func TestP2Location(t *testing.T) {
    s, _ := parser.Parse("0 9 * * *")
    ny, _ := time.LoadLocation("America/New_York")
    base := time.Date(2026, 11, 30, 8, 0, 0, 0, ny)
    t.Logf("P2 next after %s = %s (Next keeps the location it is given)", base.Format(time.RFC3339), s.Next(base).Format(time.RFC3339))
    c := cronlib.New()
    t.Logf("P2 cron.New().Location() = %s; time.Local = %s", c.Location(), time.Local)
}

// P3: Stop's context ends only when a running job returns.
func TestP3StopWaitsForRunningJob(t *testing.T) {
    c := cronlib.New(cronlib.WithParser(parser))
    started, release := make(chan struct{}), make(chan struct{})
    s, _ := parser.Parse("@every 1s")
    c.Schedule(s, cronlib.FuncJob(func() { close(started); <-release }))
    c.Start()
    <-started
    stopCtx := c.Stop()
    select {
    case <-stopCtx.Done():
        t.Fatal("P3 Stop's context ended while the job ran")
    default:
        t.Log("P3 Stop's context still open while the job runs")
    }
    close(release)
    <-stopCtx.Done()
    t.Log("P3 Stop's context ended after the job returned")
}

// P4: a job still running at its next tick is started again (no skip by default).
func TestP4Overlap(t *testing.T) {
    c := cronlib.New(cronlib.WithParser(parser))
    starts := make(chan struct{}, 4)
    release := make(chan struct{})
    s, _ := parser.Parse("@every 1s")
    c.Schedule(s, cronlib.FuncJob(func() { starts <- struct{}{}; <-release }))
    c.Start()
    <-starts
    <-starts
    t.Log("P4 second start arrived while the first job still ran")
    close(release)
    <-c.Stop().Done()
}
```

## synctest_test.go

```go
package probe11

import (
    "testing"
    "testing/synctest"
    "time"

    cronlib "github.com/robfig/cron/v3"
)

// P5: robfig's ticker runs on synctest's fake clock: an hourly rule ticks
// three times in three fake hours, with no real wait.
func TestP5Synctest(t *testing.T) {
    realStart := time.Now()
    synctest.Test(t, func(t *testing.T) {
        c := cronlib.New(cronlib.WithParser(parser))
        ticks := make(chan time.Time, 8)
        s, _ := parser.Parse("0 * * * *")
        c.Schedule(s, cronlib.FuncJob(func() { ticks <- time.Now() }))
        c.Start()
        time.Sleep(3*time.Hour + time.Minute)
        synctest.Wait()
        <-c.Stop().Done()
        close(ticks)
        n := 0
        for at := range ticks {
            n++
            t.Logf("P5 tick %d at fake %s", n, at.UTC().Format(time.RFC3339))
        }
        if n != 3 {
            t.Fatalf("P5 got %d ticks, want 3", n)
        }
    })
    t.Logf("P5 real time spent: %s", time.Since(realStart).Round(time.Millisecond))
}
```

## Raw output

```text
=== RUN   TestP1Parse
    probe_test.go:21: P1 "0 9 * * *"                      accepted: next after 2026-11-30T08:00:00Z = 2026-11-30T09:00:00Z
    probe_test.go:21: P1 "@daily"                         accepted: next after 2026-11-30T08:00:00Z = 2026-12-01T00:00:00Z
    probe_test.go:21: P1 "@every 1s"                      accepted: next after 2026-11-30T08:00:00Z = 2026-11-30T08:00:01Z
    probe_test.go:21: P1 "@every 90m"                     accepted: next after 2026-11-30T08:00:00Z = 2026-11-30T09:30:00Z
    probe_test.go:17: P1 "0 0 9 * * *"                    refused: expected exactly 5 fields, found 6: [0 0 9 * * *]
    probe_test.go:21: P1 "0 9 * * MON-FRI"                accepted: next after 2026-11-30T08:00:00Z = 2026-11-30T09:00:00Z
    probe_test.go:21: P1 "TZ=UTC 0 9 * * *"               accepted: next after 2026-11-30T08:00:00Z = 2026-11-30T09:00:00Z
    probe_test.go:21: P1 "CRON_TZ=Asia/Tokyo 0 9 * * *"   accepted: next after 2026-11-30T08:00:00Z = 2026-12-01T00:00:00Z
    probe_test.go:17: P1 "@reboot"                        refused: unrecognized descriptor: @reboot
    probe_test.go:17: P1 "*/0 * * * *"                    refused: step of range should be a positive number: */0
    probe_test.go:17: P1 ""                               refused: empty spec string
--- PASS: TestP1Parse (0.00s)
=== RUN   TestP2Location
    probe_test.go:30: P2 next after 2026-11-30T08:00:00-05:00 = 2026-11-30T09:00:00-05:00 (Next keeps the location it is given)
    probe_test.go:32: P2 cron.New().Location() = Local; time.Local = Local
--- PASS: TestP2Location (0.00s)
=== RUN   TestP3StopWaitsForRunningJob
    probe_test.go:48: P3 Stop's context still open while the job runs
    probe_test.go:52: P3 Stop's context ended after the job returned
--- PASS: TestP3StopWaitsForRunningJob (0.44s)
=== RUN   TestP4Overlap
    probe_test.go:65: P4 second start arrived while the first job still ran
--- PASS: TestP4Overlap (2.00s)
PASS
ok      probe11 2.640s
=== RUN   TestP5Synctest
    synctest_test.go:28: P5 tick 1 at fake 2000-01-01T01:00:00Z
    synctest_test.go:28: P5 tick 2 at fake 2000-01-01T02:00:00Z
    synctest_test.go:28: P5 tick 3 at fake 2000-01-01T03:00:00Z
    synctest_test.go:34: P5 real time spent: 0s
--- PASS: TestP5Synctest (0.00s)
PASS
ok      probe11 0.208s
```
