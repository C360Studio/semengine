# Proposal: cap-graphql-query-tokens

Approved-by:

Track: `quick`: two Requirements of `graph-gateway` change, none is added. Closes #1180. Milestone `v0.1.0-alpha.24`. No
gate file changes. Merges after #1179, which changes the same package and two other Requirements.

## Why

Any client that reaches graph-gateway can hold a CPU with a small query, and neither `query_timeout_ms` nor `Stop` ends
it. The owner decided on #1180 on 2026-12-26: refuse a query of more than 2,000 tokens as an invalid query, before the
check that takes the time. A token is one word, number, string or punctuation mark.

**The cap alone is not enough.** It bounds the query measured in #1180 to 0.2 s, but two others stay under it
(`notes/measurements.md`):

- **The check: 11 minutes at 1,996 tokens.** The library compares every pair of fields with the same name. It repeats that
  for each inline fragment around them and each operation in the query. 504 tokens take 2.5 s.
- **Answering: 1.6 s and 1.5 GB of memory at 195 tokens.** This is the gateway's own code. When each fragment names the
  next one five times, it follows all of them, so every further fragment (16 tokens) takes five times as long.

## What changes

- A query of more than 2,000 tokens answers HTTP 400 with an `errors` entry that names the limit, and no `data`. The
  gateway stops reading at the limit. Comments count. 2,000 is a constant, not a configuration key.
- The gateway replaces the library's comparison with its own: a field is compared with the first of its name, not with
  every other. It refuses the same queries, naming the first conflict only. The library's other rules stay.
- A fragment named several times in one selection is read once, as the GraphQL specification says. Answers stay the same.

Without the library's comparison, the slowest check found at the cap takes 0.1 s. The new comparison is not built yet;
its time is measured before review.

## Who breaks

A client that sends a query of more than 2,000 tokens: that request fails with HTTP 400, where it was answered before.
Split the query, or pass values as variables, which do not count. No configuration is refused and nothing fails at boot.

None is known. The longest query found in semsource, semconnect, semteams, semmachina and bbops is 70 tokens.

## Not included

- A small query can still ask for a very large answer: 882 tokens gave 31 MB for an entity with 20 triples (#1186).
- A limit on how many requests run at once.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **How the time under the cap is bounded.**
  - **Keep 2,000 and fix both causes here** (recommended), as above. It costs a comparison of our own to maintain, tested
    against the library's.
  - Lower the cap to 250 and fix only the fragments. Less code, and 3.5 times the longest known query. One query can
    still take 0.6 s and get a 50 MB list of errors.
  - The cap only, with both causes filed for later. The queries above then stay possible.

## Impact

Code: `execute.go` in `gateway/graph-gateway`, and tests. Docs: its `README.md`, `MIGRATION.md`, `doc.go`, and its rows
in `docs/repository-map.md` and `docs/admission-ledger.yaml`. Any order with #1038 (gqlparser 2.5.66), whose comparison
is the same.
