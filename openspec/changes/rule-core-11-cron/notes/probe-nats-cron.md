# Probe: NATS cron, outages, a crash before the ack (C1, C2, P6-P10)

Run 2026-12-01, Go 1.26.4, darwin/arm64, in a scratch module outside the repository. The module requires
`github.com/nats-io/nats-server/v2 v2.15.3` and `github.com/nats-io/nats.go v1.55.0`, the versions in this
repository's `go.mod`, plus `github.com/robfig/cron/v3 v3.0.1`, the pin's version, which is used only as the
comparison oracle. Command: `GOFLAGS=-mod=mod GOPROXY=off go test -count=1 -v ./...`. The scratch tests wait on wall
clock and set no deadlines of their own. They are probes, not repository tests.

## The server's parser

`natscron.go` is `server/cron.go` of nats-server v2.15.3, copied verbatim. Only its first line changed, from
`package server` to `package probe`, because `parseCron` is unexported. The copied file's sha256:

```text
787b6c4fb2de915a1e98c4a2639c9d1fcabe27ce9070530b86c09f405f97f760  /Users/coby/go/pkg/mod/github.com/nats-io/nats-server/v2@v2.15.3/server/cron.go
```

`natsNext` in `compare_test.go` repeats the descriptor mapping of `parseMsgSchedule`
(`server/scheduler.go:354-367` at v2.15.3). It sends no time zone for UTC, as the server does when the
`Nats-Schedule-Time-Zone` header is absent (`cron.go:56-58`).

## What the comparison checks

C1 takes each schedule in each of five zones and walks both parsers' next instants from 2026-01-01T00:00Z to
2028-01-01, up to 200,000 steps. It reports `EQUAL` only if every instant matches. The rule's five fields get a
leading `0` seconds field, a descriptor passes through, and robfig gets the zone as a `CRON_TZ=` prefix.

- Product schedule: semteams `0 9 * * *` (`configs/rules/research/10-scheduled-program-pulse.json`).
- Schedules in the pin's docs and tests: `0 9 * * MON`, `0 * * * *`, `* * * * *`, `@hourly`, `@daily`, `@weekly`,
  `@monthly`, `@yearly`.
- Daylight-saving and day-matching stress: `30 2 * * *` (skipped in New York in spring), `30 1 * * *` (repeated in
  autumn), `0 0 1-7 * MON` (day-of-month or day-of-week) and `*/15 * * * *`.
- Zones: UTC, America/New_York, Europe/London, Asia/Tokyo, and Australia/Lord_Howe (a half-hour daylight-saving shift).

C2 checks which forms each side accepts. P6 is a processor outage with the server running. P7 restarts the server
with ticks still unacknowledged. P8 republishes a schedule, and purges one before replacing it.

## compare_test.go

