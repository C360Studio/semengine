# Proposal: fix-887-strict-query-requests

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:f502709c90a2

Track: `design` (adds requirements; changes `graph-transport-boundary` and `graph-query`). Closes #887. Milestone
`v0.1.0-alpha.18`.

## Why

graph-index and graph-ingest ignore a key their query requests do not define. A caller that writes `min_revison` for
`min_revision` gets an answer that silently skips the check it asked for. Every other index responder already refuses
the same mistake with `invalid_request`.

What callers send had not been measured. It has been now (design, "What callers send"): no consumer sends a key that
would be refused. One sender inside this repository does: graph-query's `relationships` passes its caller's bytes to
graph-index, `direction` included, so changing only the decoder would refuse every `relationships` request.

## What changes

- graph-index's eight verbs and graph-ingest's five decode with `graph.DecodeQueryRequest`, the strict decoder the
  other responders use.
- graph-query's `relationships` decodes its own request strictly and sends graph-index only the keys its verb defines.
- graph-ingest keeps accepting, and ignoring, `min_revision` on the four verbs graph-query forwards to it, as the
  `graph-query` spec already promises.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A query to the graph index or to the entity store that holds a key its verb does not know is refused as a bad
  request naming the key, where today it is answered with the key ignored. No consumer we may read sends such a key
  today; a caller we cannot see that does gets an error to fix (D1).
- A request for an entity's links that holds an unknown key is refused by the query component itself, before the index
  is asked. Today the key is passed on and ignored (D2).
- A caller that names a minimum revision when it reads entities directly is still answered, and the revision is still
  ignored, because such a read is always current. The alternative, refusing it, would break a written promise (D3).
- The index's list-all-predicates query, which already refuses unknown keys, also refuses anything after the request,
  as every other query does. A request with no body still lists everything (D4).

## Impact

`processor/graph-index/query.go`, `processor/graph-ingest/{query,applied_sequence}.go`,
`processor/graph-query/query.go`; those packages' READMEs, graph-query's `MIGRATION.md`, the query-pattern skill, the
admission ledger. No exported symbol, subject, reply shape, stored format or `go.mod` change. No gate file.

Not in scope: graph-query's `entityByAlias`, which already passes its bytes on and so gains the refusal from
graph-index; moving graph-ingest's other refusals onto the shared helpers (#888).
