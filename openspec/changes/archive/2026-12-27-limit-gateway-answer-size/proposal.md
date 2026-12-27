# Proposal: limit-gateway-answer-size

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:aabfed1731e0

Track: `design`: it adds two Requirements to `graph-gateway` and changes five. Closes #1186. Milestone
`v0.1.0-alpha.24`. No gate file changes. **Breaking.**

## Why

A small query can make graph-gateway use up its memory. GraphQL lets a query ask for one field many times under other
names (aliases), and nested aliases multiply. On an entity with 1,000 triples (its facts), a 702-byte query gets a 28 MB
answer. A 21 KB query with one very long alias gets 100 MB from an entity with 20 triples. The gateway builds the whole
answer in memory first, and the query timeout does not end that work.

The owner decided on #1186 on 2026-12-27: limit the size of one answer, 16 MiB by default, and refuse a query whose
answer would be larger.

## What changes

- A new key of graph-gateway, `max_response_bytes`, is the largest answer in bytes, counted as the HTTP body is sent.
  The default is 16777216 (16 MiB). `0` means the default. A negative value is refused when the component is created.
- A query whose answer would be larger gets HTTP 400 with one `errors` entry that names the key and the limit, and no
  `data`. The gateway stops when it reaches the limit. This holds too when the answer reports a failure, such as a
  timeout. A request refused before its query is read, such as one with a body that is too large, is answered as today.
- The list of errors for a refused query counts too. Above the limit, one error says so instead.
- Fields in an answer come in the order the query asks for them. Today they are sorted by name.

## Is 16 MiB enough?

The largest answer measured for the client selections we checked was 3.8 MB (`notes/measurements.md`). A single long
alias can exceed 16 MiB when repeated across list items, even at the default NATS payload limit.

## Who breaks

A client whose query gets an answer above 16 MiB gets HTTP 400 where it was answered before. Ask for fewer fields or a
smaller page, or raise `max_response_bytes`. No existing configuration is refused, and nothing fails at boot.

None is known. The clients in semsource, semconnect, semteams, semmachina and bbops never ask for a field twice. A
deployment that raises the NATS server's `max_payload` may need to raise this key too.

## Not included

- A limit on how many requests run at once. The limit here is for each request.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **What is counted (D1):** the whole answer as it is sent, names and punctuation included, not the number of fields.
- **How the work stops (D2):** the answer is written as text while it is read, and writing stops at the limit. Fields
  then come in the order of the query instead of sorted by name.
- **What the client sees (D3):** the request is refused as a bad request, with no data. When the graph also failed, the
  client sees the size refusal, and the component's health still counts the failure.
- **Configuration (D4):** a deployment can raise or lower the limit but cannot switch it off.
- **Lists of errors (D5):** a list that is too long is replaced by one error, so the client does not see the others.

## Impact

Code: `execute.go`, `component.go` and `config.go` in `gateway/graph-gateway`, and tests. Docs: its `README.md`,
`MIGRATION.md`, `doc.go`, and its rows in `docs/repository-map.md` and `docs/admission-ledger.yaml`.