```go
package probe

import (
    "strings"
    "testing"
    "time"

    cronlib "github.com/robfig/cron/v3"
)

// The rule parser at the pin (processor/rule/cron_rule.go:31-33).
var robfigParser = cronlib.NewParser(cronlib.Minute | cronlib.Hour | cronlib.Dom | cronlib.Month | cronlib.Dow | cronlib.Descriptor)

// natsNext is the server's own computation for a repeating schedule: the
// descriptor mapping of parseMsgSchedule (scheduler.go v2.15.3), then
// parseCron (cron.go, copied verbatim, sha256 in cron-sha.txt). A rule's five
// fields gain a leading "0" seconds field; a descriptor passes through.
func natsNext(spec string, loc *time.Location, after time.Time) (time.Time, error) {
    pattern := spec
    switch spec {
    case "@yearly", "@annually":
        pattern = "0 0 0 1 1 *"
    case "@monthly":
        pattern = "0 0 0 1 * *"
    case "@weekly":
        pattern = "0 0 0 * * 0"
    case "@daily", "@midnight":
        pattern = "0 0 0 * * *"
    case "@hourly":
        pattern = "0 0 * * * *"
    default:
        pattern = "0 " + spec
    }
    if loc == time.UTC {
        loc = nil // no time-zone header: the server uses UTC
    }
    return parseCron(pattern, loc, after.UnixNano())
}

func TestCompareInstants(t *testing.T) {
    product := []string{"0 9 * * *"}
    pinDocs := []string{"0 9 * * MON", "0 * * * *", "* * * * *", "@hourly", "@daily", "@weekly", "@monthly", "@yearly"}
    dstStress := []string{"30 2 * * *", "30 1 * * *", "0 0 1-7 * MON", "*/15 * * * *"}
    zones := []string{"UTC", "America/New_York", "Europe/London", "Asia/Tokyo", "Australia/Lord_Howe"}
    start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
    end := time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
    for _, group := range []struct {
        name  string
        specs []string
    }{{"product", product}, {"pin-docs", pinDocs}, {"dst-stress", dstStress}} {
        for _, spec := range group.specs {
            for _, zone := range zones {
                loc, err := time.LoadLocation(zone)
                if err != nil {
                    t.Fatal(err)
                }
                rs, err := robfigParser.Parse("CRON_TZ=" + zone + " " + spec)
                if err != nil {
                    t.Fatalf("robfig %q: %v", spec, err)
                }
                at, n, firstDiff := start, 0, ""
                const maxSteps = 200000
                for n < maxSteps {
                    r := rs.Next(at)
                    m, err := natsNext(spec, loc, at)
                    if err != nil {
                        firstDiff = "nats error: " + err.Error()
                        break
                    }
                    if !r.Equal(m) {
                        firstDiff = "after " + at.In(loc).Format(time.RFC3339) + ": robfig " + r.In(loc).Format(time.RFC3339) + ", nats " + m.In(loc).Format(time.RFC3339)
                        break
                    }
                    n++
                    at = r
                    if !at.Before(end) {
                        break
                    }
                }
                verdict := "EQUAL"
                if firstDiff != "" {
                    verdict = "DIFF " + firstDiff
                }
                t.Logf("C1 %-10s %-16q %-20s %6d instants to 2028-01-01: %s", group.name, spec, zone, n, verdict)
            }
        }
    }
}

// Descriptors and forms each side accepts.
func TestCompareAcceptance(t *testing.T) {
    for _, spec := range []string{"0 9 * * *", "@every 1h", "@every 500ms", "@annually", "@midnight", "@reboot",
        "0 9 * * mon", "0 9 * * 7", "0 9 ? * *", "0 9 L * *", "0 9 * * 1#2", "TZ=UTC 0 9 * * *", "0 0 9 * * *"} {
        _, rerr := robfigParser.Parse(spec)
        var nerr error
        switch {
        case strings.HasPrefix(spec, "@every "):
            d, err := time.ParseDuration(spec[7:])
            if err != nil || d < time.Second {
                nerr = errStr("every below 1s or unparsable")
            }
        case strings.HasPrefix(spec, "TZ="), strings.HasPrefix(spec, "CRON_TZ="):
            nerr = errStr("no prefix: the zone is the Nats-Schedule-Time-Zone header")
        default:
            _, nerr = natsNext(spec, time.UTC, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
        }
        t.Logf("C2 %-20q robfig: %-8s nats (5 fields + \"0 \"): %s", spec, ok(rerr), ok(nerr))
    }
}

type errStr string

func (e errStr) Error() string { return string(e) }

func ok(err error) string {
    if err == nil {
        return "accepts"
    }
    return "refuses (" + err.Error() + ")"
}
```

## outage_test.go

