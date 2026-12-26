# Probe: subjects outside a stream

A temporary integration test in package `config`, compiled in with `go test -tags integration -overlay` at `17bd6116`,
on the pinned nats-server 2.15.3 with nats.go v1.56.0. Nothing was written to the tree. `EnsureStreams` created `PROBE`
with subjects `["probe.a.>"]` and `NOSUB` from an entry with no subjects.

```text
NOSUB live subjects=["NOSUB"]
NOSUB second boot err=<nil>
NOSUB live subjects after second boot=["NOSUB"]
publish probe.a.x err=<nil>
publish probe.b.x err=nats: no response from stream
publish NOSUB err=<nil>
consumer filter [probe.a.x] create err=<nil> delivered=1
consumer filter [probe.>] create err=<nil> delivered=1
consumer filter [probe.b.>] create err=<nil> delivered=0
consumer filter [other.x] create err=<nil> delivered=0
consumer filter [probe.a.> probe.b.>] create err=<nil> delivered=1
```

Each fetch waited 500 ms. `TestPortSubjectVerdictsMatchTheServer` will keep the four cases the design rests on.

## Several stream subjects together

The same method and versions, on 2026-12-26. `SPLIT` lists `["a.*", "a.*.>"]` and `GAP` lists `["b.*", "b.*.*.>"]`.

```text
publish a.x err=<nil>
publish a.x.y err=<nil>
publish a.x.y.z err=<nil>
publish a.x.y.z.w err=<nil>
publish b.x err=<nil>
publish b.x.y err=nats: no response from stream
publish b.x.y.z err=<nil>
publish b.x.y.z.w err=<nil>
```

`SPLIT` stores every length `a.>` can name; `GAP` misses one.
