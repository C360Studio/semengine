# Design: limit-gateway-answer-size

Issue #1186. Base `bf603ced`; every `file:line` is in `gateway/graph-gateway` at that commit unless it says otherwise.

## Context

- **Where the answer grows.** `complete` (`execute.go:204`) builds a tree of maps and lists from the reply. It holds no
  count. `writeResponse` (`component.go:235`) sends the status, then encodes the tree, so the answer is in memory twice.
- **What multiplies.** `collect` (`execute.go:155`) reads a fragment once in one selection. Nested levels still
  multiply: aliases of `entity`, times aliases of `triples`, times aliases of `subject`.
- **What is bounded.** A query: 250 tokens (`execute.go:27`), an alias of any length being one, and a 1 MiB body. A
  reply: NATS `max_payload`, 1 MiB by default. `pathSearch`: 500 entities, depth 10 (`graph/query_path_types.go`).
- **One root field.** `prepare` (`execute.go:100`) refuses a second one, so an answer holds one resolved field and any
  aliases of `__typename`. For a query that fails validation it gets the whole list of errors from the library, which
  has no limit but lets the caller pass its own rules (gqlparser v2.5.67, `validator/validator.go`).
- **What `classify` changes** (`component.go:208`), after `execute` returns: an argument error becomes 400 and the
  handler drops `data`; no reply becomes 504 or 500 and counts in the component's health; class and code are added.
- **Consumers and sizes:** `notes/measurements.md`. Open pull request #1190 shares only other rows of the ledger.

## Goals / Non-Goals

Goals: memory for an answer grows with the limit, not with the query or the reply; an answer that fits is unchanged but
for the order of its fields and the exception in D2; a deployment can set the limit. Non-goals: a limit on requests at
once; the time a query takes.

## Decisions

"The size refusal" is HTTP 400 with one `errors` entry naming `max_response_bytes` and its value, and nothing else.

### D1. The limit counts the bytes of the body that would be sent

- **Recommended: every byte of the final body,** names, punctuation, `errors`, `extensions` and the last newline.
  Exactly the limit is served. Errors are counted as `classify` leaves them. When `data` is dropped, only the rest is
  counted. The size refusal is not counted, so a very small limit still gets a clear answer.
- Count fields, or values. Cheap, but a long alias passes: 100 MB from 5,120 fields. The owner excluded this.

### D2. The answer is written as JSON while the reply is read

- **Recommended: write the encoded bytes, and stop before a write that passes the limit.** The size is the length
  written, so nothing has to agree with the encoder. Cost: fields come in the order of the query, as the GraphQL
  specification recommends; today they are sorted. No client found depends on that.
- Keep the tree and count while building it. Smaller, and names stay sorted, but it repeats the encoder's rules and
  takes far more room: 115 MB before encoding, against 55 MB written and 287 MB today, for the 28 MB answer.

The order of the steps decides which answer is counted:

1. **The root field is resolved before anything is written.** An argument refusal is then known before a long alias of
   `__typename` can reach the limit, and its error is counted alone.
2. **The selection is written in the order of the query, and what comes first wins.** A write that would pass the limit
   ends the answer with the size refusal. A value that does not fit the schema, found first, drops the bytes of its root
   field and leaves `null` and an error, as today. A value is checked before it is counted.
3. **`errors` and `extensions` are counted last,** with what was kept of `data`.

**The exception:** an answer that reaches the limit before a value that does not fit is refused, though it would have
been small with the field nulled. Reading on to find that value is the work the limit has to stop.

### D3. Over the limit is the size refusal, whatever the status would have been

- **Recommended: 400 for every answer to a request whose body was read as one JSON object.** The client asks for less.
  The message says that the answer was too large, not the query.
- 200 with the field null: a client that does not read `errors` takes it for a missing entity. 413: means the body.
- Keep 504 or 500 and drop only `data`: needs a second rule for an error that is itself too long.

| Answer | Within the limit | Over the limit |
| --- | --- | --- |
| 503, 405, 413, and 400 for a body that cannot be read or is not one JSON object | as today | as today: not covered |
| 400 for a refused query (one error or a list) or argument | as today | size refusal |
| 200, also with a refusal by the graph or a reply that does not fit | as today | size refusal |
| 504 for a timeout, 500 for no reply | as today, health counts one error | size refusal, health still counts one error |

The first row is one error, whose text can only come from the request, which has its own limits. In the last row the
client does not see the failure, but the health count does. Such an answer holds only names from the query, once or
twice, so it stays far below the default limit unless `max_request_bytes` is raised far above its own.

### D4. The key is `max_response_bytes`, and `0` means the default

- **Recommended:** the type and rules of `max_request_bytes`. The limit can be changed but not switched off.
- `0` means no limit: one number would have two meanings in one configuration.

### D5. A list of errors over the limit becomes the size refusal

- **Recommended: count each error as it is reported, encoded,** with its locations, escaped characters and the envelope.
  Past the limit no more text is built. The prototype counted only message lengths: it shows the memory saved (180 MB to
  35 MB for the 32 MB list), not the exact boundary, which has its own test.
- List a fixed number of errors, or limit the length of a name: neither bounds the total alone, and both change more.

Every other error path was read for a list that can grow: the parser and the token limit, `operationName`, a mutation,
introspection, a second root field, a variable, an argument, a refusal by the graph, a reply that is refused or does not
fit. Each gives one error, held once and counted as D1 says.

## How it is proved

All through the mounted route, except memory, which is measured around `execute` with a wide margin.

| Behaviour | Proof |
| --- | --- |
| exact boundary | all four root fields, one with a damaged count: 200 at exactly the body's size, the size refusal one byte below |
| argument refusal after a long alias of `__typename` | the limit between the two sizes: 400 naming the argument; below the error alone: the size refusal |
| the last item does not fit the schema | one reply, two limits: above what comes before it, 200 with the field null, `__typename` kept and valid JSON; below, the size refusal |
| a limit of 1 | 405, 413 and 400 for a bad body as today; timeout, no responder and a refusal by the graph: the size refusal, and health counts one error for the first two only |
| a timeout within the limit | 504, by the test that exists |
| list of errors | two errors with locations, quotes and `<`: unchanged at exactly the size, the size refusal one byte below |
| the work stops | memory stays near the limit when the reply grows tenfold, for long and nested aliases, and for the 32 MB list of errors |
| unchanged answers | the generated check of `projection_prop_test.go` |
| configuration | omitted and `0` give 16777216; negative, fractional and text values are refused |

## Risks / Trade-offs

Requests at once still add up. One value is encoded before it is counted, so memory can pass the limit by one value.

## Migration Plan

A refused client asks for fewer fields, shorter aliases or a smaller page, or the deployment raises the key. **If you do
nothing:** the largest answer measured for the client selections we checked was 3.8 MB. A single long alias can exceed
16 MiB when repeated across list items, even at the default NATS payload limit. A deployment that raises `max_payload`
may need to raise this key too. Nothing is stored, so going back is safe.

## Open Questions

None. D1 to D5 each name a recommended option.