```go
package probe

import (
    "context"
    "testing"
    "time"

    "github.com/nats-io/nats-server/v2/server"
    "github.com/nats-io/nats.go"
    "github.com/nats-io/nats.go/jetstream"
)

func startServer(t *testing.T, dir string) *server.Server {
    t.Helper()
    s, err := server.NewServer(&server.Options{Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: dir, NoLog: true, NoSigs: true})
    if err != nil {
        t.Fatal(err)
    }
    s.Start()
    if !s.ReadyForConnections(10 * time.Second) {
        t.Fatal("server not ready")
    }
    return s
}

type tick struct {
    seq             uint64
    stored, fetched time.Time
    next, scheduler string
}

func fetchAll(t *testing.T, ctx context.Context, cons jetstream.Consumer, max int) []tick {
    t.Helper()
    var out []tick
    batch, err := cons.Fetch(max, jetstream.FetchMaxWait(1500*time.Millisecond))
    if err != nil {
        t.Fatal(err)
    }
    for msg := range batch.Messages() {
        meta, _ := msg.Metadata()
        out = append(out, tick{seq: meta.Sequence.Stream, stored: meta.Timestamp, fetched: time.Now(),
            next: msg.Headers().Get("Nats-Schedule-Next"), scheduler: msg.Headers().Get("Nats-Scheduler")})
        _ = msg.Ack()
    }
    return out
}

// P6: a processor outage with the server up. The schedule keeps firing; the
// ticks wait in the stream, bounded per subject, and are delivered late, each
// with its stored time and its successor's time. P7: a server restart keeps an
// unacknowledged tick and the schedule.
func TestProcessorOutage(t *testing.T) {
    dir := t.TempDir()
    s := startServer(t, dir)
    nc, err := nats.Connect(s.ClientURL())
    if err != nil {
        t.Fatal(err)
    }
    js, _ := jetstream.New(nc)
    ctx := context.Background()
    _, err = js.CreateStream(ctx, jetstream.StreamConfig{Name: "RULE_TIMERS", Subjects: []string{"rule.schedule.>", "rule.tick.>"},
        Storage: jetstream.FileStorage, AllowMsgSchedules: true, MaxMsgsPerSubject: 3, Retention: jetstream.LimitsPolicy})
    if err != nil {
        t.Fatalf("P6 create stream: %v", err)
    }
    t.Log("P6 stream with AllowMsgSchedules, limits retention, MaxMsgsPerSubject 3, no MaxAge: created")
    cons, err := js.CreateOrUpdateConsumer(ctx, "RULE_TIMERS", jetstream.ConsumerConfig{Durable: "rule-p-timer",
        FilterSubject: "rule.tick.p.>", AckPolicy: jetstream.AckExplicitPolicy, DeliverPolicy: jetstream.DeliverNewPolicy})
    if err != nil {
        t.Fatal(err)
    }
    if _, err := js.Publish(ctx, "rule.schedule.p.r", nil, jetstream.WithScheduleCron("* * * * * *"), jetstream.WithScheduleTarget("rule.tick.p.r")); err != nil {
        t.Fatalf("P6 publish schedule: %v", err)
    }
    published := time.Now()
    got := fetchAll(t, ctx, cons, 2)
    for _, k := range got {
        t.Logf("P6 live  seq=%d stored=%s fetched-stored=%s next=%s scheduler=%s", k.seq, k.stored.UTC().Format(time.RFC3339Nano),
            k.fetched.Sub(k.stored).Round(time.Millisecond), k.next, k.scheduler)
    }
    // The processor is away for about six ticks; the server keeps running.
    <-time.After(6 * time.Second)
    away := time.Now()
    got = fetchAll(t, ctx, cons, 20)
    t.Logf("P6 after a 6 s processor outage: %d ticks waiting (MaxMsgsPerSubject 3)", len(got))
    for _, k := range got {
        t.Logf("P6 late  seq=%d stored=%s fetched-stored=%s next=%s", k.seq, k.stored.UTC().Format(time.RFC3339Nano),
            k.fetched.Sub(k.stored).Round(time.Millisecond), k.next)
    }
    info, _ := js.Stream(ctx, "RULE_TIMERS")
    si, _ := info.Info(ctx, jetstream.WithSubjectFilter("rule.>"))
    t.Logf("P6 subjects after: %v (since publish %s, since resume %s)", si.State.Subjects, time.Since(published).Round(time.Second), time.Since(away).Round(time.Millisecond))

    // P7: leave one tick unacknowledged, restart the server cleanly, read it.
    <-time.After(1500 * time.Millisecond)
    nc.Close()
    s.Shutdown()
    s.WaitForShutdown()
    s = startServer(t, dir)
    defer s.Shutdown()
    nc, _ = nats.Connect(s.ClientURL())
    defer nc.Close()
    js, _ = jetstream.New(nc)
    cons, err = js.Consumer(ctx, "RULE_TIMERS", "rule-p-timer")
    if err != nil {
        t.Fatalf("P7 consumer after restart: %v", err)
    }
    got = fetchAll(t, ctx, cons, 20)
    t.Logf("P7 after a server restart: %d ticks pending", len(got))
    for _, k := range got {
        t.Logf("P7 tick seq=%d stored=%s fetched-stored=%s", k.seq, k.stored.UTC().Format(time.RFC3339Nano), k.fetched.Sub(k.stored).Round(time.Millisecond))
    }
    got = fetchAll(t, ctx, cons, 1)
    if len(got) == 1 {
        t.Logf("P7 the schedule still fires after the restart: seq=%d fetched-stored=%s", got[0].seq, got[0].fetched.Sub(got[0].stored).Round(time.Millisecond))
    } else {
        t.Logf("P7 no tick within 1.5 s after the restart")
    }
}

// P8: republishing the same schedule, and purging then publishing.
func TestRepublish(t *testing.T) {
    s := startServer(t, t.TempDir())
    defer s.Shutdown()
    nc, _ := nats.Connect(s.ClientURL())
    defer nc.Close()
    js, _ := jetstream.New(nc)
    ctx := context.Background()
    stream, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: "RULE_TIMERS", Subjects: []string{"rule.schedule.>", "rule.tick.>"},
        AllowMsgSchedules: true, MaxMsgsPerSubject: 3})
    if err != nil {
        t.Fatal(err)
    }
    cons, _ := js.CreateOrUpdateConsumer(ctx, "RULE_TIMERS", jetstream.ConsumerConfig{Durable: "c", FilterSubject: "rule.tick.>", AckPolicy: jetstream.AckExplicitPolicy})
    pub := func(expr string) {
        if _, err := js.Publish(ctx, "rule.schedule.p.r", nil, jetstream.WithScheduleCron(expr), jetstream.WithScheduleTarget("rule.tick.p.r")); err != nil {
            t.Fatal(err)
        }
    }
    pub("*/2 * * * * *")
    pub("*/2 * * * * *")
    got := fetchAll(t, ctx, cons, 10)
    <-time.After(3 * time.Second)
    got = append(got, fetchAll(t, ctx, cons, 10)...)
    var stored []string
    for _, k := range got {
        stored = append(stored, k.stored.UTC().Format("15:04:05.000"))
    }
    si, _ := stream.Info(ctx, jetstream.WithSubjectFilter("rule.schedule.>"))
    t.Logf("P8 same schedule published twice: ticks stored at %v; schedule subject holds %v", stored, si.State.Subjects)
    if err := stream.Purge(ctx, jetstream.WithPurgeSubject("rule.schedule.p.r")); err != nil {
        t.Fatal(err)
    }
    pub("*/3 * * * * *")
    _ = fetchAll(t, ctx, cons, 10) // drain
    <-time.After(4 * time.Second)
    got = fetchAll(t, ctx, cons, 10)
    stored = stored[:0]
    for _, k := range got {
        stored = append(stored, k.stored.UTC().Format("15:04:05.000"))
    }
    si, _ = stream.Info(ctx, jetstream.WithSubjectFilter("rule.schedule.>"))
    t.Logf("P8 after purge and a new schedule */3: ticks stored at %v; schedule subject holds %v", stored, si.State.Subjects)
    last, err := stream.GetLastMsgForSubject(ctx, "rule.schedule.p.r")
    if err == nil {
        t.Logf("P8 last schedule message headers: Nats-Schedule=%q Nats-Schedule-Target=%q", last.Header.Get("Nats-Schedule"), last.Header.Get("Nats-Schedule-Target"))
    }
}
```

