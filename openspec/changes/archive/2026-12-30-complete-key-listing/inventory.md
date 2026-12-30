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
| semteams `internal/persona/manager.go:145` *new*, five versions kept | a persona missing from the list |
| semteams `internal/agentic/tools/executors/lazy_loops_kv.go:30` *new*, ten versions kept | nothing: the tool it is made for does not call it |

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

## 4. The second check, after review round 1

The review of `d988c108` measured what the first check, a direct read of the last matching entry, costs its user: a user
who may not publish to `$JS.API.DIRECT.GET.KV_<bucket>.>` can no longer list, and a listing over a 900,000-byte value
receives 901,106 bytes. Three more findings are answered in the design: a cancel during the check (D5), mirrors (D7),
and a "no message" for a name the server had just given (D1, which no longer reads entries by name).

A probe of the check in D1, 2026-12-29, load 2 to 5, no race detector. Source and output are on PR #1219.

**Is the start of a "last" consumer right?** 16,000 creations while three writers overwrote one key, history 1 and 5:
none started below an entry already acknowledged. In the same loop a new watch from that entry never said that nothing
was there. A second run of 16,000 agreed on the start, and the new watch wrongly said once that nothing was there.

**Small buckets**, 5 keys, 5,000 listings a cell:

| Writers | Short or failed, history 1 / 5 | Mean, history 1 / 5 | Names asked, of 10,000 | Most entries read on |
| --- | --- | --- | --- | --- |
| none | 0 / 0 | 1.1 / 0.6 ms | 0 | 0 |
| one, outside the filter | 0 / 0 | 0.7 / 0.7 ms | 0 | 0 |
| one, on the keys | 0 / 0 | 1.3 / 0.9 ms | 9,874 | 1 |
| five, on the keys | 0 / 0 | 1.0 / 1.0 ms | 9,967 | 4 |

**Deletes, purges and re-creations**, 12 keys, 3,000 listings a side: 0 left out and 0 deleted ones named, in 9,298 key
checks at history 1 and 9,295 at history 5.

**Large stores**, 20 listings a cell, none short. "Created" is about 800 to 1,100 keys a second, the rest 10,000 to
20,000 writes a second. "Narrow" matches 100 keys:

| Keys | Load | Filter | Median | Slowest | Watch | Is anything newer? | Names |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 66,000 | none | narrow | 2.2 ms | 3.2 ms | 0.5 ms | 1.5 ms | not asked |
| 66,000 | none | broad | 77 ms | 88 ms | 64 ms | 13 ms | not asked |
| 66,000 | outside the filter | broad | 82 ms | 86 ms | 68 ms | 13 ms | not asked |
| 66,000 | overwrites | narrow | 1.1 ms | 2.4 ms | 0.5 ms | 0.4 ms | 0.1 ms |
| 66,000 | overwrites | broad | 145 ms | 156 ms | 67 ms | 6 ms | 71 ms |
| 66,000 | created | broad | 137 ms | 144 ms | 65 ms | 9 ms | 62 ms |
| 150,000 | none | narrow | 1.6 ms | 1.8 ms | 0.4 ms | 0.9 ms | not asked |
| 150,000 | none | broad | 153 ms | 156 ms | 140 ms | 12 ms | not asked |
| 150,000 | outside the filter | broad | 161 ms | 165 ms | 149 ms | 12 ms | not asked |
| 150,000 | overwrites | narrow | 1.2 ms | 5.5 ms | 0.7 ms | 0.3 ms | under 0.1 ms |
| 150,000 | overwrites | broad | 427 ms | 462 ms | 148 ms | 9 ms | 273 ms |
| 150,000 | created | broad | 403 ms | 423 ms | 144 ms | 9 ms | 251 ms |

Reading on took 0.1 ms or less in each. At 600,000 keys, 5 listings a cell: 0.6 s quiet, and 3.3 to 3.4 s under one or
five writers, 2.7 s of it the names. A store that grew from 150,000 keys by 14,500 a second: 20 listings, none failed,
median 1.1 s, slowest 3.7 s, 15,486 entries read on in the mean. The first check failed 3 of 20 in a run of that kind.

**Permissions.** A user who may publish only to `$JS.API.STREAM.INFO.KV_<bucket>`,
`$JS.API.CONSUMER.CREATE.KV_<bucket>.>`, `$JS.API.CONSUMER.DELETE.KV_<bucket>.>` and `$JS.FC.>`: 1,000 listings, all
complete, half of them with a writer. Without the delete: complete, and 5 s late, as today. A consumer that was not
deleted was gone after 1.3 s.

**Values.** A listing of two keys received 1,638 bytes with 1-byte values and 1,668 with 900,000-byte values.

