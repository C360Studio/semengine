# Measurements

At `main` `bf603ced`, gqlparser v2.5.67, on an Apple silicon laptop. The probe is a test compiled into the package with
`-overlay`, not committed; its source is in a comment on #1195. It calls `execute` with a resolver that returns a fixed
reply. Each case ran once, in its own process.

## The largest answers real clients ask for

The clients are those listed for #1185, read through GitHub at the head of each default branch on 2026-12-27.

| Repository | Commit | Client read | Largest thing it asks for |
| --- | --- | --- | --- |
| semsource | `dac1f739` | `scripts/core-profile-smoke.sh` | a page of a small test project; a `pathSearch` |
| semconnect | `d0d06e00` | `ui/src/lib/services/graphGateway.ts` | a page of 80 entities |
| semteams | `6d329c7f` | `ui/src/lib/services/graphApi.ts` | a page of 50 by default; `pathSearch` of 100 entities, depth 3 by default |
| semmachina | `4812ac1d` | `cmd/bellweather-surface-stack/graphql.go`, `web/src/lib/server/world-projection.ts` | a page of 999 IDs; `pathSearch` of 500 entities, depth 1 |
| bbops | `cb705d10` | `internal/copmcp/graphql.go`, `ui/src/lib/graphql.ts`, `ui/src/lib/components/SkgPane.svelte` | pages with all six fields of a triple; `pathSearch` of 100 entities, depth 5 |

None asks for one field under several aliases. semboids has no client. bbops's Go client refuses an answer above 4
MiB, and semmachina's web client one above 1 MiB, so neither can use a larger one.

The largest answer measured for the client selections we checked was 3.8 MB. It is a measurement, not a guarantee. A
single long alias can exceed 16 MiB when it is repeated across list items, even at the default NATS payload limit:
20,000 characters on 1,000 triples are 20 MB of names alone (calculated).

No live deployment was measured. The replies are made up instead, close to the most that fits the default NATS
`max_payload` of 1 MiB, or for `pathSearch` its largest numbers of entities and steps, with IDs of 256 bytes and
predicates of 194 bytes, the longest allowed. The selections are the clients', with no aliases.

| Query | Reply | Answer |
| --- | --- | --- |
| `entity`, all fields, 7,940 small triples | 1,048,231 bytes | 1,048,158 |
| `entity`, all fields, 3,166 triples with 200-byte values | 1,048,097 | 1,048,024 |
| `entitiesByPrefix`, all fields, 1,000 entities | 966,027 | 874,076 |
| `pathSearch`, 500 entities, depth 1 (semmachina) | 521,280 | 508,825 |
| `pathSearch`, 100 entities, depth 3 (semteams) | 103,680 | 245,720 |
| `pathSearch`, 100 entities, depth 5 (bbops) | 103,680 | 387,251 |
| `pathSearch`, 500 entities, depth 10, the most the verb allows | 521,770 | **3,803,801** |

`entitiesByPredicate` was not run: its answer is the list of IDs in its reply, so it is no larger than the reply.

`pathSearch` answers more than its reply because each path repeats the steps before it. The shape run has the longest
paths: a chain to depth 10, and every other entity at depth 10. Its limits do not depend on `max_payload`. For these
selections the other three follow `max_payload`, so a server that allows larger replies gives larger answers. A code
search found no setting of `max_payload` in the configuration of these clients. semsource once measured with 32 MiB
(`docs/testing/tier-baselines.md`), for a component that does not use this gateway.

## Queries that ask for too much, at a limit of 16 MiB

"Written" is a prototype of D2. "Counted" builds today's tree and counts, and does not include encoding it. Memory is
what the process took from the system during the call.

| Query | Today | Written | Counted |
| --- | --- | --- | --- |
| 11 x 10 x 27 aliases, 1,000 triples | 28.8 MB, 0.84 s, 287 MB of memory | stops, 0.22 s, 55 MB | stops, 0.28 s, 115 MB |
| 16 x 16 x 1, an alias of 20,000 characters, 20 triples | 102 MB, 0.09 s, 424 MB | stops, 0.01 s, 63 MB | stops, under 1 ms, under 1 MB |
| 11 x 10 x 27, 20 triples, `subject` 256 bytes | 15.7 MB, 0.03 s, 63 MB | the same answer, 0.02 s, 44 MB | the same answer, 0.02 s, not measured |
| 11 x 10 x 27, 12,000 triples | not run | stops, 0.09 s, 83 MB | stops, 0.10 s, 43 MB |
| 4 x 4 aliases, 19 fields left out by `@skip`, 7,940 triples | 0.4 MB, 0.25 s, 15 MB | the same answer, 0.21 s, 3 MB | the same answer, 0.24 s, 15 MB |

The last row is work that writes almost nothing, so the limit does not stop it. It is bounded by the reply.

The written answer takes more memory than 16 MiB because its buffer is copied as it grows.

## A list of errors

31 operations over one fragment of 112 unknown fields with names of 9,000 characters, a 1 MB query.

| | Errors listed | Size | Time | Memory |
| --- | --- | --- | --- | --- |
| Today | 3,645 | 32.6 MB | 2.4 s | 180 MB |
| Errors counted as they are reported, 16 MiB | 1,887, then none | 16.8 MB | 2.3 s | 35 MB |

The second row counts the length of each message, not the encoded list, so it shows the memory saved and not the exact
boundary.

The time is the library's: it compares each unknown name with the names of the schema.

## On the change itself

The same queries on the finished change, at 16 MiB, each in its own process, once. "Today" is the column above.

| Query | Today | The change |
| --- | --- | --- |
| 11 x 10 x 27 aliases, 1,000 triples | 28.8 MB, 0.84 s, 287 MB of memory | stops, 0.38 s, 48 MB |
| 16 x 16 x 1, an alias of 20,000 characters, 20 triples | 102 MB, 0.09 s, 424 MB | stops, 0.01 s, 52 MB |
| 11 x 10 x 27, 20 triples, `subject` 256 bytes | 15.7 MB, 0.03 s, 63 MB | the same size, 0.03 s, 40 MB |
| 11 x 10 x 27, 12,000 triples | not run | stops, 0.14 s, 75 MB |
| 4 x 4 aliases, 19 fields left out by `@skip`, 7,940 triples | 0.4 MB, 0.25 s, 15 MB | the same size, 0.30 s, no growth |
| the list of errors | 32.6 MB, 2.4 s, 180 MB | one error, 2.7 s, 32 MB |
