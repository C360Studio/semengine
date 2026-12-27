# graph-gateway

A read-only GraphQL endpoint over the graph, for web front ends and other HTTP callers.

## Overview

`graph-gateway` answers `POST /<instance>/graphql` on the service manager's HTTP server: a component named
`graph-gateway` answers at `/graph-gateway/graphql`. It answers four read operations by asking graph-query, which asks
graph-ingest and graph-index. It writes nothing, holds no NATS state and runs no goroutine of its own: each request
makes its one NATS request on the HTTP handler's goroutine.

Its schema, `schema.graphql` in this package, is the contract. A request is parsed and validated against it before
anything is asked of the graph, and the answer holds exactly the fields the request selected, under their aliases and
through fragments. Nothing is chosen by searching the query text, so a word such as `pathsearch` inside an argument
routes nowhere.

`MIGRATION.md` lists what a consumer of the SemStreams gateway changes at its cutover.

## Operations

| Root field | Arguments | Answer | Asks |
| --- | --- | --- | --- |
| `entity` | `id: String!` | `{ entity { id triples } kvRevision }` | `graph.query.entity` |
| `entitiesByPrefix` | `prefix: String!`, `limit: Int`, `cursor: String` | `{ entities { id triples } total next_cursor }` | `graph.query.prefix` |
| `entitiesByPredicate` | `predicate: String!`, `value: String`, `limit: Int` | `{ entities }`, a list of entity IDs | `graph.query.predicate` |
| `pathSearch` | `startEntity: String!`, `direction: String!`, `maxDepth: Int!`, `maxNodes: Int`, `predicates: [String]` | `{ entities { id depth } paths { from predicate to } truncated }` | `graph.query.pathSearch` |

A triple is `{ subject predicate object source timestamp confidence }`; `object` is any JSON value and `timestamp` is
RFC 3339. `kvRevision` is the entity's `ENTITY_STATES` revision, a JSON number. Each subject is read from
`graph.QueryVerbs()` when the component is created, and none is spelled in this package.

- **`entity`** decodes the stored value with `graph.UnmarshalEntityState` and refuses a reply with no entity or a
  revision of 0, the checks `graph.NewExactEntityReader` makes (ADR-091, section 4).
- **`entitiesByPrefix`** checks the page with `graph.ValidateDecodedEntityStates`. An empty `prefix` matches every
  entity. Send `next_cursor` back as `cursor` for the next page; graph-ingest caps `limit` at
  `graph.MaxPrefixQueryLimit`.
- **`entitiesByPredicate`** lists the entities holding `predicate`, only those whose value is `value` when it is given.
  A match on nothing answers `[]`.
- **`pathSearch`** walks from `startEntity`. `direction` is `outgoing`, `incoming` or `both`, in any letter case.
  `maxDepth` is 1 to 10. `maxNodes`, the start included, is at most 500; left out, null or 0 means 100. A value outside
  a limit (for `maxNodes`, a negative value or one over 500) is refused, never clamped. `predicates` keeps only edges
  holding one of them; a null item in it is refused with HTTP
  400. `entities[0]` is the start at depth 0. `paths[k]` is the run of edges from the start to `entities[k]`, so
       `paths[0]` is `[]`, and each step names the edge as the graph holds it (`from` holds `predicate` pointing at
       `to`), whichever way the walk crossed it. `truncated` is true exactly when the walk found an entity it had no
       room for. For an entity's triples, ask `entity` or `entitiesByPrefix`.

One request names one root field, besides `__typename`. Ask several in several requests. There is no mutation, no
subscription and no introspection: `__schema` and `__type` are refused, and `__typename` answers from the schema.

A request body is `{"query": "...", "variables": {...}, "operationName": "..."}`, at most
`max_request_bytes` long. `variables` and `operationName` are optional, and `operationName` is required when the
document holds more than one operation. In the example, `$HOST` is the address and port of the service
manager's HTTP server.

Send every `String` argument as a JSON string, a number included: `"value": "85"` finds a stored 85, and `"value": 85`
is refused. `null` for an optional argument means that it is not given. A number is not refused when `@skip` or
`@include` leaves out the only field that uses it: that field is not asked of the graph.

A query holds at most 250 tokens: each name, number, string, punctuation mark and comment is one, and commas are none.
The limit is fixed. A longer query is refused before it is checked against the schema. `variables` do not count, so pass
values there.

An answer is at most `max_response_bytes` long, 16 MiB unless you set it, counted as the bytes of the HTTP body. A query
whose answer would be larger is refused with HTTP 400, and the gateway stops building the answer at the limit. The size
depends on the names in the query too: an alias is repeated in every item of a list, however long it is. Ask for fewer
fields, shorter aliases or a smaller page, or raise the key. The lists that the graph sends are limited by the NATS
server's `max_payload`, so a deployment that raises that may need to raise this key.

Fields in an answer come in the order in which the query asks for them.

```bash
curl -s "http://$HOST/graph-gateway/graphql" -H 'Content-Type: application/json' \
  -d '{"query":"query($id: String!) { entity(id: $id) { kvRevision entity { id } } }","variables":{"id":"c360.demo.fleet.ops.drone.001"}}'
```

## Answers and errors