## Raw output: C1, C2

```text
=== RUN   TestCompareInstants
    compare_test.go:84: C1 product    "0 9 * * *"      UTC                     731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 product    "0 9 * * *"      America/New_York        731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 product    "0 9 * * *"      Europe/London           731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 product    "0 9 * * *"      Asia/Tokyo              730 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 product    "0 9 * * *"      Australia/Lord_Howe     727 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "0 9 * * MON"    UTC                     105 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "0 9 * * MON"    America/New_York        105 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "0 9 * * MON"    Europe/London           105 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "0 9 * * MON"    Asia/Tokyo              105 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "0 9 * * MON"    Australia/Lord_Howe     105 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "0 * * * *"      UTC                   17520 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "0 * * * *"      America/New_York      17520 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "0 * * * *"      Europe/London         17520 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "0 * * * *"      Asia/Tokyo            17520 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "0 * * * *"      Australia/Lord_Howe   17518 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "* * * * *"      UTC                  200000 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "* * * * *"      America/New_York     200000 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "* * * * *"      Europe/London        200000 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "* * * * *"      Asia/Tokyo           200000 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "* * * * *"      Australia/Lord_Howe  200000 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@hourly"        UTC                   17520 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@hourly"        America/New_York      17520 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@hourly"        Europe/London         17520 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@hourly"        Asia/Tokyo            17520 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@hourly"        Australia/Lord_Howe   17518 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@daily"         UTC                     730 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@daily"         America/New_York        731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@daily"         Europe/London           730 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@daily"         Asia/Tokyo              731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@daily"         Australia/Lord_Howe     727 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@weekly"        UTC                     105 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@weekly"        America/New_York        105 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@weekly"        Europe/London           105 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@weekly"        Asia/Tokyo              105 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@weekly"        Australia/Lord_Howe     101 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@monthly"       UTC                      24 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@monthly"       America/New_York         25 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@monthly"       Europe/London            24 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@monthly"       Asia/Tokyo               25 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@monthly"       Australia/Lord_Howe      25 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@yearly"        UTC                       2 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@yearly"        America/New_York          3 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@yearly"        Europe/London             2 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@yearly"        Asia/Tokyo                3 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 pin-docs   "@yearly"        Australia/Lord_Howe       3 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "30 2 * * *"     UTC                     731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "30 2 * * *"     America/New_York        729 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "30 2 * * *"     Europe/London           731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "30 2 * * *"     Asia/Tokyo              731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "30 2 * * *"     Australia/Lord_Howe     731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "30 1 * * *"     UTC                     731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "30 1 * * *"     America/New_York        733 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "30 1 * * *"     Europe/London           731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "30 1 * * *"     Asia/Tokyo              731 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "30 1 * * *"     Australia/Lord_Howe     735 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "0 0 1-7 * MON"  UTC                     248 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "0 0 1-7 * MON"  America/New_York        249 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "0 0 1-7 * MON"  Europe/London           248 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "0 0 1-7 * MON"  Asia/Tokyo              249 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "0 0 1-7 * MON"  Australia/Lord_Howe     245 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "*/15 * * * *"   UTC                   70080 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "*/15 * * * *"   America/New_York      70080 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "*/15 * * * *"   Europe/London         70080 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "*/15 * * * *"   Asia/Tokyo            70080 instants to 2028-01-01: EQUAL
    compare_test.go:84: C1 dst-stress "*/15 * * * *"   Australia/Lord_Howe   70080 instants to 2028-01-01: EQUAL
--- PASS: TestCompareInstants (4.21s)
=== RUN   TestCompareAcceptance
    compare_test.go:107: C2 "0 9 * * *"          robfig: accepts  nats (5 fields + "0 "): accepts
    compare_test.go:107: C2 "@every 1h"          robfig: accepts  nats (5 fields + "0 "): accepts
    compare_test.go:107: C2 "@every 500ms"       robfig: accepts  nats (5 fields + "0 "): refuses (every below 1s or unparsable)
    compare_test.go:107: C2 "@annually"          robfig: accepts  nats (5 fields + "0 "): accepts
    compare_test.go:107: C2 "@midnight"          robfig: accepts  nats (5 fields + "0 "): accepts
    compare_test.go:107: C2 "@reboot"            robfig: refuses (unrecognized descriptor: @reboot) nats (5 fields + "0 "): refuses (pattern requires 6 fields, got 2)
    compare_test.go:107: C2 "0 9 * * mon"        robfig: accepts  nats (5 fields + "0 "): accepts
    compare_test.go:107: C2 "0 9 * * 7"          robfig: refuses (end of range (7) above maximum (6): 7) nats (5 fields + "0 "): refuses (end of range (7) above maximum (6): 7)
    compare_test.go:107: C2 "0 9 ? * *"          robfig: accepts  nats (5 fields + "0 "): accepts
    compare_test.go:107: C2 "0 9 L * *"          robfig: refuses (failed to parse int from L: strconv.Atoi: parsing "L": invalid syntax) nats (5 fields + "0 "): refuses (failed to parse int from L: strconv.Atoi: parsing "L": invalid syntax)
    compare_test.go:107: C2 "0 9 * * 1#2"        robfig: refuses (failed to parse int from 1#2: strconv.Atoi: parsing "1#2": invalid syntax) nats (5 fields + "0 "): refuses (failed to parse int from 1#2: strconv.Atoi: parsing "1#2": invalid syntax)
    compare_test.go:107: C2 "TZ=UTC 0 9 * * *"   robfig: accepts  nats (5 fields + "0 "): refuses (no prefix: the zone is the Nats-Schedule-Time-Zone header)
    compare_test.go:107: C2 "0 0 9 * * *"        robfig: refuses (expected exactly 5 fields, found 6: [0 0 9 * * *]) nats (5 fields + "0 "): refuses (pattern requires 6 fields, got 7)
--- PASS: TestCompareAcceptance (0.00s)
PASS
ok      probe   4.461s
```

