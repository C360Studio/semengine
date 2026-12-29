# Inventory: who lists keys, and what was measured

Base `f82f950e`, nats.go v1.56.0, nats-server v2.15.4 (`go.mod:17-18`, `internal/harness/natsfixture/nats-image`).
Consumers were read on 2026-12-29 at semsource `3ee1c5ce` and semteams `6d329c7f`.

## 1. Every caller of the listing

All reach `keysByFilter` (`natsclient/kv.go:655`). The issue's list was written at `b4def72`; its line numbers have
moved, `graph-index`'s incoming read now uses `KeysByPrefixDirect`, and six callers were not on it (marked *new*).

| Caller | What a missing key costs |
| --- | --- |
| `processor/graph-ingest/query.go:323`, `:335`: `prefix`, `prefixIDs`, and what is built on them | an entity is missing from the answer and the total |
| `pkg/lifecycle/manager_query.go:64`: `List` | a participant is missing; its spec promises every match |
| `service/graph_triples_http.go:259` | triples missing from the answer |
| `processor/graph-index/query.go:208`, `:280`, `:377`, `:379`, `:586`: alias, predicate, name | a row missing from the answer |
| `processor/graph-index/owner_reconcile.go:414` | a stale row is not removed. One writer per entity, so not expected |
| `processor/rule/deadline_sweep.go:433` through `state_tracker.go:170` | a deadline is not armed until the next start |
| `processor/rule/state_tracker.go:275` *new*: delete an entity's records | a record is left behind |
| `config/manager.go:1328`, `:1629`, **at boot** | a configuration entry is not loaded, if it is written during the start |
| `config/key_family.go:340` *new*, **at boot**, through `processor/rule/config_manager.go:183` | a rule stored without a pack is not reported |
| `config/key_family.go:290`: `Names` | a member is missing |
| `graph/clustering/storage.go:64` | a group is missing for one pass |
| `natsclient/kv_direct.go:75` *new*: `KeysByPrefixDirect` past 1,024 entries, for `graph-index`'s incoming | an edge missing from the answer |
| `service/message_logger_http.go:417` | a debug surface |
| `natsclient/storagereport/storage_report.go:708` | nothing: a row to delete waits for the next collection |
| semsource `cmd/semsource/config_drift.go:81` *new* | a component key is not pruned at boot |
| semteams `internal/agentic/tools/executors/register_graph_query.go:112` *new* | an entity missing from a tool's answer |
| semteams `internal/agentic/loop/trajectory_reader.go:80` *new* | nothing: its records are written once |

Production code here opens buckets only at `natsclient/client.go:1602`, `:1610`, `:1620`, `:1652` and
`kv_direct.go:71`. semteams' trajectory reader gets a bucket opened with nats.go (`component.go:915` there).

**Watchers that trust the same marker, not changed here.** They keep reading after it, so the key arrives as the next
write: `graph/follower/follower.go:322`, `pkg/graphview/view.go:290`, `config/key_family.go:376` (refuses a start that
raced a write, PR #827). `processor/graph-ingest/poison_inventory.go:281` stops at the marker. Only graph-ingest writes
that bucket, it checks what it writes, and it does so after this sweep; its comment claims more than is true and is
corrected (task 2.7).

## 2. Why a key is left out

- nats.go ends the snapshot when it has received as many entries as were waiting at the start, or when the server
  reports none waiting (`jetstream/kv.go:1327`).
- An overwrite removes the old entry. The server lowers the waiting count at once (`server/consumer.go:7211-7217`,
  `stream.go:5686`) and raises it for the new entry later, from a queue (`consumer.go:7277-7290`). A delivery between
  the two reports 0.
- **Measured:** with the watch left open past the marker, every missed key (3,622 of 3,622, history 1 and 5) arrived
  later, at a sequence past the last one delivered. All but three of 1,841 short snapshots ended with the count at 0.

## 3. Measurements, 2026-12-29

One machine, shared with other agents' runs; the one-minute load average is given. Probe source and full output are on
PR #1219. Writers overwrite without pause.

**Reproduction** (load 12 rising to 49), 2,000 listings a cell, short listings:

| Bucket | Writers | `FilteredKeys` | `KeysByPrefix` | nats.go `ListKeysFiltered` |
| --- | --- | --- | --- | --- |
| history 1 or 5 | none | 0 | 0 | 0 |
| history 1 | 1 | 189 | 175 | 202 |
| history 1 | 5 | 461 | 468 | 444 |
| history 5 | 1 | 135 | 166 | 375 |
| history 5 | 5 | 0 | 0 | 0 |

`graph.ingest.query.prefix`: 467 of 2,000 replies short, `prefixIDs`: 453 (load 12). Without writers: 0 and 0.

**Candidates** (load 33 falling to 16), 10,000 listings a cell, short listings:

| Bucket, writers | Names check | Watch again once | Watch again up to 3 times |
| --- | --- | --- | --- |
| history 1, 1 | 0 | 1 | 0 |
| history 1, 5 | 0 | 328 | 20 |
| history 5, 1 | 0 | 0 | 0 |
| history 5, 5 | 0 | 0 | 0 |

"Nothing changed since the last entry" held in 10,000 of 10,000 quiet listings and in 1 of 40,000 under writers.

**Large stores** (load 11 to 15), 20 listings a cell, mean times. "Get" is the keys read one by one after the names:

| Keys | Load | Short today | Short checked | Watch | Check | Get |
| --- | --- | --- | --- | --- | --- | --- |
| 66,000 | none | 0 | 0 | 109 ms | 0.6 ms | 0 |
| 66,000 | 3,900 overwrites a second | 20 | 0 | 89 ms | 98 ms | 5 |
| 66,000 | 9,600 new keys a second | 0 | 0 | 165 ms | 384 ms | 553 |
| 150,000 | none | 0 | 0 | 222 ms | 0.7 ms | 0 |
| 150,000 | 5,700 overwrites a second | 20 | 0 | 191 ms | 336 ms | 14 |
| 150,000 | 14,300 new keys a second | 0 | 0 | 335 ms | 1,803 ms | 3,347 |

The names of 66,000 keys are one 7.9 MB reply. The server sends it past its 1 MB `max_payload`. For a filter that
matches one key of 150,000, the names took 0.4 ms and the watch 28 ms.

**Deletes and re-creations** (12 keys, one writer each, 3,000 listings a side): of the keys present for the whole call,
the check left out 0 and named 0 deleted ones, in 4,999 checks at history 1 and 6,850 at history 5. Today's listing
left out 2,224 at history 1.

**nats.go's paging of names** (`jetstream/stream.go`, `Info` with a subject filter) sends the number of distinct names
so far as the next offset. A name created between two replies moves the rest along, and the loop asks for the same last
name again without end. At 150,000 keys: 0.47 s when quiet; with keys being created, still running at the 20 s limit,
259 MB received.

**Not measured:** a replicated bucket, a slow machine, a store past 150,000 keys.
