# Design: limit-gateway-answer-size

Issue #1186. Base `bf603ced`; every `file:line` is in `gateway/graph-gateway` at that commit unless it says otherwise.

## Context

- **Where the answer grows.** `complete` (`execute.go:204`) walks the reply and builds a tree of maps and lists, one
  entry for each selected name. It holds no count and takes no context.
- **Where it is encoded.** `writeResponse` (`component.go:235`) sends the status, then encodes the whole tree. An
  answer is therefore in memory twice, and by then its status can no longer change.
- **What `collect` already does.** It reads a fragment once in one selection (`execute.go:155`), so one level cannot
  multiply. Nested levels still can: aliases of `entity`, times aliases of `triples`, times aliases of `subject`.
- **What bounds a query.** 250 tokens (`execute.go:27`) and a 1 MiB body (`config.go`, `max_request_bytes`). An alias
  of any length is one token.
- **What bounds a reply.** The NATS server's `max_payload`, 1 MiB by default. `pathSearch` also allows at most 500
  entities and depth 10 (`graph/query_path_types.go`).
- **Errors of a refused query.** `prepare` (`execute.go:100`) gets the complete list from
  `validator.ValidateWithRules`. The library offers no limit on it. Its rules are plain functions that report each
  error through a callback, and a caller can pass its own set of rules (gqlparser v2.5.67, `validator/validator.go`).
- **A refusal after the graph has answered** exists: `classify` (`component.go:208`) turns an argument error into HTTP
  400 and the handler drops `data`.
- **Consumers and sizes:** `notes/measurements.md`.

Open pull request #1190 (nats-server) shares only `docs/admission-ledger.yaml`, in other rows. No order is needed.

## Goals / Non-Goals

Goals: the memory one answer takes grows with the limit, not with the query or the reply; every answer that fits is
unchanged except for the order of its fields; a deployment can set the limit. Non-goals: a limit on requests at once;
a limit on the size of a reply, which NATS has; the time a query takes. The slowest query found that writes almost
nothing takes 0.2 s (`notes/measurements.md`).

## Decisions

### D1. The limit counts the bytes of the HTTP body

- **Recommended: every byte sent**, `data`, `errors`, `extensions`, names and punctuation. A body of exactly the limit
  is served. The error that reports the limit is not counted, so a very small limit still gets a clear answer.
- Count the fields. Cheap, but a long alias passes it: 100 MB from 5,120 fields. The owner excluded this.
- Count only the values. The same hole.

### D2. The answer is written as JSON while the reply is read

- **Recommended: write the encoded bytes directly, and stop before a write that passes the limit.** The size is the
  length of what was written, so no second calculation has to agree with the encoder. Memory follows the limit.
  Replaces the tree and the later encoding. A reply that does not fit the schema still nulls its whole root field:
  what was written for that field is dropped. Cost: fields come in the order of the query, as the GraphQL
  specification recommends, where today they are sorted. Clients read JSON by name; semsource's smoke script, which
  compares text, accepts both orders.
- Keep the tree and count while building it. A smaller change, and names stay sorted. But the count has to repeat the
  encoder's rules for every value, the answer is still in memory twice, and a short entry takes far more room in the
  tree than in the answer: about 7 times the limit in the first case below.
- Limit only the encoder's output. It stops too late: the tree is already built.

In a prototype, at 16 MiB, the 28 MB answer took 55 MB of memory from the system, against 287 MB today and 115 MB for
the counted tree before its encoding. The 100 MB answer took 63 MB, against 424 MB today.

### D3. Over the limit is HTTP 400 with no `data`

- **Recommended: 400**, one `errors` entry naming `max_response_bytes` and its value. The client can fix it by asking
  for less, as with the token limit. It is not counted as an error in the component's health.
- 200 with the field null. A client that does not read `errors` would take it for an entity that does not exist.
- HTTP 413. It says the request is too large, which the gateway already uses for the body.

The same query can be answered for a small entity and refused for a large one. The message says that the answer, not the
query, was too large.

### D4. The key is `max_response_bytes`, and `0` means the default

- **Recommended:** the name, the type and the rules of `max_request_bytes`. The limit can be changed but not switched
  off.
- `0` means no limit. It would give the same number two meanings in one configuration.
- A constant, as for the token limit. The owner asked for a value a deployment can configure.

### D5. A list of errors over the limit is replaced by one error

- **Recommended: count each error as the library reports it.** Past the limit, no further text is built, and the
  answer is one error naming the key. Memory from the system fell from 180 MB to 35 MB for the 32 MB list.
- List at most a fixed number of errors. A long name still makes each one large, and shorter lists change for
  everyone.
- Limit the length of a name. A new refusal the owner did not decide on, and it does not bound the total.

Every other error (a failed reply, a wrong `operationName`) is one error whose text comes from the request or the
reply. It is held in memory once and then counted as D1 says.

## How it is proved

| Behaviour | Test |
| --- | --- |
| the same query at a limit of exactly its body is 200, and at one byte less is 400 with the key named and no `data` | through the mounted route, for all four root fields |
| a long alias repeated for each triple, and nested aliases, are refused at the default limit | through the route |
| the work stops: memory allocated for a refused answer stays near the limit when the reply grows tenfold | allocation measured around `execute`, with a wide margin |
| a list of errors over the limit is one error naming the key; one under it is unchanged | through the route |
| every answer under the limit holds the same names and values as before | the generated check of `projection_prop_test.go` |
| a reply that does not fit nulls its field, leaves `__typename`, and is valid JSON when the misfit comes late | through the route |
| omitted and `0` give 16777216; negative, fractional and text values are refused | the configuration tests |

## Risks / Trade-offs

- A client that depends on sorted names breaks. None was found; JSON does not promise an order.
- Requests at once still add up: 100 of them can hold 100 answers.
- One value is encoded before it is counted, so memory can pass the limit by one value, at most one reply.

## Migration Plan

A client that is refused selects fewer fields, asks for a smaller page, or the deployment raises the key. **If you do
nothing:** queries that ask for each field once are answered as before while `max_payload` stays under about 16 MiB.
A deployment that raises `max_payload` further raises this key with it. Nothing is stored, so going back is safe.

## Open Questions

None. D1 to D5 each name a recommended option.