## Raw output: P6-P8

```text
=== RUN   TestProcessorOutage
    outage_test.go:66: P6 stream with AllowMsgSchedules, limits retention, MaxMsgsPerSubject 3, no MaxAge: created
    outage_test.go:78: P6 live  seq=2 stored=2026-12-01T11:14:07.161278Z fetched-stored=3ms next=2026-12-01T11:14:08Z scheduler=rule.schedule.p.r
    outage_test.go:78: P6 live  seq=3 stored=2026-12-01T11:14:08.001279Z fetched-stored=1ms next=2026-12-01T11:14:09Z scheduler=rule.schedule.p.r
    outage_test.go:85: P6 after a 6 s processor outage: 4 ticks waiting (MaxMsgsPerSubject 3)
    outage_test.go:87: P6 late  seq=7 stored=2026-12-01T11:14:12.001226Z fetched-stored=2.002s next=2026-12-01T11:14:13Z
    outage_test.go:87: P6 late  seq=8 stored=2026-12-01T11:14:13.001172Z fetched-stored=1.002s next=2026-12-01T11:14:14Z
    outage_test.go:87: P6 late  seq=9 stored=2026-12-01T11:14:14.001369Z fetched-stored=2ms next=2026-12-01T11:14:15Z
    outage_test.go:87: P6 late  seq=10 stored=2026-12-01T11:14:15.000951Z fetched-stored=1ms next=2026-12-01T11:14:16Z
    outage_test.go:92: P6 subjects after: map[rule.schedule.p.r:1 rule.tick.p.r:3] (since publish 9s, since resume 1.505s)
    outage_test.go:109: P7 after a server restart: 3 ticks pending
    outage_test.go:111: P7 tick seq=11 stored=2026-12-01T11:14:16.0013Z fetched-stored=1.031s
    outage_test.go:111: P7 tick seq=12 stored=2026-12-01T11:14:17.001198Z fetched-stored=31ms
    outage_test.go:111: P7 tick seq=13 stored=2026-12-01T11:14:18.001137Z fetched-stored=0s
    outage_test.go:115: P7 the schedule still fires after the restart: seq=14 fetched-stored=1ms
--- PASS: TestProcessorOutage (12.13s)
=== RUN   TestRepublish
    outage_test.go:150: P8 same schedule published twice: ticks stored at [11:14:20.001 11:14:22.001 11:14:24.001]; schedule subject holds map[rule.schedule.p.r:1]
    outage_test.go:163: P8 after purge and a new schedule */3: ticks stored at [11:14:27.001 11:14:30.001]; schedule subject holds map[rule.schedule.p.r:1]
    outage_test.go:166: P8 last schedule message headers: Nats-Schedule="*/3 * * * * *" Nats-Schedule-Target="rule.tick.p.r"
--- PASS: TestRepublish (13.04s)
PASS
ok      probe   25.526s
```

