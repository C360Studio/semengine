# Measurements

At `main` `924bb859`, gqlparser v2.5.64, on an Apple silicon laptop that was also running other work. The probe is a test
compiled into the package with `-overlay`, not committed. "Check" is `validator.ValidateWithRules` with the default rules
alone; parsing took under 1 ms every time.

## The check, with the library's comparison

The slow shape is `N` operations, each `{...F}`, over
`fragment F on Query {entity(id: "x") {...{...{ kvRevision kvRevision ... }}}}`. Four tokens add an operation, three an
inline fragment, one a field. The time grows with operations x inline fragments x fields squared.

| Query | Tokens | Check |
| --- | --- | --- |
| one selection of 1,990 unknown fields, the query of #1180 | 2,000 | 0.16 s |
| one selection of 1,990 `kvRevision` | 2,000 | 0.22 s |
| one operation, 220 inline fragments, 1,320 fields | 1,998 | 22 s |
| 30 operations, 40 inline fragments, 250 fields | 504 | 2.5 s |
| 121 operations without a name, 166 inline fragments, 1,000 fields (refused after the check) | 1,996 | 11 min 14 s |
| 81 named operations, 166 inline fragments, 1,000 fields (a valid query) | 1,998 | 7 min 45 s |

The last two ran at the same time, each on one CPU or a little more. They are the slowest found, not proved to be the
slowest there are.

Fields that conflict, `a a a k a:b` repeated 50 times under 10 operations and 10 inline fragments: 434 tokens, 902,769
errors, a 172 MB answer.

## The check without the library's comparison

| Query | Tokens | Check |
| --- | --- | --- |
| 121 operations, 166 inline fragments, 1,000 fields | 1,996 | 7 ms |
| 245 operations, 1 inline fragment, 1,000 unknown fields | 1,997 | 0.11 s, 246,489 errors, a 25 MB answer (#1186) |

## Answering: fragments that name each other

`execute` with a resolver that returns one entity. Each fragment names the next one several times; `collect` follows each.

| Names in each fragment | Fragments before the last | Tokens | Time | Memory taken from the system |
| --- | --- | --- | --- | --- |
| 2 | 20 | 219 | 0.04 s | not measured |
| 2 | 24 | 259 | 0.65 s | not measured |
| 2 | 26 | 279 | 2.6 s | not measured |
| 5 | 9 | 163 | 0.06 s | 74 MB |
| 5 | 10 | 179 | 0.32 s | 350 MB |
| 5 | 11 | 195 | 1.6 s | 1.5 GB |

## A cap of 250

A sweep of the numbers of operations and inline fragments, in steps of four, for each kind of field. Four sweeps ran at
once.

| Fields | Slowest check | Largest answer |
| --- | --- | --- |
| `kvRevision` | 0.39 s | 5 KB |
| unknown | 0.40 s | 349 KB |
| conflicting, `k:id` | 0.14 s | 120 KB |
| conflicting, `a a a k a:b` | 0.57 s | 50 MB |

## The longest query of a known consumer

Tokens counted with a script over the clients listed in `notes/consumers.md` of the change `limit-gateway-request-body`
(#1179), at the same commits.

| Repository | Longest query | Tokens |
| --- | --- | --- |
| semteams | `PathSearch` | 70 |
| bbops | `PathSearch` | 68 |
| semsource | the `pathSearch` of its smoke script | 59 |
| semmachina | `SemMachinaLocationPaths` | 59 |
| semconnect | `GlobalSearch`, which this gateway does not serve | 54 |
