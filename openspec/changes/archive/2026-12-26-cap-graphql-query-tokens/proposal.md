# Proposal: cap-graphql-query-tokens

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:f37e246b8239

Track: `quick`: two Requirements of `graph-gateway` change, none is added. Closes #1180. Milestone `v0.1.0-alpha.24`. No
gate file changes. Merges after #1179, which changes the same package and two other Requirements.

## Why

Any client that reaches graph-gateway can hold a CPU, or use up the memory, with a small query. `query_timeout_ms` does
not end it. Two causes (`notes/measurements.md`):

- **The check.** gqlparser v2.5.64 compares every pair of fields with the same name. A query of 1,996 tokens took 11
  minutes. A token is one word, number, string or punctuation mark.
- **Answering, in the gateway's own code.** When each fragment names the next one five times, it follows all of them: 195
  tokens took 1.6 s and 1.5 GB, and every further fragment (16 tokens) takes five times as much.

The owner decided on #1180 on 2026-12-26: a cap of 250 tokens, the fragment fix, and gqlparser v2.5.67, which fixes the
comparison (vektah/gqlparser#556).

## What changes

- A query of more than 250 tokens answers HTTP 400 with an `errors` entry that names the limit, and no `data`. The
  gateway stops reading at the limit. Comments count. 250 is a constant, not a configuration key.
- A fragment named several times in one selection is read once, as the GraphQL specification says. Answers stay the same.
- gqlparser moves from v2.5.64 to v2.5.67.

At 250 tokens, with names of one letter, the slowest check found takes 0.06 s and the largest list of errors is 0.4 MB.
On v2.5.64 they were 0.27 s and 71 MB. The cap can be raised later without breaking anyone; lowering it would be a break.

## Who breaks

These requests fail with HTTP 400 where they were answered before. Nothing fails at boot, and no configuration is refused.

- A query of more than 250 tokens. Split it, or pass values as variables, which do not count.
- From the upgrade: a number with a name directly after it (`maxDepth: 1maxNodes: 5`), and a block string (`"""`) that
  ends in more than three quotes.

The upgrade also changes some answers: the later lines of a block string can lose more indentation, at most 100 field
conflicts are listed, and one value given as a variable for `predicates` is answered, where it was refused. Every
difference between the versions was checked against our schema: `notes/upgrade.md`.

None is known to break. The longest query found in semsource, semconnect, semteams, semmachina and bbops is 70 tokens,
and none uses the two forms above.

## Not included

- A small query can still ask for a very large answer (#1186): 28 MB at 250 tokens for an entity with 1,000 triples.
- A limit on how many requests run at once.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another. No choice is open.

- **The owner's three decisions as written here**, with the changes under "Who breaks" that the upgrade brings.

## Impact

Code: `execute.go` in `gateway/graph-gateway`, `go.mod`, `go.sum`, and tests. Docs: the package's `README.md`,
`MIGRATION.md`, `doc.go`, and its rows in `docs/repository-map.md` and `docs/admission-ledger.yaml`. Overtakes #1038.
