# Probe: a warm graph-index restart with its records in place (#108)

Base: `main` at 3fbc6eb3. Test: `TestProbeRestart108` in `processor/graph-index/probe108_integration_test.go`. Host: Apple
M3 Pro (12 cores), NATS in Docker Desktop (pinned image, nats-server 2.15.4), nats.go 1.56.0, go1.27.5. No other
agent's run was on the machine.

```bash
PROBE_108_SIZE=40000 PROBE_108_REPEATS=3 go test -tags integration -count=1 -timeout 60m \
  -run '^TestProbeRestart108$' -v ./processor/graph-index
```

`ready` is the time from calling `Start` until graph-index answers queries. The time is read once a millisecond. Each
entity has 12 index rows, as in the #765 probe. The records are built first, on 16 lanes; that phase is `cold-build`.

- `raw-keys-only-replay`: the keys-only watch alone, up to its end-of-replay marker.
- `warm`: stop and start over an unchanged store.
- `resent-while-down`: every entity written again with equal statements before the start, so every revision is new.
- `server-restarted`: the NATS container stopped and started before the start. The Docker machine's file cache stays
  warm, so this is not a host reboot.

## Raw output

```text
nats-server 2.15.4, nats.go 1.56.0, go1.27.5
seeded 10000 entities in 210ms
RESULT cold-build             n=10000 workers=16 ready=9.708s start_returned=0.016s per_entity=0.971ms listings=40000 row_writes=120000 record_gets=10000 record_puts=20000 index_messages=120000 failed=0 load={ 2.33 1.77 1.79 }
RESULT raw-keys-only-replay   n=10000 delivered=10000 took=0.011s
RESULT raw-keys-only-replay   n=10000 delivered=10000 took=0.011s
RESULT raw-keys-only-replay   n=10000 delivered=10000 took=0.013s
RESULT warm                   n=10000 workers=1  ready=3.142s start_returned=0.009s per_entity=0.314ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.38 2.01 1.87 }
RESULT warm                   n=10000 workers=1  ready=3.194s start_returned=0.010s per_entity=0.319ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.35 2.03 1.88 }
RESULT warm                   n=10000 workers=1  ready=3.183s start_returned=0.010s per_entity=0.318ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.35 2.03 1.88 }
RESULT warm                   n=10000 workers=4  ready=1.045s start_returned=0.009s per_entity=0.104ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.40 2.06 1.89 }
RESULT warm                   n=10000 workers=4  ready=1.056s start_returned=0.013s per_entity=0.106ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.40 2.06 1.89 }
RESULT warm                   n=10000 workers=4  ready=1.050s start_returned=0.012s per_entity=0.105ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.69 2.14 1.92 }
RESULT warm                   n=10000 workers=16 ready=0.449s start_returned=0.010s per_entity=0.045ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.69 2.14 1.92 }
RESULT warm                   n=10000 workers=16 ready=0.439s start_returned=0.010s per_entity=0.044ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.69 2.14 1.92 }
RESULT warm                   n=10000 workers=16 ready=0.459s start_returned=0.012s per_entity=0.046ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.69 2.14 1.92 }
RESULT resent-while-down      n=10000 workers=1  ready=3.176s start_returned=0.011s per_entity=0.318ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.69 2.14 1.92 }
RESULT resent-while-down      n=10000 workers=1  ready=3.181s start_returned=0.011s per_entity=0.318ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.63 2.16 1.93 }
RESULT resent-while-down      n=10000 workers=1  ready=3.193s start_returned=0.011s per_entity=0.319ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.63 2.16 1.93 }
RESULT server-restarted       n=10000 workers=1  ready=3.266s start_returned=0.013s per_entity=0.327ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.66 2.19 1.94 }
RESULT server-restarted       n=10000 workers=1  ready=3.229s start_returned=0.015s per_entity=0.323ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 4.25 2.33 1.99 }
RESULT server-restarted       n=10000 workers=1  ready=3.245s start_returned=0.015s per_entity=0.325ms listings=0 row_writes=0 record_gets=10000 record_puts=0 index_messages=0 failed=0 load={ 3.99 2.31 1.98 }
ok  	github.com/c360studio/semengine/processor/graph-index	45.448s
```