**Limits on consumers.** On a stream that allows one consumer, 200 of 200 listings were complete, each by the names.

**A mirror** in the same account lists as empty, without an error, as before.

**Not measured:** as in § 3. The limits are in § 5.

## 5. Limits, after the second ruling

Same day and versions, load 2 to 6. The inactivity threshold is unset. This check also had two rules that the owner's
ruling cut (D9): no check consumer on a stream with its own limit, and no names over a link they might close. "With the
rules" marks what they changed; everything else here holds for the check as designed. Source and output are on PR #1219.

**§ 4 again with this form.** 40,000 listings of 5 keys, 6,000 with deletes and every large-store cell: none short,
none failed. 66,000 keys: 77 ms quiet, 144 ms overwritten. 150,000: 152 and 435 ms. 600,000 overwritten: 3.4 s,
slowest 3.5 s. The growing store: slowest 3.7 s. At most 5 entries read on with 5 keys.

**Each limit in D8's second table**, on a server of its own, one listing of 2 quiet keys: the watch alone, the check
with the fixed second, and the check as designed. Two rows refuse the watch itself: `ConsumerLimits.MaxAckPending`,
and work queue retention. Of the rest, the check as designed is complete in every one, and the fixed second fails in
one, the 500 ms inactivity threshold: `10153 consumer inactive threshold exceeds system limit of 500ms`. Accounts were
also run with `max_mem: 0`, and streams with interest retention and in memory.

**How long a check consumer stays** when nobody deletes it: 5.4 and 5.5 s by default, 0.9 s on the 500 ms stream.

**Places taken**, two listings at a time, 2,000 a cell, refused:

| Room for | Watch alone | Stream's limit | Stream's limit, with the rules | Account's limit |
| --- | --- | --- | --- | --- |
| 2 | 0 | 106 | 0 | 176 |
| 3 | 0 | 0 | 0 | 0 |
| 4 | 0 | 0 | 0 | 0 |

A user who may not delete consumers, six listings in a row, stream with room for two: all complete with the watch alone
and with the rules; with the check as designed, only the first. With room for one, only the first is complete
today too.

**Over a leaf node link** (a hub with JetStream, a leaf without, a shared system account): 20,000 keys, one
writer, 3 of 3 listings failed after 5 s and the link went down. 5,000 keys passed. The same on one server with
`max_pending: 1MB`: 3 of 3 failed and the client was disconnected. With the rules the link was never lost:

| Keys | Writes a second | From the stream's own server | From behind the link |
| --- | --- | --- | --- |
| 5 | 0 to 50,000 | 500 of 500 complete | 500 of 500 complete |
| 20,000 | 0 | 100 of 100 complete | 89 of 89 complete |
| 20,000 | 100 | 100 of 100 complete | 74 of 74 complete |
| 20,000 | about 700 and more | 181 of 181 complete, at most 0.3 s | 6 of 6 failed after 5 s |

**The leaf node's own remedy**, for the check as designed: 20,000 keys, one writer, 3 listings each. With the default
`max_payload` all 3 failed and the link went down; with `max_payload: 8MB` on the leaf node alone all 3 were complete
and the link stayed up. Quiet listings were complete with both.

**Who has these limits:** a code search of the organization on 2026-12-29 found no server or stream that limits its
consumers (the recorded server states say `-1`), no `max_pending` below the default (semsource sets 512 MB), and no leaf
node configuration.

**Not measured:** a link with more than one leaf node in a row, and as in § 3. Clusters are in § 6.

## 6. A cluster, for the owner's ruling on scope

2026-12-29, three nats-server 2.15.4 nodes in one process, load 2 to 8, no race detector. The check as designed,
today's listing and "names always" (step 1 skipped) took turns while the same writers ran. The client was on a node
that does not lead the stream, the writers on all three. Source and output are on PR #1219.

| Replicas | Keys | Writes a second | Listings each | Today: short | The check: short | Names always: short | Median, today / check / always |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 5 | none | 2,000 | 0 | 0 | 0 | 0.5 / 0.8 / 0.6 ms |
| 1 | 5 | 44,800 | 2,000 | 787 | 0 | 0 | 0.7 / 1.2 / 0.8 ms |
| 1 | 2,000 | none | 690 | 0 | 0 | 0 | 2.7 / 3.7 / 4.8 ms |
| 1 | 2,000 | 21,900 | 405 | 10 | 0 | 0 | 4.7 / 7.9 / 6.9 ms |
| 3 | 5 | none | 2,000 | 0 | 0 | 0 | 0.5 / 0.8 / 0.6 ms |
| 3 | 5 | 22,300 | 2,000 | 431 | 0 | 0 | 0.7 / 1.3 / 0.9 ms |
| 3 | 2,000 | none | 746 | 0 | 0 | 0 | 2.6 / 3.6 / 4.3 ms |
| 3 | 2,000 | 18,700 | 409 | 6 | 0 | 0 | 4.7 / 7.7 / 6.7 ms |

