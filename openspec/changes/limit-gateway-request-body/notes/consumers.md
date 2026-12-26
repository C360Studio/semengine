# Who sends requests to graph-gateway

Read on 2026-12-26 through GitHub code search and the contents API, at the head of each default branch. Search covers
what GitHub has indexed; deployed copies were not read.

| Repository | Commit | Client read | What it sends |
| --- | --- | --- | --- |
| semsource | `a6a68bbb` | `scripts/core-profile-smoke.sh` | one short fixed query |
| semconnect | `d0d06e00` | `ui/src/lib/services/graphGateway.ts` | fixed queries; a prefix or a search text |
| semteams | `6d329c7f` | `ui/src/lib/services/graphApi.ts` | fixed queries; IDs, numbers, a `predicates` list |
| semmachina | `4812ac1d` | `cmd/bellweather-surface-stack/graphql.go`, `web/src/lib/server/world-projection.ts` | fixed queries; IDs, numbers, a cursor |
| bbops | `c24bc2e3` | `internal/copmcp/graphql.go`, `ui/src/lib/graphql.ts` | fixed queries; IDs, numbers, a cursor, a `predicates` list |
| semboids | `b152b66d` | no match for `graph-gateway` or `graphql` | nothing |

The one variable with no fixed size is `predicates`, a list of predicate names. At 50 bytes a name, 1 MiB holds about
20,000 of them.