```text
nats-server 2.15.4, nats.go 1.56.0, go1.27.5
seeded 40000 entities in 824ms
RESULT cold-build             n=40000 workers=16 ready=84.924s start_returned=0.016s per_entity=2.123ms listings=160000 row_writes=480000 record_gets=40000 record_puts=80000 index_messages=480000 failed=0 load={ 3.99 2.34 2.00 }
RESULT raw-keys-only-replay   n=40000 delivered=40000 took=0.053s
RESULT raw-keys-only-replay   n=40000 delivered=40000 took=0.061s
RESULT raw-keys-only-replay   n=40000 delivered=40000 took=0.044s
RESULT warm                   n=40000 workers=1  ready=13.428s start_returned=0.013s per_entity=0.336ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 8.22 4.09 2.70 }
RESULT warm                   n=40000 workers=1  ready=13.488s start_returned=0.009s per_entity=0.337ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 6.91 4.00 2.69 }
RESULT warm                   n=40000 workers=1  ready=13.048s start_returned=0.011s per_entity=0.326ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 6.72 4.05 2.72 }
RESULT warm                   n=40000 workers=4  ready=4.192s start_returned=0.010s per_entity=0.105ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 6.54 4.15 2.78 }
RESULT warm                   n=40000 workers=4  ready=4.240s start_returned=0.010s per_entity=0.106ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 6.57 4.19 2.80 }
RESULT warm                   n=40000 workers=4  ready=4.221s start_returned=0.010s per_entity=0.106ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 6.45 4.21 2.82 }
RESULT warm                   n=40000 workers=16 ready=1.787s start_returned=0.010s per_entity=0.045ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 6.45 4.21 2.82 }
RESULT warm                   n=40000 workers=16 ready=1.764s start_returned=0.010s per_entity=0.044ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 6.65 4.29 2.85 }
RESULT warm                   n=40000 workers=16 ready=1.782s start_returned=0.010s per_entity=0.045ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 6.65 4.29 2.85 }
RESULT resent-while-down      n=40000 workers=1  ready=12.986s start_returned=0.010s per_entity=0.325ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 7.08 4.41 2.91 }
RESULT resent-while-down      n=40000 workers=1  ready=13.436s start_returned=0.029s per_entity=0.336ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 6.45 4.37 2.91 }
RESULT resent-while-down      n=40000 workers=1  ready=13.100s start_returned=0.010s per_entity=0.328ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 6.55 4.51 2.98 }
RESULT server-restarted       n=40000 workers=1  ready=13.402s start_returned=0.014s per_entity=0.335ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 5.69 4.42 2.98 }
RESULT server-restarted       n=40000 workers=1  ready=13.575s start_returned=0.013s per_entity=0.339ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 5.17 4.36 2.98 }
RESULT server-restarted       n=40000 workers=1  ready=13.084s start_returned=0.015s per_entity=0.327ms listings=0 row_writes=0 record_gets=40000 record_puts=0 index_messages=0 failed=0 load={ 5.22 4.41 3.02 }
ok  	github.com/c360studio/semengine/processor/graph-index	227.817s
```

```text
nats-server 2.15.4, nats.go 1.56.0, go1.27.5
seeded 100000 entities in 2.079s
RESULT cold-build             n=100000 workers=16 ready=581.967s start_returned=0.015s per_entity=5.820ms listings=400000 row_writes=1200000 record_gets=100000 record_puts=200000 index_messages=1200000 failed=0 load={ 4.65 4.32 3.02 }
RESULT raw-keys-only-replay   n=100000 delivered=100000 took=0.139s
RESULT raw-keys-only-replay   n=100000 delivered=100000 took=0.117s
RESULT raw-keys-only-replay   n=100000 delivered=100000 took=0.135s
RESULT warm                   n=100000 workers=1  ready=33.139s start_returned=0.011s per_entity=0.331ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 11.76 10.40 7.12 }
RESULT warm                   n=100000 workers=1  ready=32.739s start_returned=0.010s per_entity=0.327ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 8.15 9.65 6.97 }
RESULT warm                   n=100000 workers=1  ready=32.566s start_returned=0.010s per_entity=0.326ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 6.11 8.97 6.83 }
RESULT warm                   n=100000 workers=4  ready=10.825s start_returned=0.010s per_entity=0.108ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 5.20 8.48 6.73 }
RESULT warm                   n=100000 workers=4  ready=10.771s start_returned=0.010s per_entity=0.108ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 5.80 8.50 6.75 }
RESULT warm                   n=100000 workers=4  ready=10.616s start_returned=0.010s per_entity=0.106ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 5.45 8.29 6.71 }
RESULT warm                   n=100000 workers=16 ready=4.489s start_returned=0.009s per_entity=0.045ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 5.55 8.22 6.70 }
RESULT warm                   n=100000 workers=16 ready=4.586s start_returned=0.010s per_entity=0.046ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 5.66 8.20 6.70 }
RESULT warm                   n=100000 workers=16 ready=4.595s start_returned=0.010s per_entity=0.046ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 5.66 8.20 6.70 }
RESULT resent-while-down      n=100000 workers=1  ready=33.034s start_returned=0.010s per_entity=0.330ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 6.10 8.21 6.72 }
RESULT resent-while-down      n=100000 workers=1  ready=31.721s start_returned=0.009s per_entity=0.317ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 5.58 7.84 6.65 }
RESULT resent-while-down      n=100000 workers=1  ready=32.915s start_returned=0.010s per_entity=0.329ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 5.67 7.56 6.59 }
RESULT server-restarted       n=100000 workers=1  ready=32.692s start_returned=0.013s per_entity=0.327ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 4.83 7.17 6.48 }
RESULT server-restarted       n=100000 workers=1  ready=32.699s start_returned=0.014s per_entity=0.327ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 4.54 6.85 6.39 }
RESULT server-restarted       n=100000 workers=1  ready=31.613s start_returned=0.014s per_entity=0.316ms listings=0 row_writes=0 record_gets=100000 record_puts=0 index_messages=0 failed=0 load={ 4.50 6.58 6.31 }
ok  	github.com/c360studio/semengine/processor/graph-index	932.536s
```
