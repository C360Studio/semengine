# Notes: the probe for #973

All runs on main at `b1b70571` (12 cores, load 3.6 to 8.7 during the runs), with
`go test -race -tags=integration -count=1 -run TestThreeNodeCluster -timeout 90s ./internal/maxdelivery` unless named
otherwise. The debug line (local only, removed) printed each node's state to standard error whenever it changed, from
inside the convergence wait in `runThreeNodeCluster`: name, distinct routed servers, `JetStreamIsCurrent`,
`JetStreamIsLeader`, and `len(JetStreamClusterPeers())`.

## Before the change: 2 of 15 runs hung

Both hung runs end on the seed (`S1`) as leader counting two peers, with every node routed to the other two and
current. The state never changed again until the 90-second timeout.

```text
run 7:  0s [{Name:S1 Routed:1 Current:false Leader:false Peers:0} {Name:S2 Routed:1 Current:false Leader:false Peers:0} {Name:S3 Routed:0 Current:false Leader:false Peers:0}]
run 7:  21ms [{Name:S1 Routed:2 Current:false Leader:false Peers:0} {Name:S2 Routed:2 Current:false Leader:false Peers:0} {Name:S3 Routed:2 Current:false Leader:false Peers:0}]
run 7:  178ms [{Name:S1 Routed:2 Current:true Leader:false Peers:0} {Name:S2 Routed:2 Current:false Leader:false Peers:0} {Name:S3 Routed:2 Current:false Leader:false Peers:0}]
run 7:  199ms [{Name:S1 Routed:2 Current:true Leader:true Peers:2} {Name:S2 Routed:2 Current:true Leader:false Peers:0} {Name:S3 Routed:2 Current:true Leader:false Peers:0}]
run 14: 0s [{Name:S1 Routed:1 Current:false Leader:false Peers:0} {Name:S2 Routed:1 Current:false Leader:false Peers:0} {Name:S3 Routed:0 Current:false Leader:false Peers:0}]
run 14: 21ms [{Name:S1 Routed:2 Current:false Leader:false Peers:0} {Name:S2 Routed:2 Current:false Leader:false Peers:0} {Name:S3 Routed:2 Current:false Leader:false Peers:0}]
run 14: 499ms [{Name:S1 Routed:2 Current:true Leader:true Peers:2} {Name:S2 Routed:2 Current:true Leader:false Peers:0} {Name:S3 Routed:2 Current:true Leader:false Peers:0}]
```

## Why the seed leaves itself out (nats-server v2.15.3)

- `JetStreamClusterPeers` (`server/jetstream_cluster.go:961-988`) keeps a metadata group member only when the
  server's record for it (`nodeToInfo`) exists, is online, has JetStream, and has received stats.
- A server writes its own record only in `NewServer`, and only when its options turn JetStream on
  (`server/server.go:836-850`). Its stats updates change that record only if it already exists
  (`server/events.go:1030-1041`), and it does not hear its own stats messages. The other writes are for remote servers
  (`route.go:2388`, `events.go:1697`, `events.go:1739`, `events.go:1844`).
- The seed is built without JetStream and turns it on by `ReloadOptions`, so it has no record of itself. As leader it
  counts the other two members only.
- `Jsz` reports `Meta.Size` from the Raft group's own size (`server/monitor.go:3348-3356`), which does not read those
  records.

## First proposal, not adopted: the metadata group size

The first proposal judged convergence on the leader's `Jsz` metadata group size (`MetaSize`). The judge ruled it out
because that size says nothing about received stats, which stream placement needs. With the same debug line plus
`MetaSize`, 30 of 30 runs passed. The seed led in 4 of them (runs 12, 20, 22 and 27); the final state of each:

```text
run 12: 184ms [{Name:S1 Routed:2 Current:true Leader:true Peers:2 MetaSize:3} {Name:S2 Routed:2 Current:true Leader:false Peers:0 MetaSize:3} {Name:S3 Routed:2 Current:true Leader:false Peers:0 MetaSize:3}]
run 20: 353ms [{Name:S1 Routed:2 Current:true Leader:true Peers:2 MetaSize:3} {Name:S2 Routed:2 Current:true Leader:false Peers:0 MetaSize:3} {Name:S3 Routed:2 Current:true Leader:false Peers:0 MetaSize:3}]
run 22: 246ms [{Name:S1 Routed:2 Current:true Leader:true Peers:2 MetaSize:3} {Name:S2 Routed:2 Current:true Leader:false Peers:0 MetaSize:3} {Name:S3 Routed:2 Current:true Leader:false Peers:0 MetaSize:3}]
run 27: 172ms [{Name:S1 Routed:2 Current:true Leader:true Peers:2 MetaSize:3} {Name:S2 Routed:2 Current:true Leader:false Peers:0 MetaSize:3} {Name:S3 Routed:2 Current:true Leader:false Peers:0 MetaSize:3}]
```

Without the debug line: 40 of 40 targeted runs passed, and 5 of 5 shuffled whole-package runs passed.

## The revised change: count the leader's remote peers

Convergence requires the leader to list exactly two names other than its own in `JetStreamClusterPeers()`. The debug
line also printed the leader's raw list (`leaderList=<leader>:<names>`): 60 of 60 runs passed. The seed led in 4 of
them (runs 29, 30, 48 and 49) and listed only the other two; in the other 56 the leader listed all three. The final
state of each seed-led run:

```text
run 29: 498ms [{Name:S1 Routed:2 Current:true Leader:true Peers:2} {Name:S2 Routed:2 Current:true Leader:false Peers:0} {Name:S3 Routed:2 Current:true Leader:false Peers:0}] leaderList=S1:[S3 S2]
run 30: 275ms [{Name:S1 Routed:2 Current:true Leader:true Peers:2} {Name:S2 Routed:2 Current:true Leader:false Peers:0} {Name:S3 Routed:2 Current:true Leader:false Peers:0}] leaderList=S1:[S2 S3]
run 48: 263ms [{Name:S1 Routed:2 Current:true Leader:true Peers:2} {Name:S2 Routed:2 Current:true Leader:false Peers:0} {Name:S3 Routed:2 Current:true Leader:false Peers:0}] leaderList=S1:[S2 S3]
run 49: 332ms [{Name:S1 Routed:2 Current:true Leader:true Peers:2} {Name:S2 Routed:2 Current:true Leader:false Peers:0} {Name:S3 Routed:2 Current:true Leader:false Peers:0}] leaderList=S1:[S2 S3]
```

Without the debug line, on the change committed as `4905bb5a`: 40 of 40 targeted runs passed, and 5 of 5 runs of the whole
package under `go test -race -failfast -tags=integration -count=1 -shuffle=on -timeout 4m ./internal/maxdelivery`
passed (about 15.5 s each, load 7.4 to 7.9 on 12 cores).