## P9, P10: a crash before the ack, a server outage before the first tick

Same module and server as P6-P8. P9 reads a tick, does not acknowledge it, closes the connection, and reads again
on a new connection with a 4 s acknowledgement wait. P10 starts a `*/20 * * * * *` schedule, stops the server
before the first instant with no tick handled, and restarts it 15 s after that instant. Run:
`go test -count=1 -v -run TestCrashBeforeAck` and `-run TestServerOutageBeforeFirstTick`.

### `crash_test.go`

```go
package probe

import (
    "context"
    "testing"
    "time"

    "github.com/nats-io/nats.go"
    "github.com/nats-io/nats.go/jetstream"
)

// P9: a crash after an action and before the acknowledgement. One connection
// takes a tick and never acknowledges it, then closes (the crash). A second
// connection (the restarted process, or another copy) reads the same durable.
// The tick comes back only after the ack wait, counted from its delivery.
func TestCrashBeforeAck(t *testing.T) {
    s := startServer(t, t.TempDir())
    defer s.Shutdown()
    ctx := context.Background()
    nc1, _ := nats.Connect(s.ClientURL())
    js1, _ := jetstream.New(nc1)
    _, err := js1.CreateStream(ctx, jetstream.StreamConfig{Name: "RULE_TIMERS", Subjects: []string{"rule.schedule.>", "rule.tick.>"},
        AllowMsgSchedules: true, MaxMsgsPerSubject: 100})
    if err != nil {
        t.Fatal(err)
    }
    const ackWait = 4 * time.Second
    cons1, err := js1.CreateOrUpdateConsumer(ctx, "RULE_TIMERS", jetstream.ConsumerConfig{Durable: "rule-p-timer",
        FilterSubject: "rule.tick.p.>", AckPolicy: jetstream.AckExplicitPolicy, AckWait: ackWait, DeliverPolicy: jetstream.DeliverNewPolicy})
    if err != nil {
        t.Fatal(err)
    }
    if _, err := js1.Publish(ctx, "rule.schedule.p.r", nil, jetstream.WithScheduleCron("*/30 * * * * *"), jetstream.WithScheduleTarget("rule.tick.p.r")); err != nil {
        t.Fatal(err)
    }
    batch, _ := cons1.Fetch(1, jetstream.FetchMaxWait(35*time.Second))
    var first jetstream.Msg
    for m := range batch.Messages() {
        first = m
    }
    if first == nil {
        t.Fatal("P9 no tick")
    }
    meta, _ := first.Metadata()
    took := time.Now()
    t.Logf("P9 first delivery: seq=%d stored=%s delivered-stored=%s num_delivered=%d; not acknowledged, connection closed",
        meta.Sequence.Stream, meta.Timestamp.UTC().Format(time.RFC3339Nano), took.Sub(meta.Timestamp).Round(time.Millisecond), meta.NumDelivered)
    nc1.Close() // the crash

    nc2, _ := nats.Connect(s.ClientURL())
    defer nc2.Close()
    js2, _ := jetstream.New(nc2)
    cons2, _ := js2.Consumer(ctx, "RULE_TIMERS", "rule-p-timer")
    batch, _ = cons2.Fetch(1, jetstream.FetchMaxWait(20*time.Second))
    for m := range batch.Messages() {
        meta2, _ := m.Metadata()
        now := time.Now()
        t.Logf("P9 redelivery on a new connection: seq=%d num_delivered=%d delivered-stored=%s delivered-first_delivery=%s (ack wait %s)",
            meta2.Sequence.Stream, meta2.NumDelivered, now.Sub(meta2.Timestamp).Round(time.Millisecond), now.Sub(took).Round(time.Millisecond), ackWait)
        _ = m.Ack()
    }
}
```

