# Inventory: embedding-follower-keys-only

At base `3fbc6eb3`, nats.go v1.56.0, nats-server v2.15.4. Paths into those two are relative to their module roots.

## 1. Every reader that replays a whole bucket at boot

Components start at once (`service/component_manager_lifecycle.go:73-89`), so the replays overlap on one connection.

| Reader | Bucket | Watch opened at | Carries values | Work for each entry |
| --- | --- | --- | --- | --- |
| graph-index | `ENTITY_STATES` | `processor/graph-index/component.go:231` | no (PR #772) | reads, writes the indexes |
| **graph-embedding** | `ENTITY_STATES` | `processor/graph-embedding/component.go:320` | **yes, unused** | reads, writes a record |
| graph-lexical | `ENTITY_STATES` | `processor/graph-lexical/component.go:221` | yes | memory only |
| graph-clustering | `ENTITY_STATES` | `processor/graph-clustering/component.go:216` | yes | memory only |
| graph-index-spatial | `ENTITY_STATES` | `processor/graph-index-spatial/component.go:169` | yes | memory only |
| graph-index-temporal | `ENTITY_STATES` | `processor/graph-index-temporal/component.go:169` | yes | memory only |
| websocket output's view | `ENTITY_STATES` | `output/websocket/state.go:113` | yes | memory only |
| graph-ingest's boot sweep | `ENTITY_STATES` | `processor/graph-ingest/poison_inventory.go:252` | yes | decodes |
| embedding Worker | `EMBEDDING_INDEX` | `graph/embedding/worker.go:315` | yes | waits for the embedder (#1098) |
| vector cache | `EMBEDDING_INDEX` | `graph/embedding/vector_cache.go:91` | yes | memory only |
| graph-query's community view | `COMMUNITY_INDEX` | `processor/graph-query/community.go:87` | yes | memory only |
| each rule pack with an entity input | `ENTITY_STATES` | `processor/rule/entity_input.go:168` | no | reads what its rules match |

That is eleven without rule packs. graph-embedding also scans `EMBEDDING_INDEX` once in `Start`
(`graph/embedding/storage.go:570`), stopped before its two watches of that bucket open. `docs/boot.md:77-89` names
neither graph-index-spatial nor graph-index-temporal.

The run in #750 composed graph-index, graph-clustering and graph-lexical
(`internal/smoke/stack_integration_test.go:87-93` at `755486ae`), and only graph-index dropped. The runs in #1098 had
graph-index, graph-lexical and graph-embedding following the entities, and only graph-embedding dropped. The run
in § 4 has all of them.

No open pull request changes these files: #1215 changes `processor/graph-index/README.md`, and #1216 has no files yet.
Merge order is free.

## 2. When the queue of one watch grows

Read in the source, not promised by either library:

- nats.go gives a subscription 64 MiB and 500,000 messages (`nats.go:5393-5395`, `:6116-6119`), and a bucket watch
  offers no way to change that (`jetstream/kv.go:1335-1361`).
- The server sends at most a window ahead, which grows to 32 MiB (`server/consumer.go:607-608`, `:5617`, `:6087-6092`).
  Past half of it, it asks for an answer (`:6063`), and the answer frees what was sent up to the question (`:6095`).
- nats.go answers when the reader reaches the question. A consumer that has sent nothing for 5 s sends a heartbeat that
  carries the open question (`server/consumer.go:5837-5839`; `js.go:223`), and nats.go answers that one at once
  (`nats.go`, `processMsg`, "Consumer Stalled").

So each 5 s in which the reader does not reach the question lets about 16 MiB more in: 16.8 MB / 5 s = 3.4 MB/s is the
rate below which the queue grows. Check against #750: graph-index took in 110 to 215 entities/s of about 8 KB, 0.9 to
1.8 MB/s, which predicts 8 to 12 MB more every 5 s. It measured 5 to 11.

A message counts for its header and data (`nats.go:889-892`, `:4137`). A key-only one counted for 73 bytes in § 4, so
500,000 messages is the limit it meets first.

## 3. How fast the readers that apply values take them in

One core of an Apple M3 Pro, 3,000 distinct entities, no NATS, three rounds each, 2026-12-29. The machine was not idle
(load average 7 on 12 cores). "No text" is about 2.3 KB: a name and ten links. "Long text" adds 900 words
drawn from 50,000, about 8.4 KB, which is hard on a word index.

| Reader | No text | Long text |
| --- | --- | --- |
| graph-lexical (`applier.deliver`) | 140 MB/s | 15 MB/s |
| graph-clustering (decode and `Maintainer.Upsert`) | 154 MB/s | 53 MB/s |
| graph-index-spatial (`index.apply`) | 189 MB/s | 420 MB/s |
| graph-index-temporal (`index.apply`) | 196 MB/s | 502 MB/s |

The websocket view, the vector cache and graph-ingest's sweep were not measured. The first and the last decode with the
same decoder as these four.

To run it again, save this as `processor/graph-lexical/zz_bench_test.go`, run
`go test -run '^$' -bench ZApply -benchtime 3x -cpu 1 ./processor/graph-lexical`, and delete the file. The other three
differ only in the package and the call that applies one entry.

```go
package graphlexical

import (
  "encoding/json"
  "fmt"
  "math/rand/v2"
  "strings"
  "testing"
  "time"

  "github.com/c360studio/semengine/graph"
  "github.com/c360studio/semengine/message"

  "log/slog"

  "github.com/c360studio/semengine/graph/entitytext"
  "github.com/c360studio/semengine/graph/follower"
)

func zbValues(b *testing.B, n, words int) (keys []string, vals [][]byte, total int) {
  b.Helper()
  at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
  r := rand.New(rand.NewPCG(1, 2))
  for i := range n {
    key := fmt.Sprintf("c360.dep.fleet.ops.doc.%06d", i)
    var sb strings.Builder
    for range words {
      fmt.Fprintf(&sb, "w%d ", r.IntN(50000))
    }
    st := graph.EntityState{ID: key, UpdatedAt: at}
    add := func(p string, o any) {
      st.Triples = append(st.Triples, message.Triple{Subject: key, Predicate: p, Object: o,
        Source: "bench", Timestamp: at, Confidence: 1})
    }
    add("test.doc.name", fmt.Sprintf("Document %d alpha beta", i))
    add("test.doc.description", sb.String())
    for j := range 10 {
      add(fmt.Sprintf("test.rel.link%d", j), fmt.Sprintf("c360.dep.fleet.ops.doc.%06d", r.IntN(n)))
    }
    v, err := json.Marshal(st)
    if err != nil {
      b.Fatal(err)
    }
    keys, vals, total = append(keys, key), append(vals, v), total+len(v)
  }
  return keys, vals, total
}

func BenchmarkZApply(b *testing.B) {
  for _, words := range []int{0, 900} {
    b.Run(fmt.Sprintf("words=%d", words), func(b *testing.B) {
      keys, vals, total := zbValues(b, 3000, words)
      b.SetBytes(int64(total))
      b.ReportMetric(float64(total)/3000, "B/entity")
      for b.Loop() {
        m, err := newLexicalMetrics(nil)
        if err != nil {
          b.Fatal(err)
        }
        a := newApplier(entitytext.New(nil, defaultMaxTextLen), defaultMaxTextLen,
          func(string, uint64) {}, m, slog.Default())
        for i := range keys {
          e := follower.Entry{Key: keys[i], Revision: uint64(i + 1), Value: vals[i], Bytes: len(vals[i])}
          if _, _, err := a.deliver(e); err != nil {
            b.Fatal(err)
          }
        }
      }
    })
  }
}
```

## 4. Every reader together, today and with keys only

One seed and one restart of each, 20,000 entities, 181 MB in `ENTITY_STATES`, an embedder that takes 50 ms for each text,
`max_pending` 512 MiB, Apple M3 Pro. Source, full output and limits: <https://github.com/C360Studio/semengine/pull/1217#issuecomment-8192295957>.
Peak MB queued in nats.go for each watch; the limit is 67.1. Only the cells in bold dropped messages.

| Reader | Seed, today | Seed, keys only | Restart, today | Restart, keys only |
| --- | --- | --- | --- | --- |
| graph-embedding's follower | **67.1** (2,387 dropped) | 1.1 | 33.1 | 1.0 |
| embedding Worker | **67.1** (16,984 dropped) | **67.1** (19,455 dropped) | 13.7 | 4.8 |
| graph-lexical | 0.4 | 0.1 | 32.9 | 32.9 |
| graph-clustering | 0.1 | 0.1 | 32.3 | 32.0 |
| vector cache | 0.0 | 0.0 | 31.0 | 30.6 |
| graph-embedding's scan in `Start` | empty bucket | empty bucket | 30.3 | 29.9 |
| graph-ingest's boot sweep | empty bucket | empty bucket | 14.9 | 7.1 |
| graph-index-spatial | 0.1 | 0.1 | 8.7 | 7.2 |
| graph-index-temporal | 0.1 | 0.1 | 7.9 | 8.6 |
| websocket output's view | 8.5 | 22.3 | 7.5 | 8.8 |
| graph-index (keys only in all four) | 1.3 | 1.3 | 1.0 | 1.0 |
| the server's side of the connection | 25.3 | 17.1 | 147.8 | 166.3 |

The restart took 16.7 s today and 16.6 s with keys only. The server closed no connection.
