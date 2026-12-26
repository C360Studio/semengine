# Measurements

At `main` `924bb859`, on an Apple silicon laptop that was also running other work. The probe is a test
compiled into the package with `-overlay`, not committed. "Check" is `validator.ValidateWithRules` with the default rules
alone, unless a table says otherwise; parsing took under 1 ms every time.

## Where the slow comparison is

gqlparser **v2.5.64**, package `validator/rules`, the rule `OverlappingFieldsCanBeMergedRule`: its method
`(*overlappingFieldsCanBeMergedManager).collectConflictsWithin` (`overlapping_fields_can_be_merged.go:467`) calls
`findConflict` for every pair of fields with the same response name. `findConflictsWithinSelectionSet` (line 295) calls
it again for each operation, field and inline fragment. The gateway reaches it through `gqlparser.LoadQueryWithRules` and
`validator.ValidateWithRules`. v2.5.66 has the same file. **v2.5.67** fixes it (vektah/gqlparser#556): it first tries to
show in linear time that there is no conflict, and otherwise stops at 100 conflicts or 1,000,000 comparisons.

## The check on v2.5.64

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

The same queries on v2.5.67: the 81 operations take 5 ms, and the 504 tokens 0.5 ms.

## Answering: fragments that name each other

v2.5.64, `execute` with a resolver that returns one entity. Each fragment names the next one several times;
`collect` follows each.

| Names in each fragment | Fragments before the last | Tokens | Time | Memory taken from the system |
| --- | --- | --- | --- | --- |
| 2 | 20 | 219 | 0.04 s | not measured |
| 2 | 24 | 259 | 0.65 s | not measured |
| 2 | 26 | 279 | 2.6 s | not measured |
| 5 | 9 | 163 | 0.06 s | 74 MB |
| 5 | 10 | 179 | 0.32 s | 350 MB |
| 5 | 11 | 195 | 1.6 s | 1.5 GB |

## At 250 tokens, on both versions

A sweep over the numbers of operations and inline fragments, 94 queries for each kind of field on each version, found the
slowest and the ones with the most errors. Those were then run alone, three times each; the slowest time is given. This
is parsing and checking together. "Conflicting" is a run of `a` followed by a run of `a:b`.

| Query | v2.5.64 | v2.5.67 |
| --- | --- | --- |
| 7 operations, 25 inline fragments, 133 unknown fields | 0.16 s, 0.1 MB of errors | 0.06 s, 0.1 MB |
| 11 operations, 25 inline fragments, 117 unknown fields | 0.09 s, 0.1 MB | 0.05 s, 0.1 MB |
| 16 operations, 20 inline fragments, 112 conflicting fields | 0.27 s, 372,987 errors, 71 MB | 1 ms, 1,424 errors, 0.2 MB |
| 26 operations, 10 inline fragments, 102 conflicting fields | 0.19 s, 49 MB | 4 ms, 0.2 MB |
| 31 operations, 112 unknown fields | 0.01 s, 0.4 MB | 0.02 s, 0.4 MB |

While other sweeps ran beside it, one query took up to 0.53 s on v2.5.64 and 0.22 s on v2.5.67.

A name counts as one token however long it is, and errors repeat it:

| Query | v2.5.64 | v2.5.67 |
| --- | --- | --- |
| the 16 operations above, names of 300 characters, a 23 KB query | 0.40 s, 289 MB of errors, 1.5 GB of memory | 9 ms, 0.5 MB |
| the same, names of 9,000 characters, a 0.7 MB query | not run | 0.40 s, 11 MB |
| the 31 operations above, names of 9,000 characters, a 1 MB query | not run | 0.76 s, 32 MB |

The answers of accepted queries at 250 tokens are measured in #1186.

## On the change itself

The same queries on the finished change, run alone, three times each; the slowest time is given.

| Query | Tokens | Time |
| --- | --- | --- |
| 7 operations, 25 inline fragments, 133 unknown fields | 250 | 0.04 s, 0.1 MB of errors |
| 11 operations, 25 inline fragments, 117 unknown fields | 250 | 0.04 s, 0.1 MB |
| 16 operations, 20 inline fragments, 112 conflicting fields | 250 | 0.8 ms, 0.2 MB |
| 26 operations, 10 inline fragments, 102 conflicting fields | 250 | 1.2 ms, 0.2 MB |
| 31 operations, 112 unknown fields | 250 | 0.01 s, 0.4 MB |
| 11 fragments that each name the next one five times | 195 | 0.1 ms, 12 MB of memory (1.6 s and 1.5 GB before) |
| 14 fragments that each name the next one five times | 243 | 0.2 ms, 12 MB of memory |

The sweep, run again, found nothing slower than 0.04 s.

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

None of these clients uses a block string, or a number with a name directly after it.