| Case | HTTP | Body |
| --- | --- | --- |
| A method other than POST | 405, `Allow: POST` | `errors` |
| A body larger than `max_request_bytes`, whatever it holds | 413 | `errors` naming the key and the limit, no `data` |
| A query of more than 250 tokens | 400 | `errors` naming the limit, no `data` |
| A query whose answer, or whose list of errors, would be larger than `max_response_bytes` | 400 | one error naming the key and the limit, no `data` and no `extensions` |
| A body that is not one JSON object; a query that does not parse or does not validate; a mutation or subscription; two root fields; `__schema` or `__type`; a value of the wrong type for a field the query includes; a null `predicates` item | 400 | `errors` naming the field, argument or variable, no `data` |
| A refusal from the verb behind the field, such as an entity that does not exist | 200 | `data.<field>` null; `errors[0].extensions` holds `class` and `code` |
| A failure the verb behind the field sent with no class or code | 200 | `data.<field>` null; `errors[0].extensions` holds `class` `fatal` and no `code`; the error says the request to the subject failed and leaves out the responder's text, which the gateway logs |
| A refusal the verb behind the field sent with code `internal`, its own failure | 200 | `data.<field>` null; `errors[0].extensions` keeps its `class` and `code`; the error says the request to the subject failed and leaves out the responder's text, which the gateway logs |
| No responder, or a lost connection | 500 | `data.<field>` null; the error names the subject, such as `graph.query.entity` |
| No answer within `query_timeout_ms` | 504 | `data.<field>` null; the error says `request timeout` |
| A reply that does not fit the schema or fails the checks above | 200 | `data.<field>` null; the error names the path |
| Before `Start`, and from the moment `Stop` begins | 503 | plain text `graph-gateway is stopping` |

Every root field is nullable, so a refused field answers null and the rest of `data`, such as `__typename`, stands. No
partial value of a field is returned: a reply that does not fit anywhere inside it nulls the whole field.

The size refusal takes the place of every other answer to a query, a 500 or 504 included, so with a very small limit a
timeout can answer 400. The 503, 405 and 413 answers, and the 400 for a body that is not one JSON object, are given at
any limit. When the limit is reached before a value that does not fit the schema, the answer is the size refusal.

When the reply behind an answered root field carries `damaged_entities` above 0 (the graph left that many damaged
entities, stored values it refuses to read, out of the answer), the answer carries a top-level
`"extensions": {"damagedEntities": n}`. `data` still holds exactly the selected fields, and the answer about every
other entity stands; a row a damaged entity would have given may be missing. `entitiesByPredicate` and `pathSearch`
can carry it; `entity` and `entitiesByPrefix` read graph-ingest's bare replies, which carry none. A field answered null
carries none. The graph's indexes set the count, so the key appears while a stored value is damaged and disappears
once a valid value is written or the key is deleted.

## Configuration

An empty configuration is enough. This is the same configuration written out:

```json
{
  "type": "gateway",
  "name": "graph-gateway",
  "enabled": true,
  "config": {
    "ports": {
      "outputs": [
        {
          "name": "graph_queries",
          "required": true,
          "config": {
            "kind": "nats-request",
            "subject": "graph.query.*",
            "interface": {"type": "graph.query", "version": "v1"}
          }
        }
      ]
    },
    "query_timeout_ms": 60000,
    "max_request_bytes": 1048576,
    "max_response_bytes": 16777216
  }
}
```

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `ports` | object | the port above | A `ports` block that is present is used as written; one that is absent takes the default |
| `query_timeout_ms` | int | 60000 | How long one request waits for graph-query's reply, in milliseconds; past it the answer is HTTP 504. `0` means the default. Negative is refused, and so is anything above 9223372036854, which does not fit a Go duration. |
| `max_request_bytes` | int | 1048576 | The largest request body, in bytes (1 MiB by default); a larger one is answered HTTP 413. `0` means the default, so the limit can be raised but not switched off. Negative is refused. |
| `max_response_bytes` | int | 16777216 | The largest answer to a query, in bytes (16 MiB by default); a query whose answer would be larger is answered HTTP 400. `0` means the default, so the limit can be changed but not switched off. Negative is refused. |

The configuration is decoded strictly: a key not listed here is refused when the component is created, naming it.
The route is always `<prefix>/graphql`, and the HTTP server, its address and any middleware are the service manager's.

## Ports

| Direction | Name | Kind | Subject |
| --- | --- | --- | --- |
| output | `graph_queries` | nats-request | `graph.query.*` |

The one output is required and has to be this port: a different name, subject, kind or interface, a `timeout` other
than `1s` (the value it takes when none is written), `retries`, a second output, or any input is refused. Its
`description` and `external` are yours to set.

## Health

`Health` is running or stopped, from `component.Lifecycle`; the gateway keeps no state that could leave it degraded.
`DataFlow` counts each POST as one input, with the body length the client declared (0 when it declared none).
`ErrorCount` counts each 500 and 504: a request that got no answer from graph-query, so an outage behind it shows here.
A refusal the verb sent is an answer and is not counted, and neither is a request refused with 400 or 413. One case is
different: a 500 or 504 that is too large and becomes a 400 is still counted. The gateway registers no metrics of its
own.

## Starting and stopping

`Start` needs a NATS client and acquires nothing else. Until it returns, and from the moment `Stop` begins, every
request answers 503. `Stop` refuses new requests, then returns once every admitted request has answered; if its
context ends first, it returns that error and a later `Stop` waits again.

## Dependencies

- Registered by a composition root through `Register` (type `gateway`); importing the package registers nothing.
- graph-query must run in the same composition, with graph-ingest and graph-index behind it.
- `github.com/vektah/gqlparser/v2` parses and validates requests.