No listing of the three kinds failed or was refused, and no check consumer was left on a stream at the end of a cell.

**The start of a "last" consumer** under three writers: with one replica 0 of 21,466 lay below an entry acknowledged
before the request, with three 12 of 18,485, by up to 16 entries.

**One server late**, by delaying its links to the other two; the leader and the client on the quick ones; 20 keys:

| Late by | Replicas | Listings each | Today: short | The check: short | Names always: short | Median, today / check / always |
| --- | --- | --- | --- | --- | --- | --- |
| 2 ms | 1 | 4,450 | 1,523 | 0 | 0 | 0.6 / 1.1 / 0.8 ms |
| 2 ms | 3 | 932 | 123 | 0 | 0 | 0.8 / 5.3 / 1.0 ms |
| 20 ms | 1 | 4,616 | 1,671 | 0 | 0 | 0.6 / 1.1 / 0.8 ms |
| 20 ms | 3 | 115 | 20 | 0 | 0 | 1.0 / 42 / 1.1 ms |

The late server is also late to create the consumer, which hides its being behind. A server that is late only in
applying writes was not made.

**66,000 keys** from another node, 20 listings a cell: complete, no link between nodes lost, no client disconnected.
With one replica and 9,500 writes a second: 74 ms today, 153 ms with the check, 144 ms with the names always.

**Leaders that step down** every 0.7 s, one writer. Two runs of the first row, one of which stopped before the last:

| Who steps down | Replicas | Listings each | Today: short / failed | The check | Names always |
| --- | --- | --- | --- | --- | --- |
| The stream's leader, 44 times | 3 | 4,043 | 81 / 0 | 0 / 1 | 0 / 2 |
| The cluster's leader, 56 times | 1 | 4,575 | 213 / 1,347 | 0 / 1,342 | 0 / 1,343 |
| The cluster's leader, 23 times | 3 | 2,087 | 69 / 582 | 0 / 582 | 0 / 580 |

**Room for few consumers**, one replica, two listings at a time for 3 s, refused: with room for two, 1,198 of 8,478
with the check and 0 of 9,837 today. With room for three, four and six, and without a limit for one and eight at a
time: none.

**Not measured:** clusters joined by gateways, nodes on separate machines, and a server that stops during a listing.

## 7. A watch that is resumed, after review round 2

2026-12-29, nats-server 2.15.4. Source and output are on PR #1219.

**One server, 40,000 keys, five versions kept, the connection dropped while the watch delivers.** Before the listing
one key was deleted and written again, another written and deleted.

| 60 drops each | Wrong lists | Failed |
| --- | --- | --- |
| The check before 3.7 | 60 | 0 |
| The check with the newest entry and the sequence | 0 | 0 |

With room for one consumer on the stream, 30 of 30 drops ended in an error and no keys: the resumed watch was refused.
nats.go sometimes sees the gap only at a heartbeat, seconds later. A `KVStore` listing then ends at its 5 s limit with
an error. The check before 3.7 waited like that too.

Nobody wrote to the bucket during these listings. Overwrites after the check can still make a list wrong; that history is
derived from the source and was not run (design D1).

**How far there is to read**, one version kept, five writers, 15 s each, load 6: with 5 keys 9,936 listings, 6
sequences on average and 36 at most; with 66,000 keys 84 listings, 248 and 482. None was short.

**How long the configuration bucket is open to a drop**, five versions of each key, 200 listings each: median 0.9 ms
for 20 keys, 1.2 ms for 100, 4.5 ms for 1,000 and 17 ms for 10,000; slowest 67 ms. How many keys consumers' buckets
hold is not known.

**Three nodes in one process, as in § 6, load 3 to 8.** The start of a "last" consumer under three writers:

| Replicas | Starts each | Below an acknowledged entry, on any server | On the server that answered for the names | Consumers made for one |
| --- | --- | --- | --- | --- |
| 1 | 17,948 | 0 | 0 | 1 |
| 3 | 9,671 | 1 | 0 | 3.0 on average, 28 at most |

One in 9,671 is too few for the last column but one to prove much. The reason is in the source: the names and the start
are read from the same server's store, the names first.

| Three replicas, five versions, 20 drops each | Right | Wrong |
| --- | --- | --- |
| Names always, no sequence | 0 | 20 |
| Names first, then the sequence from their server | 20 | 0 |

Both rows took the sequence from the names' server, and the first threw it away. So this shows that the sequence helps on
this history, not that the server it comes from matters, and nothing about elections.