### `firstoutage_test.go`

```go
package probe

import (
    "context"
    "testing"
    "time"

    "github.com/nats-io/nats.go"
    "github.com/nats-io/nats.go/jetstream"
)

// P10: a server outage over a schedule's first due instant, before any tick
// was handled. The catch-up tick is stored after the restart; its header names
// the following instant. The schedule's own instants (parseCron) show that no
// instant lies just before the stored time, so the tick is recognisably late.
func TestServerOutageBeforeFirstTick(t *testing.T) {
    dir := t.TempDir()
    s := startServer(t, dir)
    ctx := context.Background()
    nc, _ := nats.Connect(s.ClientURL())
    js, _ := jetstream.New(nc)
    _, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: "RULE_TIMERS", Subjects: []string{"rule.schedule.>", "rule.tick.>"},
        Storage: jetstream.FileStorage, AllowMsgSchedules: true, MaxMsgsPerSubject: 100})
    if err != nil {
        t.Fatal(err)
    }
    if _, err := js.CreateOrUpdateConsumer(ctx, "RULE_TIMERS", jetstream.ConsumerConfig{Durable: "c", FilterSubject: "rule.tick.>",
        AckPolicy: jetstream.AckExplicitPolicy, DeliverPolicy: jetstream.DeliverNewPolicy}); err != nil {
        t.Fatal(err)
    }
    const pattern = "*/20 * * * * *"
    now := time.Now()
    due, _ := parseCron(pattern, nil, now.UnixNano())
    if due.Sub(now) < 4*time.Second { // leave room to stop the server before the first due instant
        due, _ = parseCron(pattern, nil, due.UnixNano())
    }
    if _, err := js.Publish(ctx, "rule.schedule.p.r", nil, jetstream.WithScheduleCron(pattern), jetstream.WithScheduleTarget("rule.tick.p.r")); err != nil {
        t.Fatal(err)
    }
    nc.Close()
    s.Shutdown()
    s.WaitForShutdown()
    t.Logf("P10 server stopped %s before the first due instant %s", time.Until(due).Round(time.Millisecond), due.UTC().Format(time.RFC3339))
    <-time.After(time.Until(due) + 15*time.Second)
    s = startServer(t, dir)
    defer s.Shutdown()
    restarted := time.Now()
    nc, _ = nats.Connect(s.ClientURL())
    defer nc.Close()
    js, _ = jetstream.New(nc)
    cons, _ := js.Consumer(ctx, "RULE_TIMERS", "c")
    batch, _ := cons.Fetch(1, jetstream.FetchMaxWait(5*time.Second))
    got := 0
    for m := range batch.Messages() {
        got++
        meta, _ := m.Metadata()
        next := m.Headers().Get("Nats-Schedule-Next")
        stored := meta.Timestamp
        inWindow, _ := parseCron(pattern, nil, stored.Add(-10*time.Second-time.Nanosecond).UnixNano())
        t.Logf("P10 catch-up tick: stored=%s (%s after restart, %s after the missed instant) Nats-Schedule-Next=%s",
            stored.UTC().Format(time.RFC3339Nano), stored.Sub(restarted).Round(time.Millisecond), stored.Sub(due).Round(time.Millisecond), next)
        t.Logf("P10 first schedule instant after stored-10s (the grace) is %s, which is after the stored time: %v",
            inWindow.UTC().Format(time.RFC3339), inWindow.After(stored))
        _ = m.Ack()
    }
    if got == 0 {
        t.Log("P10 no catch-up tick within 5 s of the restart")
    }
}
```

### Raw output: P9

```text
=== RUN   TestCrashBeforeAck
    crash_test.go:46: P9 first delivery: seq=2 stored=2026-12-01T11:29:30.001566Z delivered-stored=1ms num_delivered=1; not acknowledged, connection closed
    crash_test.go:58: P9 redelivery on a new connection: seq=2 num_delivered=2 delivered-stored=4.003s delivered-first_delivery=4.002s (ack wait 4s)
--- PASS: TestCrashBeforeAck (26.90s)
```

### Raw output: P10

```text
=== RUN   TestServerOutageBeforeFirstTick
    firstoutage_test.go:43: P10 server stopped 19.071s before the first due instant 2026-12-01T11:30:20Z
    firstoutage_test.go:60: P10 catch-up tick: stored=2026-12-01T11:30:35.261281Z (249ms after restart, 15.261s after the missed instant) Nats-Schedule-Next=2026-12-01T11:30:40Z
    firstoutage_test.go:62: P10 first schedule instant after stored-10s (the grace) is 2026-12-01T11:30:40Z, which is after the stored time: true
--- PASS: TestServerOutageBeforeFirstTick (34.37s)
PASS
ok      probe   34.682s
```
