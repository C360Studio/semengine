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

**Candidates**, 10,000 listings a cell, short listings. "Watch again" ran at load 33 falling to 16; the other two later,
in four processes side by side, at load 2 rising to 10:

| Bucket, writers | Names check | Watch again once | Watch again up to 3 times | Read on by message |
| --- | --- | --- | --- | --- |
| history 1, 1 | 0 | 1 | 0 | 0, at 13 ms a listing |
| history 1, 5 | 0 | 328 | 20 | stopped: 3 listings hit 5 s |
| history 5, 1 | 0 | 0 | 0 | stopped: 3 listings hit 5 s |
| history 5, 5 | 0 | 0 | 0 | stopped: 3 listings hit 5 s |

The names check took 1.9 to 2.7 ms a listing. It asked for no names in 20,000 quiet listings and in 20,000 with one
writer outside the filter, and for names in 39,997 of 40,000 with writers on the listed keys.

**The last sequence under a filter** (`GetLastMsgForSubject`), load 2 to 3, quiet, the newest write outside every filter
but the whole bucket's. Medians: 30 reads, 5 names requests, 5 watches:

| Keys | Filter | Matches | Last under filter | Names | Watch |
| --- | --- | --- | --- | --- | --- |
| 66,000 | `acme.ops.>` | 66,000 | 1.0 ms | 62 ms | 74 ms |
| 66,000 | pattern, one fixed part | 66,000 | 0.8 ms | 67 ms | 84 ms |
| 66,000 | one key / no key | 1 / 0 | 0.2 / 0.2 ms | 0.2 / 0.2 ms | 0.5 to 1.1 / 0.5 ms |
| 150,000 | `acme.ops.>` | 150,000 | 2.2 ms | 250 ms | 173 ms |
| 150,000 | pattern, one fixed part | 150,000 | 1.5 ms | 242 ms | 167 ms |
| 150,000 | one key / no key | 1 / 0 | 0.2 / 0.2 ms | 0.2 / 0.2 ms | 0.5 to 1.2 / 0.5 ms |

The worst single read was 2.7 ms quiet and 5.2 ms under five writers. The bucket's own last sequence took 0.2 to 0.3 ms.
With a newest value of 1 KB, 64 KB and 900 KB the read took 0.5 to 0.8 ms.

**Large stores**, `acme.ops.>`, 20 listings a cell, mean times, load 10 falling to 7:

| Keys | Load | Short | Watch | Last under filter | Names and reads |
| --- | --- | --- | --- | --- | --- |
| 66,000 | none | 0 | 83 ms | 1.1 ms | not asked |
| 66,000 | 5,400 writes a second outside the filter | 0 | 86 ms | 1.2 ms | not asked |
| 66,000 | 7,500 overwrites a second | 0 | 108 ms | 0.9 ms | 87 ms |
| 150,000 | none | 0 | 187 ms | 2.6 ms | not asked |
| 150,000 | 6,700 writes a second outside the filter | 0 | 241 ms | 2.4 ms | not asked |
| 150,000 | 9,900 overwrites a second | 0 | 215 ms | 1.3 ms | 330 ms |

Today's listing was short in 20 of 20 at both sizes under overwrites, in an earlier run at load 11 to 15.

**With keys being created** the same run stopped at both sizes after three listings hit 5 s. By its write counts, those
stores had grown to about 700,000 keys, and the probe read the added keys one by one. Two more runs, without a limit:

| Keys | Writers | Today | Checked, keys read one by one | Checked, 16 at a time |
| --- | --- | --- | --- | --- |
| 66,000 to 113,000 | 5, 11,000 to 15,000 keys a second | 84 to 123 ms | 299 to 463 ms | 173 to 221 ms |
| 150,000 to 289,000 | 5, 12,000 to 16,000 keys a second | 185 to 306 ms | 763 to 1,543 ms | 507 to 797 ms |

| Keys (load 5 to 12) | Writers, overwriting | Today | Names alone |
| --- | --- | --- | --- |
| 300,000 | 1 or 5 | 0.3 to 1.0 s | 0.7 to 1.9 s |
| 600,000 | 1 or 5 | 0.6 to 1.1 s | 2.6 to 4.1 s |

The names of 66,000 keys are one 7.9 MB reply. The server sends it past its 1 MB `max_payload`.

**Deletes and re-creations** (12 keys, one writer each, 3,000 listings a side): of the keys present for the whole call,
the check left out 0 and named 0 deleted ones, in 5,408 checks at history 1 and 6,844 at history 5. Today's listing
left out 2,385 at history 1.

**Names in several replies**, second run, load 2 to 5. A probe paged the names with the offset moved on by the whole
reply, and by the reply less 1 or 1,000 names, each further reply having to start at or before the end of the last.

100,001 names, K the last; between the two replies some names before K were removed and as many created after it. The
server's total stayed at 100,001:

| Removed and created | No overlap | 1 name | 1,000 names |
| --- | --- | --- | --- |
| 1 | K left out, no error | refused | K named |
| 999 | K left out, no error | refused | K named |
| 1,000 | K left out, no error | refused | refused |

150,000 names that stay, about 900 more created a second, 20 rounds a cell, the two loads side by side:

| Load | No overlap | 1 name | 1,000 names |
| --- | --- | --- | --- |
| created only | 0 left out, 292 ms | 0 left out, 0 refused, 320 ms | 0 left out, 0 refused, 330 ms |
| created, and as many removed | 7 left out a name, 284 ms | 0 left out, 11 refused, 294 ms | 0 left out, 0 refused, 295 ms |

Quiet, 25 rounds: 276, 268 and 248 ms.

**nats.go's paging of names** (`jetstream/stream.go`, `Info` with a subject filter) sends the number of distinct names
so far as the next offset. A name created between two replies moves the rest along, and the loop asks for the same last
name again without end. At 150,000 keys: 0.47 s when quiet; with keys being created, still running at the 20 s limit,
259 MB received.

**Not measured:** a replicated bucket, a slow machine or link, a store past 600,000 keys.
